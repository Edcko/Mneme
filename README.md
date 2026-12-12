# Mneme

Mneme turns the memories you keep in [engram](https://github.com/Gentleman-Programming/engram)
into a temporal knowledge graph: which tools, languages, files and concepts
your projects mention, how they relate, and when each relation held.

It is a companion, not a replacement. Mneme reads engram through
`engram export`, keeps its own database, and never writes to engram.

> **Status: early.** Entities for tools, languages and files are dependable.
> Relations are not yet: read [Known limits](#known-limits) before trusting them.

## Quick path

```sh
go build -o mneme ./cmd/mneme   # needs Go 1.27.4 or newer, and engram on your PATH

./mneme ingest                  # build or refresh the graph
./mneme search sqlite           # find entities
./mneme entity SQLite --project myproject
./mneme tui                     # browse it
```

The first `ingest` over a few thousand memories takes tens of seconds. Later
runs only touch memories that changed and finish in about a second.

## Commands

| Command | What it does |
|---------|--------------|
| `mneme ingest [--project P] [--allow-empty]` | Refresh the graph from engram |
| `mneme search [text...] [--project P] [--type T] [--limit N]` | List entities, most mentioned first |
| `mneme entity <ref> [--project P]` | Show an entity, its relations and the memories that mention it |
| `mneme traverse <ref> [--project P] [--depth N] [--max-nodes N]` | Walk the neighborhood of an entity |
| `mneme history <ref> [--project P]` | Show every period in which a relation of the entity held |
| `mneme communities [--project P] [--limit N]` | List groups of connected entities |
| `mneme stats [--project P]` | Show how big the graph is |
| `mneme mcp` | Serve the graph to agents over MCP (stdio) |
| `mneme tui [--project P]` | Browse the graph in a terminal UI |

`<ref>` is an entity name or an id such as `#42`. A name that exists in several
projects is ambiguous: Mneme lists the candidates and asks for an id or
`--project`. Entity types are `project`, `tool`, `language`, `file`, `person`
and `concept`.

Exit codes: `0` success, `1` the command failed, `2` usage error.

## Use it from an agent (MCP)

For a client that reads an `mcpServers` map, such as a project `.mcp.json`:

```json
{
  "mcpServers": {
    "mneme": { "command": "mneme", "args": ["mcp"] }
  }
}
```

| Tool | Answers |
|------|---------|
| `graph_search` | Which entities match this text? |
| `graph_entity` | What is this entity, what relates to it, which memories mention it? |
| `graph_traverse` | What is around this entity? |
| `graph_history` | How did its relations change over time? |
| `graph_status` | How big is the graph and when was it last refreshed? |

The server refreshes the graph from engram before answering when the last
refresh is older than one minute, so agents never have to run `ingest`. Run
`mneme ingest` once before the first session: building the graph from scratch
takes much longer than a refresh, and the first tool call would wait for it.

Evidence is returned as engram observation ids; fetch the text with engram's
`mem_get_observation`.

## Configuration

| Variable | Default | Meaning |
|----------|---------|---------|
| `MNEME_DATA_DIR` | `~/.mneme` | Directory of Mneme's database (`mneme.db`) |
| `MNEME_ENGRAM_BIN` | `engram` | The engram executable to read from |

The data directory and the database are created for their owner only, because
the graph is derived from private memories.

## How it works

| Topic | Decision |
|-------|----------|
| Reading engram | One `engram export` into a private temporary directory that is removed afterwards. No other engram command is ever run. |
| Staying in sync | Each memory has a fingerprint. An unchanged memory costs no write. |
| Changed memories | Relations the memory no longer states are invalidated, never deleted, so history survives. |
| Deleted memories | Their relations are invalidated and their mentions removed. An empty export never retires the graph unless you pass `--allow-empty`. |
| Reading facts | Several memories can state the same relation. You see it once, valid while any memory states it. |
| Identity | An entity is unique per project, type and normalized name. Names are never merged by similarity. |
| Communities | Computed when asked, from the active relations. |

## Known limits

Extraction is rule based and was carried over from the original fork. Measured
on a real store:

- **Most relations are inferred, not stated.** When two tools or a language and
  a tool appear in the same memory, the rules record `usa` ("uses") between
  them. That is co-occurrence, and it is often false as a statement.
- **Pattern relations are unreliable.** Phrases such as "X depends on Y" are
  matched by regular expressions and frequently capture unrelated words.
- **Concepts and people are noisy.** Tools, languages and files come from
  curated lists and path patterns and are much cleaner.
- **Predicates are in Spanish**, as in the fork: `usa`, `depende_de`,
  `arreglado_en`, `extiende`, `reemplaza_a`, `parte_de`.

The extractor sits behind a port (`extract.Extractor`) and carries a version.
Replacing it re-derives the graph on the next `ingest`.

## Project layout

```text
cmd/mneme              composition root: the only place that knows every part
internal/graph         domain types and pure graph algorithms
internal/extract       the extraction port; rules/ is the rule-based extractor
internal/ingest        use case: bring a memory snapshot into the graph
internal/query         use case: search, detail, traversal, history, communities
internal/adapter       engram (source), sqlite (store), cli, mcp, tui
```

The core (`graph`, `extract`, `ingest`, `query`) imports only the standard
library. Adapters import the core and never each other. The tests in
`internal/archtest` fail when either rule is broken.

## Development

```sh
gofmt -l .          # prints nothing when formatted
go vet ./...
go test ./...       # add -short to skip the test that runs the real engram
```

The engram integration test runs `engram export` against an empty store in a
temporary directory (`ENGRAM_DATA_DIR`). No test reads your memories or your
graph.

## License

MIT. Portions are derived from engram, see [LICENSE](LICENSE).
