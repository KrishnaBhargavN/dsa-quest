package api

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dsaquest/internal/store"
)

// lc-994 is a blind problem about graphs; lc-45 and lc-55 are ordinary ones.
const blindID = "lc-994"

func theoryList(t *testing.T, sess *mcp.ClientSession, args map[string]any) (int, []store.TheoryMeta) {
	t.Helper()
	var out struct {
		Total int
		Pages []store.TheoryMeta
	}
	call(t, sess, "list_theory", args, false, &out)
	return out.Total, out.Pages
}

func wantText(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%s: %q is missing from %q", what, p, text)
		}
	}
}

func TestTheoryThroughMCP(t *testing.T) {
	c, now, ts := setup(t)
	login(t, c)
	solve(t, c, now, "lc-55", "solved", 10)
	sess := mcpConnect(t, ts.URL)
	const body = "# Reach\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```java\nint reach = 0;\n```"

	// Create: slug from the title, links in order without repeats, topic in the list's spelling.
	var p store.TheoryPage
	text := call(t, sess, "create_theory", map[string]any{
		"title": " Greedy: Reach! ", "body": "\n" + body + "\n\n", "topic": "greedy", "problemIds": []string{"lc-55", "lc-45", "lc-55"},
	}, false, &p)
	if p.ID != "greedy-reach" || p.Title != "Greedy: Reach!" || p.Body != body || p.Version != 1 || p.Topic == nil || *p.Topic != "Greedy" {
		t.Fatalf("created = %+v", p)
	}
	if len(p.Problems) != 2 || p.Problems[0] != (store.TheoryProblem{ID: "lc-55", Title: "Jump Game", Status: "solved"}) || p.Problems[1].ID != "lc-45" {
		t.Errorf("linked problems = %+v", p.Problems)
	}
	wantText(t, "times are India time", text, "+05:30")

	// The app sees the same page.
	var inApp store.TheoryPage
	if code := c.do("GET", "/api/theory/greedy-reach", nil, &inApp); code != 200 || inApp.Body != body {
		t.Errorf("app page = %d %+v", code, inApp)
	}

	var got store.TheoryPage
	call(t, sess, "get_theory", map[string]any{"theoryId": "greedy-reach"}, false, &got)
	if got.Body != body || got.Version != 1 || len(got.Problems) != 2 {
		t.Errorf("get_theory = %+v", got)
	}
	wantText(t, "unknown page", call(t, sess, "get_theory", map[string]any{"theoryId": "nope"}, true, nil), "list_theory")

	// Update: only what is given changes, and the version goes up by one.
	*now = now.Add(time.Hour)
	call(t, sess, "update_theory", map[string]any{"theoryId": "greedy-reach", "version": 1, "body": "Second"}, false, &got)
	if got.Version != 2 || got.Body != "Second" || got.Title != "Greedy: Reach!" || len(got.Problems) != 2 || !got.UpdatedAt.After(got.CreatedAt) {
		t.Errorf("updated = %+v", got)
	}

	// A stale version saves nothing and hands back what is there now.
	stale := call(t, sess, "update_theory", map[string]any{"theoryId": "greedy-reach", "version": 1, "title": "Lost", "problemIds": []string{}}, true, nil)
	wantText(t, "stale update", stale, "current version: 2", "Second")
	call(t, sess, "get_theory", map[string]any{"theoryId": "greedy-reach"}, false, &got)
	if got.Version != 2 || got.Title != "Greedy: Reach!" || len(got.Problems) != 2 {
		t.Errorf("a refused update changed the page: %+v", got)
	}

	// Empty values clear the topic and links.
	var cleared store.TheoryPage
	call(t, sess, "update_theory", map[string]any{"theoryId": "greedy-reach", "version": 2, "topic": "", "problemIds": []string{}}, false, &cleared)
	if cleared.Topic != nil || len(cleared.Problems) != 0 || cleared.Version != 3 {
		t.Errorf("cleared = %+v", cleared)
	}
	for name, args := range map[string]map[string]any{
		"unknown page":      {"theoryId": "nope", "version": 1, "body": "x"},
		"nothing to change": {"theoryId": "greedy-reach", "version": 3},
		"empty body":        {"theoryId": "greedy-reach", "version": 3, "body": " \n "},
		"unknown problem":   {"theoryId": "greedy-reach", "version": 3, "problemIds": []string{"lc-99999"}},
		"hidden topic":      {"theoryId": "greedy-reach", "version": 3, "problemIds": []string{blindID}},
	} {
		if text := call(t, sess, "update_theory", args, true, nil); strings.Contains(text, "went wrong") {
			t.Errorf("%s: unhelpful error %q", name, text)
		}
	}
	call(t, sess, "get_theory", map[string]any{"theoryId": "greedy-reach"}, false, &got)
	if got.Version != 3 {
		t.Errorf("refused updates moved the version to %d", got.Version)
	}

	// None of this earns points or counts as a day of practice.
	if s := summary(t, c); s.Week.ActiveCount != 1 || len(attempts(t, c)) != 1 {
		t.Errorf("theory pages counted as practice: %+v", s.Week)
	}
}

