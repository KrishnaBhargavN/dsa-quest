package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxNoteChars is the longest a problem's note can get.
const MaxNoteChars = 10_000

var (
	// ErrNoteTooLong means the note would go over MaxNoteChars.
	ErrNoteTooLong = errors.New("notes can be at most 10,000 characters")
	// ErrNoNoteTarget means an attempt has no link, so a note can't be tied to a problem.
	ErrNoNoteTarget = errors.New("this attempt has no problem link, so it can't have a note")
)

// NoteChangedError means the note was edited somewhere else (another device, or
// Claude) since the editor loaded it. Saving would have lost that edit.
type NoteChangedError struct{ Current string }

func (NoteChangedError) Error() string { return "this note was changed somewhere else" }

// Note is what he wrote about one problem. Notes hang off url_key, like
// attempts and revisions, so one note covers every attempt at a problem and
// also works for problems that aren't on the list.
type Note struct {
	ProblemID string    `json:"problemId,omitempty"` // empty when the problem isn't on the list
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// NoteTarget says which problem a note is for: a list problem, or whatever an
// attempt was on. Set exactly one.
type NoteTarget struct {
	ProblemID string
	AttemptID int64
}

func (t NoteTarget) resolve(ctx context.Context, q queryer) (*problemRef, error) {
	if t.ProblemID != "" {
		return lookupProblem(ctx, q, t.ProblemID)
	}
	var r problemRef
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(url, ''), COALESCE(title, ''), COALESCE(url_key, '') FROM attempts WHERE id = $1 AND kind = 'problem'`,
		t.AttemptID).Scan(&r.url, &r.title, &r.urlKey)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if r.urlKey == "" {
		return nil, ErrNoNoteTarget
	}
	if r.title == "" {
		r.title = r.url
	}
	return &r, nil
}

// SetNote replaces a problem's note. An empty body deletes it. base, if given,
// is the text the edit started from; if the note no longer says that, nothing
// is saved and the error is a NoteChangedError.
func (s *Store) SetNote(ctx context.Context, t NoteTarget, body string, base *string, now time.Time) error {
	return s.editNote(ctx, t, now, func(old string) (string, error) {
		if base != nil && *base != old {
			return "", NoteChangedError{Current: old}
		}
		return body, nil
	})
}

// AppendNote adds a paragraph to the end of a problem's note, creating the
// note if there isn't one. What was already there is never changed.
func (s *Store) AppendNote(ctx context.Context, t NoteTarget, text string, now time.Time) error {
	if strings.TrimSpace(text) == "" {
		return ErrBadInput
	}
	return s.editNote(ctx, t, now, func(old string) (string, error) {
		if old == "" {
			return text, nil
		}
		return old + "\n\n" + strings.TrimSpace(text), nil
	})
}

func (s *Store) editNote(ctx context.Context, t NoteTarget, now time.Time, edit func(old string) (string, error)) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		ref, err := t.resolve(ctx, tx)
		if err != nil {
			return err
		}
		var old string
		err = tx.QueryRowContext(ctx, `SELECT body FROM problem_notes WHERE url_key = $1`, ref.urlKey).Scan(&old)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		body, err := edit(old)
		if err != nil {
			return err
		}
		body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
		if body == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM problem_notes WHERE url_key = $1`, ref.urlKey)
			return err
		}
		if strings.ContainsRune(body, 0) || !utf8.ValidString(body) {
			return ErrBadInput // Postgres text can't hold these
		}
		if utf8.RuneCountInString(body) > MaxNoteChars {
			return ErrNoteTooLong
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO problem_notes (url_key, title, url, body, updated_at) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (url_key) DO UPDATE SET
			  title = EXCLUDED.title, url = EXCLUDED.url, body = EXCLUDED.body, updated_at = EXCLUDED.updated_at`,
			ref.urlKey, ref.title, ref.url, body, now)
		return err
	})
}

// moveNote keeps a note with its problem when the problem's link changes. If
// the new link already has a note, the two are joined so neither is lost.
func moveNote(ctx context.Context, tx *sql.Tx, from, to, title, url string) error {
	if from == to || from == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO problem_notes (url_key, title, url, body, updated_at)
		SELECT $2, $3, $4, body, updated_at FROM problem_notes WHERE url_key = $1
		ON CONFLICT (url_key) DO UPDATE SET
		  title = EXCLUDED.title, url = EXCLUDED.url,
		  body = problem_notes.body || E'\n\n' || EXCLUDED.body,
		  updated_at = GREATEST(problem_notes.updated_at, EXCLUDED.updated_at)`, from, to, title, url); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM problem_notes WHERE url_key = $1`, from)
	return err
}

// Notes lists notes, most recently edited first. A non-empty query keeps only
// those whose title or text contains it, ignoring case.
func (s *Store) Notes(ctx context.Context, query string) ([]Note, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT COALESCE(p.id, ''), COALESCE(p.title, n.title), n.url, n.body, n.updated_at
		FROM problem_notes n LEFT JOIN problems p ON p.url_key = n.url_key AND p.active
		WHERE $1 = '' OR strpos(lower(COALESCE(p.title, n.title) || E'\n' || n.body), lower($1)) > 0
		ORDER BY n.updated_at DESC, n.url_key`, strings.TrimSpace(query))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.ProblemID, &n.Title, &n.URL, &n.Body, &n.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// notesByKey returns every note's text by url_key.
func notesByKey(ctx context.Context, q queryer) (map[string]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT url_key, body FROM problem_notes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, body string
		if err := rows.Scan(&k, &body); err != nil {
			return nil, err
		}
		out[k] = body
	}
	return out, rows.Err()
}

// ProblemDetail returns one list problem with every finished attempt at it, newest first.
func (s *Store) ProblemDetail(ctx context.Context, id string) (*Problem, []*Attempt, error) {
	list, err := loadProblems(ctx, s.db)
	if err != nil {
		return nil, nil, err
	}
	for i := range list.Problems {
		p := &list.Problems[i]
		if p.ID != id {
			continue
		}
		rows, err := s.db.QueryContext(ctx, `SELECT `+attemptCols+` FROM attempts a
			WHERE a.url_key = $1 AND a.kind = 'problem' AND a.ended_at IS NOT NULL ORDER BY a.started_at DESC`, p.urlKey)
		if err != nil {
			return nil, nil, err
		}
		attempts, err := scanAttempts(rows)
		return p, attempts, err
	}
	return nil, nil, ErrNotFound
}
