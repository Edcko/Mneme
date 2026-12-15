// Package recall answers a question from the stored memories and the graph in
// one call: the memories whose text matches, what they replaced, how they are
// linked, and the entities the question names.
package recall

import (
	"context"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// DocumentQuery selects stored memories by the words of their title and
// content. Matching ignores case and accents. A memory matches when it holds
// at least one of Words or a word that begins with one of Prefixes.
//
// Projects, Source, Type, Since and Until narrow the memories that can match.
// With Newest the words are not looked at: the query lists what those five
// leave.
type DocumentQuery struct {
	// Words are matched as whole words.
	Words []string
	// Prefixes are matched against the beginning of words.
	Prefixes []string
	// Projects restricts to these projects, by their exact names; empty means
	// every project. A memory without a project, as every journal memory is,
	// belongs to none of them.
	Projects []string
	// Source restricts to the memories of one source, such as
	// graph.SourceJournal; empty means every source.
	Source string
	// Type restricts to the memories of one type, such as graph.TypeNote;
	// empty means every type.
	Type string
	// Since and Until restrict to the memories whose UpdatedAt is not before
	// Since and not after Until. A zero time leaves that side open.
	Since time.Time
	Until time.Time
	// Newest lists the memories in scope instead of matching words: Words and
	// Prefixes are ignored.
	Newest bool
	// Limit caps the number of results. It is always positive.
	Limit int
}

// Store is the read side of the graph store, as far as recall needs it.
type Store interface {
	// SearchDocuments returns the stored memories that match q, current or
	// superseded, best match first: a memory ranks higher the more of the
	// query it holds and the rarer those words are, and a word in the title
	// counts more than one in the content. Ties go to the most recently
	// updated memory, then to the lower ID. A query with neither words nor
	// prefixes matches nothing, unless it asks for the newest.
	//
	// A query for the newest returns the memories in scope, current or
	// superseded, most recently updated first, then by the lower ID.
	//
	// Every document comes with its Source and with whether it is Private.
	//
	// The words of q are data: whatever characters they hold, they are never
	// read as query syntax.
	SearchDocuments(ctx context.Context, q DocumentQuery) ([]graph.Document, error)

	// Projects returns the names of the projects that have stored memories,
	// in alphabetical order. The empty name is not listed.
	Projects(ctx context.Context) ([]string, error)

	// Documents returns the stored memories with the given IDs, in no
	// particular order, each with its Source and with whether it is Private.
	// Unknown IDs are skipped.
	Documents(ctx context.Context, ids []string) ([]graph.Document, error)

	// Replaced returns the stored memories that the given ones replaced: the
	// ones whose SupersededBy is one of ids, in no particular order.
	Replaced(ctx context.Context, ids []string) ([]graph.Document, error)

	// LinksOf returns the stored links that have one of the given memories at
	// either end, in no particular order. Each link comes once.
	LinksOf(ctx context.Context, memoryIDs []string) ([]graph.Link, error)

	// EntitiesByKey returns the live entities whose canonical name equals
	// key, in project or in every project when project is empty.
	EntitiesByKey(ctx context.Context, project, key string) ([]graph.Entity, error)

	// EntitiesByID returns the entities with the given ids, in no particular
	// order. Unknown ids are skipped.
	EntitiesByID(ctx context.Context, ids []int64) ([]graph.Entity, error)

	// RelationsOf returns the relations that touch any of ids as source or
	// target, one per memory that asserts each, most recent ValidFrom first.
	// Invalidated relations are included only when includeInvalid is true.
	RelationsOf(ctx context.Context, ids []int64, includeInvalid bool) ([]graph.Relation, error)

	// Evidence returns up to limit current memories that mention the entity,
	// most recently updated first.
	Evidence(ctx context.Context, entityID int64, limit int) ([]graph.MemoryRef, error)

	// Stats counts what the graph holds for project, or everywhere when
	// project is empty, and says when the last ingestion run that covered
	// that scope finished.
	Stats(ctx context.Context, project string) (graph.Stats, error)
}

// Refresher brings the graph in step with the memory source.
type Refresher interface {
	Run(ctx context.Context, o ingest.Options) (ingest.Report, error)
}
