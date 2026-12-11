package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dsaquest/internal/game"
	"dsaquest/internal/store"
)

// The MCP server lets Claude read this data from a chat, add problems, add to
// notes, schedule revisions, and write theory pages. It is off until
// SetMCPToken is called.
//
// It deliberately has no tool that starts, finishes or logs an attempt, or buys
// or claims anything: points have to be earned in the app. Nothing can be
// deleted from here either, and a theory page is only replaced by someone who
// has seen its current version.

const mcpInstructions = `DSA Quest is the user's tracker for data structures and algorithms practice. Solving problems earns points, and points buy rewards.
- Problem IDs look like "lc-1462". Find them with list_problems before calling a tool that needs one.
- Hints are spoilers. Only share them when the user asks for a hint, one at a time.
- A problem with topicHidden is a blind problem: recognising the topic is part of the exercise. Don't name or imply its topic unless the user asks.
- A day runs from 4 AM to 4 AM India time. All times you receive are India time.
- Only add a problem, add a note or schedule a revision when the user asks for it.
- A theory page can only link problems that are on the list. If one is missing, offer to add it with add_problem; don't add it unasked.
- Theory pages are concept write-ups that span several problems. Bodies are Markdown and are rendered in the app.
- Only create or update a theory page when the user asks.
- update_theory needs the version from the last read. On a version conflict, merge your change into the returned content and retry.
- You can't log attempts or change points. The user does that in the app.`

// SetMCPToken turns the MCP server on. Every request must carry this token as
// "Authorization: Bearer <token>".
func (s *Server) SetMCPToken(token string) { s.mcpToken = token }

func (s *Server) mcpHandler() http.Handler {
	if s.mcpToken == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, http.StatusNotFound, "the MCP server is off: MCP_TOKEN is not set on the server")
		})
	}
	server := s.mcpServer()
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		// Any instance can answer any request, which is how Vercel runs it.
		Stateless:    true,
		JSONResponse: true,
		// The SDK refuses requests that reach it over localhost with a public
		// Host header, which is what a hosting proxy looks like. That check
		// protects servers without a login; this one always needs the token.
		DisableLocalhostProtection: true,
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || !passwordMatches(strings.TrimSpace(token), s.mcpToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeErr(w, http.StatusUnauthorized, "missing or wrong token")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		if s.ready(ctx, w) {
			h.ServeHTTP(w, r.WithContext(ctx))
		}
	})
}

// ---------- what Claude gets back ----------

const localTime = "Mon 2 Jan 2006 15:04"

type mcpProblem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url,omitempty"`
	Difficulty  string `json:"difficulty"`
	Topic       string `json:"topic,omitempty"`
	TopicHidden bool   `json:"topicHidden,omitempty"`
	Status      string `json:"status"`
	Redo        bool   `json:"redo,omitempty"`
	RevisionDue string `json:"revisionDue,omitempty"`
	HasNote     bool   `json:"hasNote,omitempty"`
}

func toMCPProblem(p *store.Problem) *mcpProblem {
	if p == nil {
		return nil
	}
	out := &mcpProblem{
		ID: p.ID, Title: p.Title, URL: p.URL, Difficulty: p.Difficulty, Topic: p.Topic,
		TopicHidden: p.Blind && p.Topic == "", Status: p.Status, Redo: p.Redo, HasNote: p.MyNote != "",
	}
	if p.RevisionDue != nil {
		out.RevisionDue = *p.RevisionDue
	}
	return out
}

type mcpAttempt struct {
	AttemptID  int64  `json:"attemptId"`
	Kind       string `json:"kind"`
	Title      string `json:"title,omitempty"`
	URL        string `json:"url,omitempty"`
	Difficulty string `json:"difficulty,omitempty"`
	Started    string `json:"started"`
	Outcome    string `json:"outcome,omitempty"`
	Minutes    *int   `json:"minutes,omitempty"`
	Points     int    `json:"points"`
	HasNote    bool   `json:"hasNote,omitempty"`
}