func TestCreateTheoryRefusals(t *testing.T) {
	c, _, ts := setup(t)
	login(t, c)
	sess := mcpConnect(t, ts.URL)
	call(t, sess, "create_theory", map[string]any{"title": "Taken page", "theoryId": "taken", "body": "x"}, false, nil)

	for name, tc := range map[string]struct {
		args map[string]any
		want []string
	}{
		"duplicate id":   {map[string]any{"title": "Other", "theoryId": "taken", "body": "x"}, []string{"taken", "Taken page"}},
		"derived id":     {map[string]any{"title": "Taken!", "body": "x"}, []string{"Taken page"}},
		"unknown ids":    {map[string]any{"title": "A", "body": "x", "problemIds": []string{"lc-45", "lc-99999", "zz"}}, []string{"lc-99999", "zz"}},
		"hidden topic":   {map[string]any{"title": "A", "body": "x", "topic": "Trees", "problemIds": []string{blindID}}, []string{blindID, "hidden"}},
		"blank title":    {map[string]any{"title": "  ", "body": "x"}, []string{"title"}},
		"long title":     {map[string]any{"title": strings.Repeat("é", 121), "body": "x"}, []string{"120"}},
		"blank body":     {map[string]any{"title": "A", "body": "\n"}, []string{"body"}},
		"long body":      {map[string]any{"title": "A", "body": strings.Repeat("a", store.MaxTheoryBody+1)}, []string{"50,000"}},
		"bad id":         {map[string]any{"title": "A", "body": "x", "theoryId": "Not a slug"}, []string{"lowercase"}},
		"no id possible": {map[string]any{"title": "???", "body": "x"}, []string{"ID"}},
	} {
		text := call(t, sess, "create_theory", tc.args, true, nil)
		wantText(t, name, text, tc.want...)
		if strings.Contains(strings.ToLower(text), "graph") {
			t.Errorf("%s gives the topic away: %q", name, text)
		}
	}
	if total, _ := theoryList(t, sess, nil); total != 1 {
		t.Errorf("%d pages after refused creates, want 1", total)
	}
	// The longest allowed page goes through, in characters rather than bytes.
	call(t, sess, "create_theory", map[string]any{
		"title": strings.Repeat("é", 119) + "a", "theoryId": "longest", "body": strings.Repeat("é", store.MaxTheoryBody),
	}, false, nil)
}

func TestListTheory(t *testing.T) {
	c, now, ts := setup(t)
	login(t, c)
	sess := mcpConnect(t, ts.URL)
	for _, p := range []map[string]any{
		{"title": "One", "body": "Monotonic 100% stack", "topic": "Greedy", "problemIds": []string{"lc-45"}},
		{"title": "Two", "body": "nothing here", "topic": "DP - linear"},
		{"title": "Stack three", "body": "x"},
	} {
		*now = now.Add(time.Minute)
		call(t, sess, "create_theory", p, false, nil)
	}
	for name, tc := range map[string]struct {
		args  map[string]any
		total int
		ids   []string
	}{
		"all, newest first": {nil, 3, []string{"stack-three", "two", "one"}},
		"title and body":    {map[string]any{"search": "STACK"}, 2, []string{"stack-three", "one"}},
		"literal search":    {map[string]any{"search": "0%"}, 1, []string{"one"}},
		"part of a topic":   {map[string]any{"topic": "dp"}, 1, []string{"two"}},
		"limit":             {map[string]any{"limit": 1}, 3, []string{"stack-three"}},
		"no match":          {map[string]any{"search": "zzz"}, 0, []string{}},
	} {
		total, pages := theoryList(t, sess, tc.args)
		ids := []string{}
		for _, p := range pages {
			ids = append(ids, p.ID)
		}
		if total != tc.total || !slices.Equal(ids, tc.ids) {
			t.Errorf("%s = %d %v, want %d %v", name, total, ids, tc.total, tc.ids)
		}
	}
	if text := call(t, sess, "list_theory", nil, false, nil); strings.Contains(text, "nothing here") {
		t.Error("list_theory includes bodies")
	}
}

