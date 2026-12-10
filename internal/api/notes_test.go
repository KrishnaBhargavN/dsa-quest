package api

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"dsaquest/internal/store"
)

func setNote(c *client, path, body string) int {
	return c.do("PUT", path, map[string]string{"body": body}, nil)
}

func attempts(t *testing.T, c *client) []store.Attempt {
	t.Helper()
	var h struct{ Attempts []store.Attempt }
	if code := c.do("GET", "/api/history", nil, &h); code != 200 {
		t.Fatalf("history = %d", code)
	}
	return h.Attempts
}

func TestNoteIsSharedByEveryAttempt(t *testing.T) {
	c, now, _ := setup(t)
	if code := setNote(c, "/api/problems/lc-1462/note", "x"); code != 401 {
		t.Errorf("note without login = %d, want 401", code)
	}
	login(t, c)

	first := solve(t, c, now, "lc-1462", "stuck", 30)
	second := solve(t, c, now, "lc-1462", "solved", 20)
	if first.AttemptID == 0 || first.AttemptID == second.AttemptID {
		t.Fatalf("attempt ids = %d, %d", first.AttemptID, second.AttemptID)
	}

	// Written from an attempt, read from the list and from every attempt.
	if code := setNote(c, "/api/attempts/"+itoa(first.AttemptID)+"/note", "  Floyd-Warshall.\r\nn <= 100  "); code != 200 {
		t.Fatalf("note on attempt = %d", code)
	}
	const want = "Floyd-Warshall.\nn <= 100"
	if p := find(problemList(t, c), "lc-1462"); p.MyNote != want {
		t.Errorf("list note = %q", p.MyNote)
	}
	for _, a := range attempts(t, c) {
		if a.MyNote != want || !a.CanNote {
			t.Errorf("attempt %d: note %q, canNote %v", a.ID, a.MyNote, a.CanNote)
		}
	}

	// Written from the list, then deleted with an empty body.
	setNote(c, "/api/problems/lc-1462/note", "Second version")
	if a := attempts(t, c)[0]; a.MyNote != "Second version" {
		t.Errorf("replaced note = %q", a.MyNote)
	}
	setNote(c, "/api/problems/lc-1462/note", " \n ")
	if p := find(problemList(t, c), "lc-1462"); p.MyNote != "" {
		t.Errorf("deleted note = %q", p.MyNote)
	}
}

func TestNoteLimitsAndTargets(t *testing.T) {
	c, _, _ := setup(t)
	login(t, c)

	// The limit counts characters, not bytes, and the largest note fits in a request.
	if code := setNote(c, "/api/problems/lc-1462/note", strings.Repeat("é", store.MaxNoteChars)); code != 200 {
		t.Errorf("longest note = %d, want 200", code)
	}
	if code := setNote(c, "/api/problems/lc-1462/note", strings.Repeat("a", store.MaxNoteChars+1)); code != 400 {
		t.Errorf("too long = %d, want 400", code)
	}
	if code := setNote(c, "/api/problems/lc-1462/note", "nul \x00 byte"); code != 400 {
		t.Errorf("nul byte = %d, want 400", code)
	}
	for path, want := range map[string]int{
		"/api/problems/nope/note": 404, "/api/attempts/999/note": 404, "/api/attempts/abc/note": 400,
	} {
		if code := setNote(c, path, "x"); code != want {
			t.Errorf("PUT %s = %d, want %d", path, code, want)
		}
	}

	// A link that isn't on the list can have a note; an attempt without a link can't.
	var off, blank store.Result
	c.do("POST", "/api/attempts/log", map[string]any{"url": "https://example.com/p/1", "difficulty": "easy", "outcome": "solved", "minutes": 5}, &off)
	c.do("POST", "/api/attempts/log", map[string]any{"difficulty": "easy", "outcome": "solved", "minutes": 5}, &blank)
	if code := setNote(c, "/api/attempts/"+itoa(off.AttemptID)+"/note", "off the list"); code != 200 {
		t.Errorf("note on a pasted link = %d", code)
	}
	if code := setNote(c, "/api/attempts/"+itoa(blank.AttemptID)+"/note", "x"); code != 400 {
		t.Errorf("note without a link = %d, want 400", code)
	}
	for _, a := range attempts(t, c) {
		if a.CanNote != (a.ID == off.AttemptID) {
			t.Errorf("attempt %d canNote = %v", a.ID, a.CanNote)
		}
	}
}