func toMCPAttempt(a *store.Attempt) *mcpAttempt {
	if a == nil {
		return nil
	}
	out := &mcpAttempt{
		AttemptID: a.ID, Kind: a.Kind, Title: a.Title, URL: a.URL, Difficulty: a.Difficulty,
		Started: a.StartedAt.In(game.IST).Format(localTime), Outcome: a.Outcome, Points: a.Points, HasNote: a.MyNote != "",
	}
	if a.Minutes != nil {
		m := int(*a.Minutes + 0.5)
		out.Minutes = &m
	}
	return out
}

func toMCPAttempts(in []*store.Attempt) []*mcpAttempt {
	out := make([]*mcpAttempt, len(in))
	for i, a := range in {
		out[i] = toMCPAttempt(a)
	}
	return out
}

// ---------- what Claude sends ----------

type noArgs struct{}

type listProblemsArgs struct {
	Status     string `json:"status,omitempty" jsonschema:"keep only this status: todo, solved, stuck, or before (done before he started using the app)"`
	Difficulty string `json:"difficulty,omitempty" jsonschema:"easy, medium or hard"`
	Topic      string `json:"topic,omitempty" jsonschema:"part of a topic name, such as graphs or sliding window. Problems whose topic is hidden never match."`
	Search     string `json:"search,omitempty" jsonschema:"text to find in the title, link or ID"`
	RedoOnly   bool   `json:"redoOnly,omitempty" jsonschema:"only problems on the redo list"`
	WithNotes  bool   `json:"withNotes,omitempty" jsonschema:"only problems that have a note"`
	Limit      int    `json:"limit,omitempty" jsonschema:"how many to return, 1 to 200. Default 50."`
}

type getProblemArgs struct {
	ProblemID string `json:"problemId" jsonschema:"the problem's ID, such as lc-1462"`
}

type historyArgs struct {
	Limit int `json:"limit,omitempty" jsonschema:"how many attempts to return, 1 to 60. Default 20."`
}

type notesArgs struct {
	Search string `json:"search,omitempty" jsonschema:"text to find in a note or its problem's title. Leave out for every note."`
}

type revisionsArgs struct {
	From string `json:"from,omitempty" jsonschema:"first day, YYYY-MM-DD. Default: 3 weeks ago."`
	To   string `json:"to,omitempty" jsonschema:"last day, YYYY-MM-DD. Default: 3 weeks from now."`
}

type addProblemArgs struct {
	Title       string   `json:"title" jsonschema:"the problem's title, without its number, such as Video Stitching"`
	Difficulty  string   `json:"difficulty" jsonschema:"easy, medium or hard"`
	URL         string   `json:"url,omitempty" jsonschema:"full link to the problem, such as https://leetcode.com/problems/video-stitching/. Always give it when there is one: it is how solves are matched and duplicates are caught."`
	Topic       string   `json:"topic,omitempty" jsonschema:"one topic. Reuse a topic name from list_problems where it fits, such as Greedy or DP - linear."`
	Description string   `json:"description,omitempty" jsonschema:"a short summary of the task in your own words, at most 2,000 characters. Don't give away the approach."`
	Hints       []string `json:"hints,omitempty" jsonschema:"at most 2, the gentler one first. The app keeps them covered until the user opens them."`
	MakeNext    bool     `json:"makeNext,omitempty" jsonschema:"true puts it before the user's next problem. Only when the user asks; otherwise it goes to the end of the list."`
}

type addNoteArgs struct {
	ProblemID string `json:"problemId,omitempty" jsonschema:"the problem's ID, such as lc-1462"`
	AttemptID int64  `json:"attemptId,omitempty" jsonschema:"for a problem that isn't on the list: the attemptId from get_history"`
	Text      string `json:"text" jsonschema:"plain text to add to the end of the note. Markdown is not rendered."`
}

