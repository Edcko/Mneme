package mcp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/query"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const instructions = "Mneme is a knowledge graph built from engram memories. Use the graph_* tools " +
	"to see how entities (projects, tools, languages, files, people, concepts) relate and how those " +
	"relations changed over time. Evidence lines read `engram #<id> \"<title>\"`: fetch the full " +
	"memory with engram's mem_get_observation. Pass the same project name engram uses."

const projectDoc = "Project name, the same one engram uses for its memories. Omit it to cover every project."

type tools struct {
	q Queries
	r *refresher
}

func newTools(cfg Config) *tools {
	return &tools{q: cfg.Queries, r: newRefresher(cfg)}
}

func (t *tools) register(srv *server.MCPServer) {
	readOnly := []mcp.ToolOption{
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
	}
	add := func(name, title, desc string, h server.ToolHandlerFunc, opts ...mcp.ToolOption) {
		all := append([]mcp.ToolOption{mcp.WithTitleAnnotation(title), mcp.WithDescription(desc)}, readOnly...)
		srv.AddTool(mcp.NewTool(name, append(all, opts...)...), h)
	}

	add("graph_search", "Graph Search",
		"Find entities (projects, tools, languages, files, people, concepts) in the knowledge graph built from engram memories. "+
			"Use it to discover what the memories talk about before reading them one by one; it complements engram's mem_search, "+
			"which searches memory text. An empty query lists the most mentioned entities. Each result shows its #id, type, project and mention count.",
		t.search,
		mcp.WithString("query", mcp.Description("Text to match against entity names and summaries. Leave empty to list the most mentioned entities.")),
		mcp.WithString("project", mcp.Description(projectDoc)),
		mcp.WithString("type", mcp.Enum(entityTypeNames()...), mcp.Description("Only entities of this type.")),
		mcp.WithNumber("limit", mcp.Description(fmt.Sprintf("Maximum results (default %d, max %d).", query.DefaultLimit, query.MaxLimit))),
	)
	add("graph_entity", "Graph Entity",
		"Show one entity: what it is, its active relations (source -[predicate]-> target) and the engram memories that mention it. "+
			"Use it after graph_search, or when you know a name, to learn how something connects to the rest of the work. "+
			"Evidence lines are `engram #<id> \"<title>\"`: fetch the full memory with engram's mem_get_observation.",
		t.entity,
		mcp.WithString("entity", mcp.Required(), mcp.Description("Entity id such as `12` or `#12`, or its name.")),
		mcp.WithString("project", mcp.Description(projectDoc+" Helps resolve a name that exists in several projects.")),
	)
	add("graph_traverse", "Graph Traverse",
		"Walk the active relations around an entity, in both directions, to see what is connected to it within a few hops. "+
			"Use it to understand the surroundings of a tool, file or concept; the result says when it was cut short by the node limit.",
		t.traverse,
		mcp.WithString("entity", mcp.Required(), mcp.Description("Entity id such as `12` or `#12`, or its name.")),
		mcp.WithString("project", mcp.Description(projectDoc+" Helps resolve a name that exists in several projects.")),
		mcp.WithNumber("depth", mcp.Description(fmt.Sprintf("Hops from the entity (default %d, max %d).", query.DefaultDepth, query.MaxDepth))),
		mcp.WithNumber("max_nodes", mcp.Description(fmt.Sprintf("Maximum entities returned (default %d, max %d).", query.DefaultMaxNodes, query.MaxNodes))),
	)
	add("graph_history", "Graph History",
		"Show every relation an entity ever had, including the ones that stopped being true, with their validity dates. "+
			"Use it to answer what changed or what used to be the case, for example a replaced tool or a dropped decision.",
		t.history,
		mcp.WithString("entity", mcp.Required(), mcp.Description("Entity id such as `12` or `#12`, or its name.")),
		mcp.WithString("project", mcp.Description(projectDoc+" Helps resolve a name that exists in several projects.")),
	)
	add("graph_status", "Graph Status",
		"Show how big the knowledge graph is (entities, active and retired relations, memories), when it was last refreshed from engram and how that refresh went. "+
			"Use it to judge how current the graph is.",
		t.status,
		mcp.WithString("project", mcp.Description(projectDoc)),
	)
}

func entityTypeNames() []string {
	var names []string
	for _, e := range graph.EntityTypes() {
		names = append(names, string(e))
	}
	return names
}

// reply appends the refresh warning, when there is one, to an answer.
func reply(body, warn string) *mcp.CallToolResult {
	if warn != "" {
		body += "\n\n" + warn
	}
	return mcp.NewToolResultText(body)
}

func fail(format string, args ...any) *mcp.CallToolResult {
	return mcp.NewToolResultError(fmt.Sprintf(format, args...))
}

