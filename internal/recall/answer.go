package recall

import (
	"errors"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// Limits of an answer.
const (
	// DefaultLimit is the number of memories answered when none is asked for.
	DefaultLimit = 5
	// MaxLimit is the largest number of memories one answer holds.
	MaxLimit = 20
	// DefaultMaxAge is how old the graph may be before a recall that is
	// allowed to refresh it does so.
	DefaultMaxAge = 10 * time.Minute
	// MaxTerms is the number of terms read from a question; the rest of a
	// longer question is ignored.
	MaxTerms = 16
	// ExcerptLength is the longest excerpt of a memory, in characters,
	// without counting the marks that say text was cut.
	ExcerptLength = 600
	// MaxEntities is the largest number of entities in an answer.
	MaxEntities = 5
	// MaxAssociated is the largest number of associations listed per entity.
	MaxAssociated = 5
	// MaxLinks is the largest number of links listed per memory.
	MaxLinks = 3
	// MaxReplaced is the largest number of replaced memories listed per
	// memory.
	MaxReplaced = 3
)

// ErrNoTerms means that the question holds nothing to search for: it is empty
// or made of stop words only.
var ErrNoTerms = errors.New("recall: the question has no words to search for")

// Request is one question.
type Request struct {
	// Question is what the user wants to know, in their own words.
	Question string
	// Project restricts the answer to one project; empty means every project.
	// The name is matched without regard to case and accents, and it means
	// every stored project it matches that way. A name that matches none
	// restricts nothing: every project is searched and a warning says so.
	Project string
	// Limit is the number of memories wanted. Zero or less means
	// DefaultLimit; more than MaxLimit means MaxLimit.
	Limit int
	// Refresh allows bringing the graph in step with the memory source before
	// answering. It happens only when the last run that covered the scope is
	// older than MaxAge, or when there was none.
	Refresh bool
	// MaxAge is how old the graph may be before Refresh acts. Zero or less
	// refreshes every time. It governs engram alone: the journal is read on
	// every request that Refresh allows and that can return journal memories.
	MaxAge time.Duration
	// Since and Until restrict the answer to the memories whose time is not
	// before Since and not after Until. A zero time leaves that side open.
	Since time.Time
	Until time.Time
	// Source restricts the answer to the memories of one source,
	// graph.SourceEngram or graph.SourceJournal; empty means every source.
	Source string
}

// Listing reports whether the request can be answered without a question:
// it names a time window or a source, and the memories in scope are then
// listed newest first.
func (r Request) Listing() bool {
	return !r.Since.IsZero() || !r.Until.IsZero() || r.Source != ""
}

// Answer is what the graph knows about a question. It is the JSON document
// that `mneme recall --json` prints.
//
// Terms, Entities and Memories are never nil, so they are always JSON arrays.
// Every time is in UTC and truncated to the second.
type Answer struct {
	Question string `json:"question"`
	// Project repeats the project of the request.
	Project string `json:"project,omitempty"`
	// Since, Until and Source repeat the window and the source of the
	// request, when it named them.
	Since  *time.Time `json:"since,omitempty"`
	Until  *time.Time `json:"until,omitempty"`
	Source string     `json:"source,omitempty"`
	// Terms are the words of the question that were searched for: lower case,
	// without accents, without stop words, in the order of the question.
	Terms []string `json:"terms"`
	// Entities are the entities of the graph that the question names, most
	// mentioned first.
	Entities []Entity `json:"entities"`
	// Memories are the memories that answer the question: first the notes
	// whose topic the question names, at most half of the answer rounded up,
	// then every other match; best match first in each part.
	Memories []Memory `json:"memories"`
	Graph    Graph    `json:"graph"`
	// Warnings say what could not be done, such as a refresh that failed.
	Warnings []string `json:"warnings,omitempty"`
}

// Entity is an entity that the question names.
type Entity struct {
	Name string           `json:"name"`
	Type graph.EntityType `json:"type"`
	// Mentions counts the current memories that mention the entity.
	Mentions int `json:"mentions"`
	// Projects lists the projects where the entity appears, in alphabetical
	// order. It is omitted when the answer covers exactly one project.
	Projects []string `json:"projects,omitempty"`
	// Associated lists the entities that memories mention together with this
	// one, heaviest first.
	Associated []Associate `json:"associated,omitempty"`
}

// Associate is an entity that goes together with another.
type Associate struct {
	Name string           `json:"name"`
	Type graph.EntityType `json:"type"`
	// Weight counts the memories that mention both.
	Weight int `json:"weight"`
}

// Memory is one memory of an answer. It is always a stored memory, and a
// current one whenever the graph knows a replacement.
type Memory struct {
	// ID is the memory's stable identity in its source.
	ID string `json:"id"`
	// Ref is the source-local numeric id, used to look the memory up there.
	Ref       int64     `json:"ref"`
	Title     string    `json:"title"`
	Type      string    `json:"type,omitempty"`
	Project   string    `json:"project,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	// Source is the source the memory came from: graph.SourceEngram or
	// graph.SourceJournal.
	Source string `json:"source"`
	// Private marks a memory whose text must not leave the machine. Its Title
	// is a safe line; its Excerpt is private text.
	Private bool `json:"private,omitempty"`
	// Excerpt is the part of the content that holds the most terms of the
	// question, on one line. Without a question it is the beginning of the
	// content.
	Excerpt string `json:"excerpt"`
	// Replaces lists older memories that this one replaced.
	Replaces []Reference `json:"replaces,omitempty"`
	// Links lists judged relations with other memories.
	Links []Link `json:"links,omitempty"`
}

// Reference names another memory.
type Reference struct {
	Ref   int64  `json:"ref"`
	Title string `json:"title"`
}

// Link is a judged relation between a memory of the answer and another one.
type Link struct {
	Kind graph.LinkKind `json:"kind"`
	// Ref and Title name the memory at the other end.
	Ref        int64   `json:"ref"`
	Title      string  `json:"title"`
	Confidence float64 `json:"confidence"`
	Reason     string  `json:"reason,omitempty"`
}

// Graph says how much the graph holds for the scope of the answer and how
// fresh it is.
type Graph struct {
	// Memories counts the stored memories.
	Memories int `json:"memories"`
	// IngestedAt is when the last ingestion run that covered the scope
	// finished; nil when there was none.
	IngestedAt *time.Time `json:"ingested_at,omitempty"`
}
