// Package mcp serves the graph to AI agents over the Model Context Protocol.
// It is a driving adapter over the query and ingest use cases.
package mcp

import (
	"context"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/query"
	"github.com/mark3labs/mcp-go/server"
)

// Queries is the read side the tools need. *query.Service satisfies it.
type Queries interface {
	Search(ctx context.Context, f query.EntityFilter) ([]graph.Entity, error)
	Resolve(ctx context.Context, project, ref string) (graph.Entity, error)
	Entity(ctx context.Context, id int64) (query.EntityDetail, error)
	Traverse(ctx context.Context, seed int64, depth, maxNodes int) (graph.Neighborhood, error)
	History(ctx context.Context, id int64) ([]graph.Relation, error)
	Stats(ctx context.Context, project string) (graph.Stats, error)
}

// Ingester refreshes the graph from engram. *ingest.Service satisfies it.
type Ingester interface {
	Run(ctx context.Context, o ingest.Options) (ingest.Report, error)
}

// Config wires the server.
type Config struct {
	Queries  Queries
	Ingester Ingester
	// Freshness is how long a refresh stays valid. Zero disables automatic
	// refresh.
	Freshness time.Duration
	Version   string
	// Now is the clock; it defaults to time.Now.
	Now func() time.Time
}

// New builds the MCP server with the graph tools registered.
func New(cfg Config) *server.MCPServer {
	version := cfg.Version
	if version == "" {
		version = "dev"
	}
	srv := server.NewMCPServer(
		"mneme",
		version,
		server.WithToolCapabilities(true),
		server.WithInstructions(instructions),
	)
	newTools(cfg).register(srv)
	return srv
}

// ServeStdio serves the tools over stdin and stdout until the client leaves.
func ServeStdio(cfg Config) error {
	return server.ServeStdio(New(cfg))
}