func (t *tools) search(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()
	project := stringArg(args, "project")
	typ := stringArg(args, "type")
	if typ != "" && !graph.EntityType(typ).Valid() {
		return fail("graph_search: unknown type %q; valid types: %s", typ, strings.Join(entityTypeNames(), ", ")), nil
	}
	limit, err := intArg(args, "limit")
	if err != nil {
		return fail("graph_search: %v", err), nil
	}
	warn := t.r.ensure(ctx, project)
	found, err := t.q.Search(ctx, query.EntityFilter{Project: project, Type: graph.EntityType(typ), Text: stringArg(args, "query"), Limit: limit})
	if err != nil {
		return fail("graph_search failed: %v", err), nil
	}
	return reply(formatSearch(found), warn), nil
}

// resolved is the shared prologue of the entity tools: it validates the
// arguments, refreshes and resolves the entity. A non-nil result is the
// complete answer.
func (t *tools) resolved(ctx context.Context, tool string, args map[string]any) (graph.Entity, string, *mcp.CallToolResult) {
	ref := stringArg(args, "entity")
	if ref == "" {
		return graph.Entity{}, "", fail("%s: the entity argument is required (an id such as #12, or a name)", tool)
	}
	project := stringArg(args, "project")
	return t.resolveRef(ctx, tool, project, ref)
}

func (t *tools) resolveRef(ctx context.Context, tool, project, ref string) (graph.Entity, string, *mcp.CallToolResult) {
	warn := t.r.ensure(ctx, project)
	e, err := t.q.Resolve(ctx, project, ref)
	var amb *query.AmbiguousError
	switch {
	case errors.As(err, &amb):
		return graph.Entity{}, "", reply(formatAmbiguous(amb), warn)
	case errors.Is(err, graph.ErrNotFound):
		return graph.Entity{}, "", fail("%s: no entity matches %q", tool, ref)
	case err != nil:
		return graph.Entity{}, "", fail("%s failed: %v", tool, err)
	}
	return e, warn, nil
}

func (t *tools) entity(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	e, warn, done := t.resolved(ctx, "graph_entity", req.GetArguments())
	if done != nil {
		return done, nil
	}
	d, err := t.q.Entity(ctx, e.ID)
	if err != nil {
		return notFoundOr(err, "graph_entity", e), nil
	}
	return reply(formatEntity(d), warn), nil
}

func (t *tools) traverse(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := req.GetArguments()
	depth, err := intArg(args, "depth")
	if err != nil {
		return fail("graph_traverse: %v", err), nil
	}
	maxNodes, err := intArg(args, "max_nodes")
	if err != nil {
		return fail("graph_traverse: %v", err), nil
	}
	e, warn, done := t.resolved(ctx, "graph_traverse", args)
	if done != nil {
		return done, nil
	}
	n, err := t.q.Traverse(ctx, e.ID, depth, maxNodes)
	if err != nil {
		return notFoundOr(err, "graph_traverse", e), nil
	}
	return reply(formatNeighborhood(n), warn), nil
}

func (t *tools) history(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	e, warn, done := t.resolved(ctx, "graph_history", req.GetArguments())
	if done != nil {
		return done, nil
	}
	relations, err := t.q.History(ctx, e.ID)
	if err != nil {
		return notFoundOr(err, "graph_history", e), nil
	}
	return reply(formatHistory(e, relations), warn), nil
}

func (t *tools) status(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	project := stringArg(req.GetArguments(), "project")
	// The outcome line below already reports a failed refresh.
	t.r.ensure(ctx, project)
	s, err := t.q.Stats(ctx, project)
	if err != nil {
		return fail("graph_status failed: %v", err), nil
	}
	a, ran := t.r.last(project)
	return mcp.NewToolResultText(formatStatus(s, a, ran, t.r.enabled())), nil
}

func notFoundOr(err error, tool string, e graph.Entity) *mcp.CallToolResult {
	if errors.Is(err, graph.ErrNotFound) {
		return fail("%s: entity #%d no longer exists", tool, e.ID)
	}
	return fail("%s failed: %v", tool, err)
}

func stringArg(args map[string]any, key string) string {
	switch v := args[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// intArg reads an optional whole number, accepting JSON numbers and numeric
// strings. Absent means zero, which the query service turns into its default.
func intArg(args map[string]any, key string) (int, error) {
	switch v := args[key].(type) {
	case nil:
		return 0, nil
	case float64:
		if v != float64(int(v)) {
			return 0, fmt.Errorf("%s must be a whole number, got %v", key, v)
		}
		return int(v), nil
	case int:
		return v, nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("%s must be a number, got %q", key, v)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("%s must be a number, got %v", key, v)
	}
}
