package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits on a theory page, in characters.
const (
	MaxTheoryTitle = 120
	MaxTheoryBody  = 50_000
	maxTheoryTopic = 80
	maxTheoryID    = 80
)

// TheoryRef is enough to link to a theory page.
type TheoryRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// TheoryMeta is a theory page as it appears in a list.
type TheoryMeta struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Topic      *string   `json:"topic"`
	ProblemIDs []string  `json:"problemIds"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type TheoryProblem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// TheoryPage is a write-up of a concept that spans several problems.
type TheoryPage struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Topic *string `json:"topic"`
	Body  string  `json:"body"` // Markdown
	// Problems leaves out any whose topic is hidden right now: being linked to
	// a page about a topic would give it away.
	Problems  []TheoryProblem `json:"problems"`
	Version   int             `json:"version"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// TheoryCreate is a new page. ID is derived from the title when empty.
type TheoryCreate struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Topic      string   `json:"topic"`
	Body       string   `json:"body"`
	ProblemIDs []string `json:"problemIds"`
}

// TheoryUpdate changes a page. Nil fields stay as they are; an empty Topic
// removes the topic, and an empty ProblemIDs removes every link.
type TheoryUpdate struct {
	Version    int      `json:"version"` // the version the edit started from
	Title      *string  `json:"title"`
	Topic      *string  `json:"topic"`
	Body       *string  `json:"body"`
	ProblemIDs []string `json:"problemIds"`
}

// TheoryInputError says what is wrong with a page, in words meant for the reader.
type TheoryInputError string

func (e TheoryInputError) Error() string { return string(e) }

// TheoryExistsError means the ID is taken.
type TheoryExistsError struct{ Page TheoryRef }

func (e TheoryExistsError) Error() string {
	return fmt.Sprintf("a theory page with the ID %s already exists: %q", e.Page.ID, e.Page.Title)
}

// TheoryChangedError means the page was saved since the edit started.
type TheoryChangedError struct{ Current TheoryPage }

func (e TheoryChangedError) Error() string {
	return fmt.Sprintf("this page was changed somewhere else: it is now at version %d", e.Current.Version)
}

// topicHidden reports whether the topic is being kept from him: a blind
// problem he hasn't finished, the same rule loadProblems uses to blank it.
func (p *Problem) topicHidden() bool { return p.Blind && p.Status == StatusTodo }

var (
	notSlug    = regexp.MustCompile(`[^a-z0-9]+`)
	theorySlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

func slugify(title string) string {
	s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(s) > maxTheoryID {
		s = strings.TrimRight(s[:maxTheoryID], "-")
	}
	return s
}

func validText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

func cleanTheoryTitle(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	switch {
	case s == "":
		return "", TheoryInputError("the title is empty")
	case !validText(s):
		return "", TheoryInputError("the title has characters that can't be saved")
	case utf8.RuneCountInString(s) > MaxTheoryTitle:
		return "", TheoryInputError("the title can be at most 120 characters")
	}
	return s, nil
}

func cleanTheoryBody(s string) (string, error) {
	// Only blank lines go: spaces at the start of a line mean something in Markdown.
	s = strings.TrimRight(strings.TrimLeft(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), " \t\n")
	switch {
	case strings.TrimSpace(s) == "":
		return "", TheoryInputError("the body is empty")
	case !validText(s):
		return "", TheoryInputError("the body has characters that can't be saved")
	case utf8.RuneCountInString(s) > MaxTheoryBody:
		return "", TheoryInputError("the body can be at most 50,000 characters")
	}
	return s, nil
}

// cleanTheoryTopic returns "" for no topic. A topic the problem list already
// uses gets the list's spelling, so "greedy" and "Greedy" stay one topic.
func cleanTheoryTopic(s string, list *ProblemList) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if !validText(s) || utf8.RuneCountInString(s) > maxTheoryTopic {
		return "", TheoryInputError("the topic can be at most 80 characters")
	}
	for i := range list.Problems {
		if t := list.Problems[i].Topic; strings.EqualFold(t, s) {
			return t, nil
		}
	}
	return s, nil
}

