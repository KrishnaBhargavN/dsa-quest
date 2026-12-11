package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dsaquest/internal/game"
	"dsaquest/internal/store"
)

type listTheoryArgs struct {
	Search string `json:"search,omitempty" jsonschema:"text to find in a page's title or body"`
	Topic  string `json:"topic,omitempty" jsonschema:"part of a topic name, such as greedy"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many to return, 1 to 100. Default 50."`
}

type getTheoryArgs struct {
	TheoryID string `json:"theoryId" jsonschema:"the page's ID, such as greedy-reach"`
}

type createTheoryArgs struct {
	Title      string   `json:"title" jsonschema:"at most 120 characters"`
	Body       string   `json:"body" jsonschema:"Markdown, at most 50,000 characters. Headings, lists, tables and fenced code are rendered; raw HTML is not."`
	Topic      string   `json:"topic,omitempty" jsonschema:"one topic. Reuse a topic name from list_problems where it fits, such as Greedy or DP - linear."`
	ProblemIDs []string `json:"problemIds,omitempty" jsonschema:"IDs of problems on the list that this page relates to, such as lc-45. Problems with topicHidden can't be linked."`
	TheoryID   string   `json:"theoryId,omitempty" jsonschema:"the page's ID: lowercase letters, digits and dashes, such as greedy-reach. Made from the title if left out."`
}

type updateTheoryArgs struct {
	TheoryID   string   `json:"theoryId" jsonschema:"the page's ID, such as greedy-reach"`
	Version    int      `json:"version" jsonschema:"the version from the last get_theory, create_theory or update_theory result"`
	Title      *string  `json:"title,omitempty" jsonschema:"new title. Leave out to keep it."`
	Body       *string  `json:"body,omitempty" jsonschema:"the whole new body in Markdown; it replaces the old one. Leave out to keep it."`
	Topic      *string  `json:"topic,omitempty" jsonschema:"new topic, or an empty string for none. Leave out to keep it."`
	ProblemIDs []string `json:"problemIds,omitempty" jsonschema:"the whole new list of linked problem IDs; it replaces the old one, and an empty list removes every link. Leave out to keep it."`
}

func (s *Server) addTheoryTools(srv *mcp.Server, read func(string) *mcp.ToolAnnotations, write func(string, bool, bool) *mcp.ToolAnnotations) {
	addTool(srv, &mcp.Tool{
		Name: "list_theory", Annotations: read("List theory pages"),
		Description: "The user's theory pages: write-ups of a concept or pattern that spans several problems. Most recently updated first, without their bodies.",
	}, s.mcpListTheory)
	addTool(srv, &mcp.Tool{
		Name: "get_theory", Annotations: read("Get a theory page"),
		Description: "One theory page in full: its Markdown body, linked problems with their status, and the version that update_theory needs.",
	}, s.mcpGetTheory)
	addTool(srv, &mcp.Tool{
		Name: "create_theory", Annotations: write("Create a theory page", false, false),
		Description: "Create a theory page. Use only when the user asks. Fails without creating anything if the ID is taken or a problem can't be linked.",
	}, s.mcpCreateTheory)
	addTool(srv, &mcp.Tool{
		Name: "update_theory", Annotations: write("Update a theory page", true, false),
		Description: "Change a theory page. Use only when the user asks. body and problemIds replace the whole value. Needs the version from the last read; if the page has changed since, nothing is saved and the current version and body come back to merge with.",
	}, s.mcpUpdateTheory)
}

// theoryError words a store error for Claude.
func theoryError(err error) error {
	var exists store.TheoryExistsError
	var changed store.TheoryChangedError
	var input store.TheoryInputError
	switch {
	case errors.As(err, &exists):
		return usageError(exists.Error() + ". Nothing was created. Change that page with update_theory, or pick another theoryId")
	case errors.As(err, &changed):
		return usageError(fmt.Sprintf("the page has changed since the version you gave, so nothing was saved. Merge your change into the current body and retry with the current version.\ncurrent version: %d\ncurrent body:\n%s",
			changed.Current.Version, changed.Current.Body))
	case errors.As(err, &input):
		return usageError(input.Error())
	case errors.Is(err, store.ErrNotFound):
		return usageError("no theory page with that ID. Look it up with list_theory")
	}
	return err
}

func theoryResult(p *store.TheoryPage, err error) (any, error) {
	if err != nil {
		return nil, theoryError(err)
	}
	p.CreatedAt, p.UpdatedAt = p.CreatedAt.In(game.IST), p.UpdatedAt.In(game.IST)
	return p, nil
}

func (s *Server) mcpListTheory(ctx context.Context, in listTheoryArgs) (any, error) {
	pages, err := s.store.TheoryPages(ctx, in.Search, in.Topic)
	if err != nil {
		return nil, err
	}
	total := len(pages)
	pages = pages[:min(total, clampLimit(in.Limit, 50, 100))]
	for i := range pages {
		pages[i].UpdatedAt = pages[i].UpdatedAt.In(game.IST)
	}
	return map[string]any{"total": total, "pages": pages}, nil
}

func (s *Server) mcpGetTheory(ctx context.Context, in getTheoryArgs) (any, error) {
	return theoryResult(s.store.Theory(ctx, strings.TrimSpace(in.TheoryID)))
}

func (s *Server) mcpCreateTheory(ctx context.Context, in createTheoryArgs) (any, error) {
	return theoryResult(s.store.CreateTheory(ctx, store.TheoryCreate{
		ID: in.TheoryID, Title: in.Title, Topic: in.Topic, Body: in.Body, ProblemIDs: in.ProblemIDs,
	}, s.now()))
}

func (s *Server) mcpUpdateTheory(ctx context.Context, in updateTheoryArgs) (any, error) {
	if in.Title == nil && in.Body == nil && in.Topic == nil && in.ProblemIDs == nil {
		return nil, usageError("nothing to change: give title, body, topic or problemIds")
	}
	return theoryResult(s.store.UpdateTheory(ctx, strings.TrimSpace(in.TheoryID), store.TheoryUpdate{
		Version: in.Version, Title: in.Title, Topic: in.Topic, Body: in.Body, ProblemIDs: in.ProblemIDs,
	}, s.now()))
}