type scheduleArgs struct {
	ProblemID string `json:"problemId" jsonschema:"the problem's ID, such as lc-1462"`
	InDays    int    `json:"inDays,omitempty" jsonschema:"how many days from today, 1 to 365. Use this or due."`
	Due       string `json:"due,omitempty" jsonschema:"the day, YYYY-MM-DD, today or later. Use this or inDays."`
}

// ---------- tools ----------

// addTool registers a tool whose errors are safe to show: anything that isn't
// a known store error is logged and replaced with a generic message.
func addTool[In any](srv *mcp.Server, t *mcp.Tool, run func(ctx context.Context, in In) (any, error)) {
	closed := false
	t.Annotations.OpenWorldHint = &closed
	mcp.AddTool(srv, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		ctx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		out, err := run(ctx, in)
		if err != nil {
			return nil, nil, toolError(t.Name, err)
		}
		return nil, out, nil
	})
}

// usageError is a mistake in the arguments, worded so Claude can fix it.
type usageError string

func (e usageError) Error() string { return string(e) }

func toolError(tool string, err error) error {
	var usage usageError
	switch {
	case errors.As(err, &usage), errors.Is(err, store.ErrNoteTooLong), errors.Is(err, store.ErrNoNoteTarget):
		return err
	case errors.Is(err, store.ErrNotFound):
		return errors.New("no such problem or attempt. Look it up with list_problems or get_history")
	case errors.Is(err, store.ErrBadInput):
		return errors.New("one of the arguments is missing or not allowed")
	}
	log.Printf("mcp %s: %v", tool, err)
	return errors.New("something went wrong on the server")
}

func (s *Server) mcpServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "dsa-quest", Title: "DSA Quest", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: mcpInstructions})
	read := func(title string) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true}
	}
	write := func(title string, destructive, idempotent bool) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{Title: title, DestructiveHint: &destructive, IdempotentHint: idempotent}
	}

	addTool(srv, &mcp.Tool{
		Name: "get_progress", Annotations: read("Get progress"),
		Description: "Where the user stands now: points, this week's active days, good weeks and big rewards, the next problem, revisions due, and the running timer if there is one.",
	}, s.mcpProgress)
	addTool(srv, &mcp.Tool{
		Name: "list_problems", Annotations: read("List problems"),
		Description: "Problems on the user's practice list, in order, with their status. Filters combine. Use get_problem for the description, hints, note and attempts.",
	}, s.mcpListProblems)
	addTool(srv, &mcp.Tool{
		Name: "get_problem", Annotations: read("Get a problem"),
		Description: "Everything about one problem: description, hints (spoilers, share only if asked), the user's own note, linked theory pages, and every attempt.",
	}, s.mcpGetProblem)
	addTool(srv, &mcp.Tool{
		Name: "get_history", Annotations: read("Get history"),
		Description: "The user's most recent finished attempts, newest first, and the weekly median time for solved mediums over the last 8 weeks.",
	}, s.mcpHistory)
	addTool(srv, &mcp.Tool{
		Name: "get_notes", Annotations: read("Get notes"),
		Description: "The notes the user wrote about problems, most recently edited first, in full.",
	}, s.mcpNotes)
	addTool(srv, &mcp.Tool{
		Name: "list_revisions", Annotations: read("List revisions"),
		Description: "Revisions on the user's calendar between two days, done or not.",
	}, s.mcpRevisions)
	addTool(srv, &mcp.Tool{
		// Idempotent because a repeat finds the problem already there.
		Name: "add_problem", Annotations: write("Add a problem", false, true),
		Description: "Add one problem to the user's practice list, as one of their own. Use only when the user asks. If it is already on the list, nothing changes and the existing problem comes back with added false. It can be edited or removed only in the app, so get the title, link and difficulty right.",
	}, s.mcpAddProblem)
	addTool(srv, &mcp.Tool{
		Name: "add_note", Annotations: write("Add to a note", false, false),
		Description: "Add text to the end of the user's note on a problem, creating the note if there isn't one. Existing text is never changed. Give problemId or attemptId. Use only when the user asks to save something.",
	}, s.mcpAddNote)
	addTool(srv, &mcp.Tool{
		// Destructive because it can move a date he already picked.
		Name: "schedule_revision", Annotations: write("Schedule a revision", true, true),
		Description: "Put a problem on the user's revision calendar. If it already has an open revision, that one moves to the new day. Use only when the user asks.",
	}, s.mcpSchedule)
	s.addTheoryTools(srv, read, write)
	return srv
}