// checkTheoryProblems tidies the IDs and refuses any that aren't on the list
// or whose topic is still hidden. The error never says what that topic is.
func checkTheoryProblems(ids []string, list *ProblemList) ([]string, error) {
	byID := make(map[string]*Problem, len(list.Problems))
	for i := range list.Problems {
		byID[list.Problems[i].ID] = &list.Problems[i]
	}
	out := []string{}
	var unknown, hidden []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if slices.Contains(out, id) || slices.Contains(unknown, id) || slices.Contains(hidden, id) {
			continue
		}
		switch p := byID[id]; {
		case p == nil:
			unknown = append(unknown, id)
		case p.topicHidden():
			hidden = append(hidden, id)
		default:
			out = append(out, id)
		}
	}
	var msgs []string
	if len(unknown) > 0 {
		msgs = append(msgs, "not on the problem list: "+strings.Join(unknown, ", "))
	}
	if len(hidden) > 0 {
		msgs = append(msgs, "can't be linked while the topic is hidden: "+strings.Join(hidden, ", "))
	}
	if len(msgs) > 0 {
		return nil, TheoryInputError(strings.Join(msgs, "; "))
	}
	return out, nil
}

// ---------- reads ----------

func loadTheory(ctx context.Context, q queryer, id string, list *ProblemList) (*TheoryPage, error) {
	p := TheoryPage{Problems: []TheoryProblem{}}
	err := q.QueryRowContext(ctx,
		`SELECT id, title, topic, body, version, created_at, updated_at FROM theory_pages WHERE id = $1`, id).
		Scan(&p.ID, &p.Title, &p.Topic, &p.Body, &p.Version, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	links, err := theoryLinks(ctx, q, list)
	if err != nil {
		return nil, err
	}
	for _, pr := range links[id] {
		p.Problems = append(p.Problems, TheoryProblem{ID: pr.ID, Title: pr.Title, Status: pr.Status})
	}
	return &p, nil
}

// theoryLinks returns the problems linked to each page, in order, without
// those that are off the list or whose topic is hidden.
func theoryLinks(ctx context.Context, q queryer, list *ProblemList) (map[string][]*Problem, error) {
	byID := make(map[string]*Problem, len(list.Problems))
	for i := range list.Problems {
		if p := &list.Problems[i]; !p.topicHidden() {
			byID[p.ID] = p
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT page_id, problem_id FROM theory_problems ORDER BY page_id, ord`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]*Problem{}
	for rows.Next() {
		var page, problem string
		if err := rows.Scan(&page, &problem); err != nil {
			return nil, err
		}
		if p := byID[problem]; p != nil {
			out[page] = append(out[page], p)
		}
	}
	return out, rows.Err()
}

// theoryByProblem returns the pages linked to each problem ID, by title.
func theoryByProblem(ctx context.Context, q queryer) (map[string][]TheoryRef, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT l.problem_id, t.id, t.title FROM theory_problems l JOIN theory_pages t ON t.id = l.page_id
		ORDER BY lower(t.title), t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]TheoryRef{}
	for rows.Next() {
		var problem string
		var ref TheoryRef
		if err := rows.Scan(&problem, &ref.ID, &ref.Title); err != nil {
			return nil, err
		}
		out[problem] = append(out[problem], ref)
	}
	return out, rows.Err()
}

// Theory returns one page.
func (s *Store) Theory(ctx context.Context, id string) (*TheoryPage, error) {
	list, err := loadProblems(ctx, s.db)
	if err != nil {
		return nil, err
	}
	return loadTheory(ctx, s.db, id, list)
}

// TheoryPages lists pages, most recently saved first. search looks in titles
// and bodies, topic in topic names; both ignore case and empty means any.
func (s *Store) TheoryPages(ctx context.Context, search, topic string) ([]TheoryMeta, error) {
	list, err := loadProblems(ctx, s.db)
	if err != nil {
		return nil, err
	}
	links, err := theoryLinks(ctx, s.db, list)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, topic, updated_at FROM theory_pages
		WHERE ($1 = '' OR strpos(lower(title || E'\n' || body), lower($1)) > 0)
		  AND ($2 = '' OR strpos(lower(COALESCE(topic, '')), lower($2)) > 0)
		ORDER BY updated_at DESC, id`, strings.TrimSpace(search), strings.TrimSpace(topic))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TheoryMeta{}
	for rows.Next() {
		m := TheoryMeta{ProblemIDs: []string{}}
		if err := rows.Scan(&m.ID, &m.Title, &m.Topic, &m.UpdatedAt); err != nil {
			return nil, err
		}
		for _, p := range links[m.ID] {
			m.ProblemIDs = append(m.ProblemIDs, p.ID)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---------- writes ----------

func linkTheory(ctx context.Context, tx *sql.Tx, id string, problemIDs []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM theory_problems WHERE page_id = $1`, id); err != nil {
		return err
	}
	for i, p := range problemIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO theory_problems (page_id, problem_id, ord) VALUES ($1, $2, $3)`, id, p, i); err != nil {
			return err
		}
	}
	return nil
}

// CreateTheory adds a page. Nothing is saved if anything about it is refused.
func (s *Store) CreateTheory(ctx context.Context, in TheoryCreate, now time.Time) (*TheoryPage, error) {
	title, err := cleanTheoryTitle(in.Title)
	if err != nil {
		return nil, err
	}
	body, err := cleanTheoryBody(in.Body)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		if id = slugify(title); id == "" {
			return nil, TheoryInputError("no ID can be made from that title: use some letters a to z or digits")
		}
	} else if len(id) > maxTheoryID || !theorySlug.MatchString(id) {
		return nil, TheoryInputError("the ID must be lowercase letters, digits and single dashes, like greedy-reach")
	}
	var out *TheoryPage
	err = s.write(ctx, func(tx *sql.Tx) error {
		ref := TheoryRef{ID: id}
		err := tx.QueryRowContext(ctx, `SELECT title FROM theory_pages WHERE id = $1`, id).Scan(&ref.Title)
		if err == nil {
			return TheoryExistsError{Page: ref}
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		list, err := loadProblems(ctx, tx)
		if err != nil {
			return err
		}
		topic, err := cleanTheoryTopic(in.Topic, list)
		if err != nil {
			return err
		}
		ids, err := checkTheoryProblems(in.ProblemIDs, list)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO theory_pages (id, title, topic, body, version, created_at, updated_at)
			VALUES ($1, $2, NULLIF($3, ''), $4, 1, $5, $5)`, id, title, topic, body, now); err != nil {
			return err
		}
		if err := linkTheory(ctx, tx, id, ids); err != nil {
			return err
		}
		out, err = loadTheory(ctx, tx, id, list)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateTheory saves changes to a page if it is still at in.Version, and
// otherwise returns a TheoryChangedError with the page as it is now.
func (s *Store) UpdateTheory(ctx context.Context, id string, in TheoryUpdate, now time.Time) (*TheoryPage, error) {
	var out *TheoryPage
	err := s.write(ctx, func(tx *sql.Tx) error {
		list, err := loadProblems(ctx, tx)
		if err != nil {
			return err
		}
		cur, err := loadTheory(ctx, tx, id, list)
		if err != nil {
			return err
		}
		if in.Version != cur.Version {
			return TheoryChangedError{Current: *cur}
		}
		title, body, topic := cur.Title, cur.Body, ""
		if cur.Topic != nil {
			topic = *cur.Topic
		}
		if in.Title != nil {
			if title, err = cleanTheoryTitle(*in.Title); err != nil {
				return err
			}
		}
		if in.Body != nil {
			if body, err = cleanTheoryBody(*in.Body); err != nil {
				return err
			}
		}
		if in.Topic != nil {
			if topic, err = cleanTheoryTopic(*in.Topic, list); err != nil {
				return err
			}
		}
		if in.ProblemIDs != nil {
			ids, err := checkTheoryProblems(in.ProblemIDs, list)
			if err != nil {
				return err
			}
			if err := linkTheory(ctx, tx, id, ids); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE theory_pages SET title = $1, topic = NULLIF($2, ''), body = $3, version = version + 1, updated_at = $4
			WHERE id = $5`, title, topic, body, now, id); err != nil {
			return err
		}
		out, err = loadTheory(ctx, tx, id, list)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteTheory removes a page and its links. The problems are untouched.
func (s *Store) DeleteTheory(ctx context.Context, id string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM theory_pages WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}