func TestNoteFollowsAChangedLink(t *testing.T) {
	c, _, _ := setup(t)
	login(t, c)
	var created map[string]string
	c.do("POST", "/api/problems", map[string]any{"title": "Mine", "url": "https://example.com/a", "difficulty": "easy"}, &created)
	path := "/api/problems/" + created["id"]
	setNote(c, path+"/note", "keep me")

	// Same link, different title: nothing moves.
	c.do("PUT", path, map[string]any{"title": "Mine 2", "url": "https://example.com/a", "difficulty": "easy"}, nil)
	if p := find(problemList(t, c), created["id"]); p.MyNote != "keep me" {
		t.Errorf("note after rename = %q", p.MyNote)
	}
	// To a new link, then to one that already has its own note.
	c.do("PUT", path, map[string]any{"title": "Mine", "url": "https://example.com/b", "difficulty": "easy"}, nil)
	if p := find(problemList(t, c), created["id"]); p.MyNote != "keep me" {
		t.Errorf("note after new link = %q", p.MyNote)
	}
	var r store.Result
	c.do("POST", "/api/attempts/log", map[string]any{"url": "https://example.com/c", "difficulty": "easy", "outcome": "solved", "minutes": 5}, &r)
	setNote(c, "/api/attempts/"+itoa(r.AttemptID)+"/note", "already here")
	c.do("PUT", path, map[string]any{"title": "Mine", "url": "https://example.com/c", "difficulty": "easy"}, nil)
	if p := find(problemList(t, c), created["id"]); p.MyNote != "already here\n\nkeep me" {
		t.Errorf("joined note = %q", p.MyNote)
	}
}

func TestNotesSurviveARestart(t *testing.T) {
	c, _, _ := setup(t)
	login(t, c)
	setNote(c, "/api/problems/lc-1462/note", "still here")

	// A second store on the same database runs the schema and the seed again.
	st, err := store.Open(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := find(problemList(t, c), "lc-1462"); p.MyNote != "still here" {
		t.Errorf("note after restart = %q", p.MyNote)
	}
}

// A database from before notes existed must upgrade without losing anything.
func TestNotesTableIsAddedToAnOldDatabase(t *testing.T) {
	c, now, _ := setup(t)
	login(t, c)
	solve(t, c, now, "lc-1462", "solved", 20)
	raw, err := sql.Open("postgres", os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`DROP TABLE problem_notes`); err != nil {
		t.Fatal(err)
	}
	st, _ := store.Open(os.Getenv("TEST_DATABASE_URL"))
	if err := st.Ensure(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := find(problemList(t, c), "lc-1462"); p.Status != store.StatusSolved {
		t.Errorf("status after upgrade = %s", p.Status)
	}
}

// Claude can add to a note while it is open in the editor. Saving the editor
// must not throw that away.
func TestNoteEditedSomewhereElse(t *testing.T) {
	c, now, ts := setup(t)
	login(t, c)
	const path = "/api/problems/lc-1462/note"
	save := func(body, base string) (int, string) {
		var out struct{ Current string }
		code := c.do("PUT", path, map[string]string{"body": body, "base": base}, &out)
		return code, out.Current
	}
	if code, _ := save("mine", ""); code != 200 {
		t.Fatalf("first save = %d", code)
	}
	call(t, mcpConnect(t, ts.URL), "add_note", map[string]any{"problemId": "lc-1462", "text": "from Claude"}, false, nil)

	if code, current := save("mine, edited", "mine"); code != 409 || current != "mine\n\nfrom Claude" {
		t.Errorf("save over an unseen edit = %d %q", code, current)
	}
	if code, _ := save("", "mine"); code != 409 {
		t.Errorf("delete over an unseen edit = %d, want 409", code)
	}
	if code, _ := save("merged", "mine\n\nfrom Claude"); code != 200 {
		t.Errorf("save after seeing it = %d", code)
	}
	// Finishing an attempt hands back the current note, so it can't start from a stale one.
	if r := solve(t, c, now, "lc-1462", "solved", 10); r.MyNote != "merged" || !r.CanNote {
		t.Errorf("result note = %q, canNote %v", r.MyNote, r.CanNote)
	}
}