func (s *Server) mcpProgress(ctx context.Context, _ noArgs) (any, error) {
	sum, err := s.store.Summary(ctx, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"today":        game.Day(s.now()).Format("2006-01-02"),
		"points":       sum.Balance,
		"pointsToday":  sum.TodayPoints,
		"nextReward":   sum.NextReward,
		"week":         sum.Week,
		"goodWeeks":    sum.GoodWeeks,
		"bigRewards":   sum.Milestones,
		"nextProblem":  toMCPProblem(sum.NextUp),
		"revisionsDue": sum.RevisionsDue,
		"runningTimer": toMCPAttempt(sum.Running),
	}, nil
}

func clampLimit(n, def, max int) int {
	if n <= 0 {
		return def
	}
	return min(n, max)
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(strings.TrimSpace(sub)))
}

func (s *Server) mcpListProblems(ctx context.Context, in listProblemsArgs) (any, error) {
	status, diff := strings.ToLower(strings.TrimSpace(in.Status)), strings.ToLower(strings.TrimSpace(in.Difficulty))
	switch status {
	case "", store.StatusTodo, store.StatusSolved, store.StatusStuck, store.StatusBefore:
	default:
		return nil, usageError("status must be todo, solved, stuck or before")
	}
	if diff != "" && !game.ValidDifficulty(diff) {
		return nil, usageError("difficulty must be easy, medium or hard")
	}
	list, err := s.store.Problems(ctx)
	if err != nil {
		return nil, err
	}
	limit := clampLimit(in.Limit, 50, 200)
	matched, out := 0, []*mcpProblem{}
	for i := range list.Problems {
		p := &list.Problems[i]
		if (status != "" && p.Status != status) || (diff != "" && p.Difficulty != diff) ||
			(in.RedoOnly && !p.Redo) || (in.WithNotes && p.MyNote == "") ||
			(strings.TrimSpace(in.Topic) != "" && !containsFold(p.Topic, in.Topic)) ||
			!containsFold(p.Title+"\n"+p.URL+"\n"+p.ID, in.Search) {
			continue
		}
		if matched++; len(out) < limit {
			out = append(out, toMCPProblem(p))
		}
	}
	return map[string]any{
		"problems": out, "matched": matched, "returned": len(out),
		"doneOnList": list.Done, "totalOnList": list.Total, "nextProblemId": list.NextID,
	}, nil
}

func (s *Server) mcpGetProblem(ctx context.Context, in getProblemArgs) (any, error) {
	p, attempts, err := s.store.ProblemDetail(ctx, strings.TrimSpace(in.ProblemID))
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"problem":     toMCPProblem(p),
		"description": p.Description,
		"listRemark":  p.Note,
		"hints":       p.Hints,
		"myNote":      p.MyNote,
		"attempts":    toMCPAttempts(attempts),
		"theory":      p.Theory,
	}, nil
}

