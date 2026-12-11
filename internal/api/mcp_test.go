package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dsaquest/internal/store"
)

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func mcpConnect(t *testing.T, base string) *mcp.ClientSession {
	t.Helper()
	cl := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := cl.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: base + "/mcp", HTTPClient: &http.Client{Transport: bearer{testMCPToken}},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { sess.Close() })
	return sess
}

// call runs a tool and returns its text, failing if the error state isn't as expected.
func call(t *testing.T, sess *mcp.ClientSession, tool string, args map[string]any, wantErr bool, out any) string {
	t.Helper()
	res, err := sess.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError != wantErr {
		t.Fatalf("%s %v: isError = %v: %s", tool, args, res.IsError, text)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			t.Fatalf("%s: %v in %s", tool, err, text)
		}
	}
	return text
}

func TestMCPNeedsTheToken(t *testing.T) {
	c, _, ts := setup(t)
	login(t, c)
	post := func(auth string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{}`))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := c.http.Do(req) // carries the login cookie, which must not count
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 401 && res.Header.Get("WWW-Authenticate") == "" {
			t.Error("401 without WWW-Authenticate")
		}
		return res.StatusCode
	}
	for _, auth := range []string{"", "Bearer ", "Bearer wrong", "Bearer hunter2", testMCPToken, "Basic " + testMCPToken} {
		if code := post(auth); code != 401 {
			t.Errorf("Authorization %q = %d, want 401", auth, code)
		}
	}

	// Off without a token, whatever is sent.
	off := httptest.NewServer(New(nil, "pw", fstest.MapFS{}).Handler())
	defer off.Close()
	req, _ := http.NewRequest("POST", off.URL+"/mcp", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer ")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Errorf("MCP off = %d, want 404", res.StatusCode)
	}
}

// Hosting proxies connect over localhost and pass on the public host name.
func TestMCPBehindAProxy(t *testing.T) {
	_, _, ts := setup(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(body))
	req.Host = "dsa.example.com"
	req.Header.Set("Authorization", "Bearer "+testMCPToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		t.Errorf("initialize through a proxy = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

func TestMCPReads(t *testing.T) {
	c, now, ts := setup(t)
	login(t, c)
	solve(t, c, now, "lc-1462", "stuck", 30)
	setNote(c, "/api/problems/lc-1462/note", "Transitive closure")
	sess := mcpConnect(t, ts.URL)

	tools, err := sess.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names, writers []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if !tool.Annotations.ReadOnlyHint {
			writers = append(writers, tool.Name)
		}
	}
	if len(names) != 13 || !slices.Equal(writers, []string{"add_note", "add_problem", "create_theory", "schedule_revision", "update_theory"}) {
		t.Errorf("tools = %v, writers = %v", names, writers)
	}

	var prog struct {
		Points      int
		NextProblem *mcpProblem
	}
	call(t, sess, "get_progress", nil, false, &prog)
	if s := summary(t, c); prog.Points != s.Balance || prog.NextProblem == nil || prog.NextProblem.ID != s.NextUp.ID {
		t.Errorf("progress = %+v, want %d points and next %s", prog, s.Balance, s.NextUp.ID)
	}

	type listing struct {
		Problems          []mcpProblem
		Matched, Returned int
	}
	list := func(args map[string]any) listing {
		var l listing
		call(t, sess, "list_problems", args, false, &l)
		return l
	}
	if l := list(nil); l.Matched != 151 || l.Returned != 50 || len(l.Problems) != 50 {
		t.Errorf("unfiltered = %d matched, %d returned", l.Matched, l.Returned)
	}
	for name, args := range map[string]map[string]any{
		"stuck": {"status": "stuck"}, "redo": {"redoOnly": true}, "notes": {"withNotes": true}, "search": {"search": "course-schedule-iv"},
	} {
		if l := list(args); l.Matched != 1 || l.Problems[0].ID != "lc-1462" || !l.Problems[0].HasNote {
			t.Errorf("%s filter = %+v", name, l)
		}
	}
	for _, p := range list(map[string]any{"topic": "graph", "difficulty": "Hard", "limit": 200}).Problems {
		if p.Topic != "Graphs" || p.Difficulty != "hard" {
			t.Errorf("topic and difficulty filter let through %+v", p)
		}
	}
	call(t, sess, "list_problems", map[string]any{"status": "done"}, true, nil)

	var one struct {
		MyNote   string
		Hints    []string
		Attempts []mcpAttempt
	}
	call(t, sess, "get_problem", map[string]any{"problemId": "lc-1462"}, false, &one)
	if one.MyNote != "Transitive closure" || len(one.Hints) != 2 || len(one.Attempts) != 1 ||
		*one.Attempts[0].Minutes != 30 || one.Attempts[0].Started != "Mon 19 Oct 2026 20:00" {
		t.Errorf("get_problem = %+v", one)
	}
	call(t, sess, "get_problem", map[string]any{"problemId": "nope"}, true, nil)

	// A blind problem says its topic is hidden and never names it.
	text := call(t, sess, "get_problem", map[string]any{"problemId": "lc-994"}, false, nil)
	if !strings.Contains(text, `"topicHidden":true`) || strings.Contains(text, `"topic":`) {
		t.Errorf("blind problem = %s", text)
	}

	var hist struct{ Attempts []mcpAttempt }
	call(t, sess, "get_history", map[string]any{"limit": 1}, false, &hist)
	if len(hist.Attempts) != 1 || hist.Attempts[0].Outcome != "stuck" {
		t.Errorf("history = %+v", hist)
	}

	var notes struct{ Notes []store.Note }
	call(t, sess, "get_notes", map[string]any{"search": "CLOSURE"}, false, &notes)
	if len(notes.Notes) != 1 || notes.Notes[0].ProblemID != "lc-1462" || notes.Notes[0].Title != "Course Schedule IV" {
		t.Errorf("notes = %+v", notes)
	}
	call(t, sess, "get_notes", map[string]any{"search": "100%"}, false, &notes)
	if len(notes.Notes) != 0 {
		t.Errorf("search is literal, got %+v", notes)
	}
	call(t, sess, "list_revisions", map[string]any{"from": "soon"}, true, nil)
}

func TestMCPWritesNeverTouchPoints(t *testing.T) {
	c, now, ts := setup(t)
	login(t, c)
	solve(t, c, now, "lc-1462", "solved", 20)
	var off store.Result
	c.do("POST", "/api/attempts/log", map[string]any{"url": "https://example.com/p/1", "difficulty": "easy", "outcome": "solved", "minutes": 5}, &off)
	before := summary(t, c)
	sess := mcpConnect(t, ts.URL)

	call(t, sess, "add_note", map[string]any{"problemId": "lc-1462", "text": "First"}, false, nil)
	call(t, sess, "add_note", map[string]any{"problemId": "lc-1462", "text": " Second \n"}, false, nil)
	if p := find(problemList(t, c), "lc-1462"); p.MyNote != "First\n\nSecond" {
		t.Errorf("appended note = %q", p.MyNote)
	}
	call(t, sess, "add_note", map[string]any{"attemptId": off.AttemptID, "text": "Off the list"}, false, nil)

	long := strings.Repeat("a", store.MaxNoteChars)
	for name, args := range map[string]map[string]any{
		"no target":   {"text": "x"},
		"two targets": {"problemId": "lc-1462", "attemptId": 1, "text": "x"},
		"blank":       {"problemId": "lc-1462", "text": "  "},
		"too long":    {"problemId": "lc-1462", "text": long},
		"unknown":     {"problemId": "nope", "text": "x"},
	} {
		if text := call(t, sess, "add_note", args, true, nil); strings.Contains(text, "server") {
			t.Errorf("%s: unhelpful error %q", name, text)
		}
	}
	if p := find(problemList(t, c), "lc-1462"); p.MyNote != "First\n\nSecond" {
		t.Errorf("a refused append changed the note: %q", p.MyNote)
	}

	// The second call moves the revision instead of adding another.
	call(t, sess, "schedule_revision", map[string]any{"problemId": "lc-1462", "inDays": 3}, false, nil)
	call(t, sess, "schedule_revision", map[string]any{"problemId": "lc-1462", "due": "2026-10-30"}, false, nil)
	var revs struct{ Revisions []store.Revision }
	call(t, sess, "list_revisions", nil, false, &revs)
	if len(revs.Revisions) != 1 || revs.Revisions[0].Due != "2026-10-30" {
		t.Errorf("revisions = %+v", revs)
	}
	for _, args := range []map[string]any{
		{"problemId": "lc-1462"}, {"problemId": "lc-1462", "inDays": 3, "due": "2026-10-30"},
		{"problemId": "lc-1462", "due": "2020-01-01"}, {"problemId": "nope", "inDays": 3},
	} {
		call(t, sess, "schedule_revision", args, true, nil)
	}

	after := summary(t, c)
	if after.Balance != before.Balance || after.Week.ActiveCount != before.Week.ActiveCount || len(attempts(t, c)) != 2 {
		t.Errorf("points %d to %d, active days %d to %d", before.Balance, after.Balance, before.Week.ActiveCount, after.Week.ActiveCount)
	}
}

func TestMCPAddProblem(t *testing.T) {
	c, _, ts := setup(t)
	login(t, c)
	before := summary(t, c)
	sess := mcpConnect(t, ts.URL)
	type result struct {
		Added   bool
		Problem mcpProblem
	}
	add := func(args map[string]any) result {
		t.Helper()
		var r result
		call(t, sess, "add_problem", args, false, &r)
		return r
	}

	// The test clock stands still, so these also share a millisecond.
	stitch := map[string]any{"title": "Video Stitching", "url": "https://leetcode.com/problems/video-stitching/",
		"difficulty": "Medium", "topic": "Greedy", "hints": []string{"Sort by start"}}
	first := add(stitch)
	second := add(map[string]any{"title": "Minimum Number of Taps", "url": "https://leetcode.com/problems/minimum-number-of-taps-to-open-to-water-a-garden/", "difficulty": "hard"})
	if !first.Added || !second.Added || first.Problem.ID == second.Problem.ID || first.Problem.Difficulty != "medium" {
		t.Fatalf("added %+v and %+v", first, second)
	}
	l := problemList(t, c)
	if n := len(l.Problems); n != 153 || l.Problems[n-2].ID != first.Problem.ID || l.Problems[n-1].ID != second.Problem.ID {
		t.Errorf("new problems aren't at the end of %d", n)
	}
	p := find(l, first.Problem.ID)
	if !p.Custom || p.Topic != "Greedy" || len(p.Hints) != 1 || p.Status != store.StatusTodo {
		t.Errorf("saved as %+v", p)
	}
	if l.NextID != before.NextUp.ID {
		t.Errorf("next went from %s to %s", before.NextUp.ID, l.NextID)
	}

	// Already there: by link however it was copied, or by title without a link.
	if r := add(map[string]any{"title": "Stitching", "url": "http://www.leetcode.com/problems/Video-Stitching?envType=x", "difficulty": "easy"}); r.Added || r.Problem.ID != first.Problem.ID {
		t.Errorf("same link = %+v", r)
	}
	if r := add(map[string]any{"title": " video stitching ", "difficulty": "easy"}); r.Added || r.Problem.ID != first.Problem.ID {
		t.Errorf("same title = %+v", r)
	}
	// A blind problem that comes back this way still hides its topic.
	text := call(t, sess, "add_problem", map[string]any{"title": "Rotting Oranges", "url": "https://leetcode.com/problems/rotting-oranges/", "difficulty": "medium", "topic": "Graphs"}, false, nil)
	if !strings.Contains(text, `"added":false`) || !strings.Contains(text, `"topicHidden":true`) || strings.Contains(text, "Graphs") {
		t.Errorf("blind duplicate = %s", text)
	}

	for name, args := range map[string]map[string]any{
		"blank title":    {"title": " ", "difficulty": "easy"},
		"bad difficulty": {"title": "X", "difficulty": "brutal"},
		"script link":    {"title": "X", "difficulty": "easy", "url": "javascript:alert(1)"},
		"bare link":      {"title": "X", "difficulty": "easy", "url": "leetcode.com/problems/x"},
		"three hints":    {"title": "X", "difficulty": "easy", "hints": []string{"a", "b", "c"}},
		"long title":     {"title": strings.Repeat("x", 201), "difficulty": "easy"},
	} {
		if text := call(t, sess, "add_problem", args, true, nil); strings.Contains(text, "server") {
			t.Errorf("%s: unhelpful error %q", name, text)
		}
	}
	if n := len(problemList(t, c).Problems); n != 153 {
		t.Errorf("%d problems after refused and repeated adds, want 153", n)
	}

	// What it's for: the new problem can go on a theory page.
	var page store.TheoryPage
	call(t, sess, "create_theory", map[string]any{"title": "Greedy reach", "body": "x", "problemIds": []string{first.Problem.ID}}, false, &page)
	if len(page.Problems) != 1 || page.Problems[0].ID != first.Problem.ID {
		t.Errorf("linked problems = %+v", page.Problems)
	}

	r := add(map[string]any{"title": "Whiteboard drill", "difficulty": "easy", "makeNext": true})
	after := summary(t, c)
	if !r.Added || after.NextUp.ID != r.Problem.ID {
		t.Errorf("makeNext: next is %s, want %s", after.NextUp.ID, r.Problem.ID)
	}
	if after.Balance != before.Balance || after.Week.ActiveCount != before.Week.ActiveCount || len(attempts(t, c)) != 0 {
		t.Errorf("adding problems changed points or history: %d to %d", before.Balance, after.Balance)
	}
}