// Linking follows the app's own rule for when a topic is revealed, and a topic
// that gets hidden again takes its links with it.
func TestTheoryNeverGivesAwayABlindTopic(t *testing.T) {
	c, _, ts := setup(t)
	login(t, c)
	sess := mcpConnect(t, ts.URL)

	in := map[string]any{"title": "Grids", "body": "x", "topic": "Graphs", "problemIds": []string{blindID}}
	var e struct{ Error string }
	if code := c.do("POST", "/api/theory", in, &e); code != 400 || strings.Contains(e.Error, "Graphs") || !strings.Contains(e.Error, blindID) {
		t.Errorf("app link to a hidden topic = %d %q", code, e.Error)
	}
	c.do("POST", "/api/problems/"+blindID+"/before", nil, nil) // now revealed
	call(t, sess, "create_theory", in, false, nil)

	linked := func() (problem, page int, tool string) {
		var p store.TheoryPage
		c.do("GET", "/api/theory/grids", nil, &p)
		return len(find(problemList(t, c), blindID).Theory), len(p.Problems),
			call(t, sess, "get_problem", map[string]any{"problemId": blindID}, false, nil)
	}
	if a, b, text := linked(); a != 1 || b != 1 || !strings.Contains(text, `"theory":[{"id":"grids","title":"Grids"}]`) {
		t.Errorf("revealed: %d, %d, %s", a, b, text)
	}
	c.do("DELETE", "/api/problems/"+blindID+"/before", nil, nil) // hidden again
	if a, b, text := linked(); a != 0 || b != 0 || !strings.Contains(text, `"theory":[]`) {
		t.Errorf("hidden again: %d, %d, %s", a, b, text)
	}
	if _, pages := theoryList(t, sess, nil); len(pages[0].ProblemIDs) != 0 {
		t.Errorf("list_theory shows the hidden link: %+v", pages)
	}
}

func TestTheoryInTheApp(t *testing.T) {
	c, _, ts := setup(t)
	if code := c.do("GET", "/api/theory", nil, nil); code != 401 {
		t.Errorf("theory without login = %d, want 401", code)
	}
	login(t, c)
	var p store.TheoryPage
	if code := c.do("POST", "/api/theory", map[string]any{"title": "Two heaps", "body": "x", "problemIds": []string{"lc-45"}}, &p); code != 201 || p.Version != 1 {
		t.Fatalf("create = %d %+v", code, p)
	}
	if code := c.do("POST", "/api/theory", map[string]any{"title": "Two heaps", "body": "y"}, nil); code != 409 {
		t.Errorf("duplicate = %d, want 409", code)
	}
	// Claude saves while the page is open in the editor.
	call(t, mcpConnect(t, ts.URL), "update_theory", map[string]any{"theoryId": "two-heaps", "version": 1, "body": "from Claude"}, false, nil)
	var conflict struct{ CurrentPage *store.TheoryPage }
	if code := c.do("PUT", "/api/theory/two-heaps", map[string]any{"version": 1, "body": "mine"}, &conflict); code != 409 ||
		conflict.CurrentPage == nil || conflict.CurrentPage.Version != 2 || conflict.CurrentPage.Body != "from Claude" {
		t.Errorf("stale save = %d %+v", code, conflict.CurrentPage)
	}
	if code := c.do("PUT", "/api/theory/two-heaps", map[string]any{"version": 2, "body": "merged"}, &p); code != 200 || p.Version != 3 {
		t.Errorf("save = %d %+v", code, p)
	}

	// Pages survive a restart, when the schema and seed run again.
	st, err := store.Open(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := find(problemList(t, c), "lc-45"); len(got.Theory) != 1 || got.Theory[0].Title != "Two heaps" {
		t.Errorf("linked theory after restart = %+v", got.Theory)
	}

	if code := c.do("DELETE", "/api/theory/two-heaps", nil, nil); code != 200 {
		t.Errorf("delete = %d", code)
	}
	if code := c.do("DELETE", "/api/theory/two-heaps", nil, nil); code != 404 {
		t.Errorf("delete again = %d, want 404", code)
	}
	if got := find(problemList(t, c), "lc-45"); got == nil || len(got.Theory) != 0 {
		t.Errorf("after delete: %+v", got)
	}
}