func (s *Server) mcpHistory(ctx context.Context, in historyArgs) (any, error) {
	attempts, _, err := s.store.History(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := s.store.MediumStats(ctx, s.now())
	if err != nil {
		return nil, err
	}
	attempts = attempts[:min(len(attempts), clampLimit(in.Limit, 20, 60))]
	return map[string]any{"attempts": toMCPAttempts(attempts), "mediumsByWeek": stats}, nil
}

func (s *Server) mcpNotes(ctx context.Context, in notesArgs) (any, error) {
	notes, err := s.store.Notes(ctx, in.Search)
	if err != nil {
		return nil, err
	}
	for i := range notes {
		notes[i].UpdatedAt = notes[i].UpdatedAt.In(game.IST)
	}
	return map[string]any{"notes": notes}, nil
}

func (s *Server) mcpRevisions(ctx context.Context, in revisionsArgs) (any, error) {
	today := game.Day(s.now())
	from, to := today.AddDate(0, 0, -21), today.AddDate(0, 0, 21)
	for _, d := range []struct {
		name, value string
		into        *time.Time
	}{{"from", in.From, &from}, {"to", in.To, &to}} {
		if d.value == "" {
			continue
		}
		t, err := time.Parse("2006-01-02", d.value)
		if err != nil {
			return nil, usageError(d.name + " must be a date like 2026-12-31")
		}
		*d.into = t
	}
	if to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		return nil, usageError("to must be on or after from, and at most a year later. Give both dates when the range isn't near today")
	}
	revs, err := s.store.Revisions(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"today": today.Format("2006-01-02"), "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"), "revisions": revs,
	}, nil
}

func (s *Server) mcpAddProblem(ctx context.Context, in addProblemArgs) (any, error) {
	title, link := strings.TrimSpace(in.Title), strings.TrimSpace(in.URL)
	diff := strings.ToLower(strings.TrimSpace(in.Difficulty))
	if title == "" {
		return nil, usageError("title is empty")
	}
	if !game.ValidDifficulty(diff) {
		return nil, usageError("difficulty must be easy, medium or hard")
	}
	if link != "" {
		if u, err := url.Parse(link); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, usageError("url must be a full link starting with https://")
		}
	}

	// The link identifies a problem; without one, the title has to.
	list, err := s.store.Problems(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list.Problems {
		p := &list.Problems[i]
		if (link != "" && game.URLKey(p.URL) == game.URLKey(link)) || (link == "" && strings.EqualFold(p.Title, title)) {
			return map[string]any{"added": false, "reason": "already on the list", "problem": toMCPProblem(p)}, nil
		}
	}

	placement := "end"
	if in.MakeNext {
		placement = "next"
	}
	id, err := s.store.CreateProblem(ctx, store.ProblemInput{
		Title: title, URL: link, Difficulty: diff, Topic: in.Topic,
		Description: in.Description, Hints: in.Hints, Placement: placement,
	}, s.now())
	switch {
	case errors.Is(err, store.ErrBadInput):
		return nil, usageError("too long. Limits: title 200 characters, url 500, topic 80, description 2,000, and 2 hints")
	case errors.Is(err, store.ErrDuplicate): // added by someone else since the check above
		return nil, usageError("that problem is already on the list. Find it with list_problems")
	case err != nil:
		return nil, err
	}
	p, _, err := s.store.ProblemDetail(ctx, id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"added": true, "problem": toMCPProblem(p)}, nil
}

func (s *Server) mcpAddNote(ctx context.Context, in addNoteArgs) (any, error) {
	t := store.NoteTarget{ProblemID: strings.TrimSpace(in.ProblemID), AttemptID: in.AttemptID}
	if (t.ProblemID == "") == (t.AttemptID == 0) {
		return nil, usageError("give either problemId or attemptId")
	}
	if strings.TrimSpace(in.Text) == "" {
		return nil, usageError("text is empty")
	}
	if err := s.store.AppendNote(ctx, t, in.Text, s.now()); err != nil {
		return nil, err
	}
	return map[string]any{"saved": true}, nil
}

func (s *Server) mcpSchedule(ctx context.Context, in scheduleArgs) (any, error) {
	in.ProblemID = strings.TrimSpace(in.ProblemID)
	if in.ProblemID == "" {
		return nil, usageError("problemId is required")
	}
	if (in.InDays == 0) == (in.Due == "") {
		return nil, usageError("give either inDays or due")
	}
	rev, err := s.store.ScheduleRevision(ctx, store.RevisionInput{ProblemID: in.ProblemID, InDays: in.InDays, Due: in.Due}, s.now())
	if errors.Is(err, store.ErrBadInput) {
		return nil, usageError("the day must be from today up to a year ahead")
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"scheduled": rev}, nil
}
