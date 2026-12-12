# Mneme

Mneme answers questions from the memories you keep in
[engram](https://github.com/Gentleman-Programming/engram). It turns them into a
temporal knowledge graph (which tools, languages, files and concepts your
projects mention, what appears next to what, and when) and `mneme recall`
returns the memories, links and entities that match a question.

It is a companion, not a replacement. Mneme reads engram through
`engram export`, keeps its own database, and never writes to engram.

> **Status: early.** Recall matches words, not meaning, and entities come from
> a fixed vocabulary: read [Known limits](#known-limits).

## Quick path

```sh
go build -o mneme ./cmd/mneme   # needs Go 1.27.4 or newer, and engram on your PATH

./mneme ingest                  # build or refresh the graph
./mneme recall "why did we choose kafka for the queue?"
./mneme search sqlite           # find entities
./mneme entity SQLite --project myproject
./mneme tui                     # browse it
```

The first `ingest` over a few thousand memories takes about ten seconds. Later
runs only touch memories that changed and finish in about a second.

## Commands

| Command | What it does |
|---------|--------------|
| `mneme ingest [--project P] [--allow-empty]` | Refresh the graph from engram |
| `mneme search [text...] [--project P] [--type T] [--limit N]` | List entities, most mentioned first |
| `mneme recall [--project P] [--limit N] [--json] [--max-age D] [--no-refresh] [--] <question...>` | Answer a question from the memories ([details](#ask-a-question)) |
| `mneme entity <ref> [--project P]` | Show an entity, its relations and the memories that mention it |
| `mneme traverse <ref> [--project P] [--depth N] [--max-nodes N]` | Walk the neighborhood of an entity |
| `mneme history <ref> [--project P]` | Show every period in which a relation of the entity held |
| `mneme communities [--project P] [--limit N]` | List groups of connected entities |
| `mneme stats [--project P]` | Show how big the graph is |
| `mneme mcp` | Serve the graph to agents over MCP (stdio) |
| `mneme tui [--project P]` | Browse the graph in a terminal UI |

`<ref>` is an entity name or an id such as `#42`. A name that exists in several
projects is ambiguous: Mneme lists the candidates and asks for an id or
`--project`. Entity types are `project`, `tool`, `language`, `file` and
`concept`; `person` is still accepted, but the current rules extract none.

Exit codes: `0` success, `1` the command failed, `2` usage error.

## Ask a question

```sh
mneme recall --project demo why kafka for the job queue ordering
```

```text
entities:
  Kafka (tool) 2 mentions
    associated with: Docker (tool, 2), Redis (tool, 1)

memories:
  #2  decision  demo  2026-11-10  Queue choice, revised
    Kafka replaces Redis for the job queue: ordering matters. It runs on Docker.
    replaces #1 Queue choice
    related #3 Docker networking fix (0.80): Same queue migration.
  #3  bugfix  demo  2026-11-12  Docker networking fix
    Kafka brokers were unreachable from Docker until the advertised listeners were set.
    related #2 Queue choice, revised (0.80): Same queue migration.
```

`recall` searches the title and text of your memories for the words of the
question, without regard to case and accents, and answers with:

- **Memories**, best match first. A memory that a later one superseded never
  answers: the current one does, and lists what it `replaces`. Each memory
  carries an excerpt around the matching words and the links a judge settled
  in engram (`related`, `compatible`, `scoped`, `conflicts_with`).
- **Entities** the question names, with how many memories mention each and what
  appears next to it most often.

| Option | Default | Meaning |
|--------|---------|---------|
| `--project P` | every project | Restrict to a project. The name is matched without regard to case and accents and means every project it matches that way. A name that matches none restricts nothing, and a warning says so. |
| `--limit N` | `5` | How many memories, at most `20`. |
| `--json` | off | Print one line with one JSON document instead of text. |
| `--max-age D` | `10m` | Refresh the graph from engram first when the last refresh is older than this (`90s`, `2h`). `0` always refreshes. |
| `--no-refresh` | off | Answer from what is stored, whatever its age. |
| `--` | | Everything after it belongs to the question, even if it looks like an option. |

A refresh that fails does not fail the command: the answer comes from what is
stored and a warning says so. Warnings go to stderr, or into `warnings` with
`--json`. A question with no words to search for (only words such as "the" or
"de") is a usage error.

The JSON document, for programs:

| Field | Content |
|-------|---------|
| `question`, `project` | What was asked, as given |
| `terms` | The words that were searched for |
| `entities[]` | `name`, `type`, `mentions`, `projects` (omitted when the answer covers one project), `associated[]` (`name`, `type`, `weight`: the number of memories where both appear) |
| `memories[]` | `id` (engram's sync id), `ref` (engram's observation id), `title`, `type`, `project`, `updated_at`, `excerpt`, `replaces[]` (`ref`, `title`), `links[]` (`kind`, `ref`, `title`, `confidence`, `reason`) |
| `graph` | `memories` stored for what the answer covers and `ingested_at`, the last finished refresh |
| `warnings[]` | Omitted when there is none |

`entities` and `memories` are always arrays, never `null`. Times are UTC.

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
the database holds a copy of the text of your memories. A database written by
an earlier version is upgraded in place the first time it is opened, and closed
to everybody but its owner; the memories' text arrives with the next `ingest`.

## How it works

| Topic | Decision |
|-------|----------|
| Reading engram | One `engram export` into a private temporary directory that is removed afterwards. No other engram command is ever run. |
| Staying in sync | Each memory has a fingerprint. An unchanged memory costs no write. |
| Memory text | Mneme keeps the type, title and text of each memory in its own database, with a full-text index, so a question needs neither engram nor the network. The copy is removed when engram no longer has the memory. |
| Judged links | The links between memories that a judge settled in engram are imported: `related`, `compatible`, `scoped`, `supersedes`, `conflicts_with`. Pending ones and `not_conflict` are left out. |
| Links between projects | `ingest --project P` reads only project P from engram, and engram leaves out of that the links that reach another project. Such links, and what they replace, are imported by `ingest` without `--project` and stay as that run left them in between. |
| Superseded memories | When a judged link says a memory supersedes another, the older one stops contributing facts to the graph. It stays stored and searchable, and `recall` answers with the one that replaced it. |
| Changed memories | Relations the memory no longer states are invalidated, never deleted, so history survives. |
| Deleted memories | Their relations are invalidated and their mentions removed. An empty export never retires the graph unless you pass `--allow-empty`. |
| Reading facts | Several memories can state the same relation. You see it once, valid while any memory states it. |
| Identity | An entity is unique per project, type and normalized name. Names are never merged by similarity. |
| Communities | Computed when asked, from the active relations. |

## Known limits

- **Recall matches words, not meaning.** A question finds a memory only when
  they share a word, or the beginning of one. A question in Spanish does not
  find a memory written in English unless a name appears in both.
- **Entities come from a fixed vocabulary.** Tools, languages and concepts come
  from curated lists, files from path patterns. A name outside them, such as
  the name of your own project, is not an entity: `recall` still finds it in
  the text, but reports nothing under `entities`.
- **The only relation is association.** When two tools, or a language and a
  tool, appear in the same memory, the rules record `asociado_con` ("associated
  with") between them, once per pair, weighted by the number of memories. It
  says they appear together, not that one uses or depends on the other.
- **Session summaries are long** and match many questions, so they often rank
  among the answers.

The extractor sits behind a port (`extract.Extractor`) and carries a version
(`rules-2`). Replacing it re-derives the graph on the next `ingest`; relations
that the earlier rules stated are invalidated, not deleted, so `history` still
shows them.

## Project layout

```text
cmd/mneme              composition root: the only place that knows every part
internal/graph         domain types and pure graph algorithms
internal/extract       the extraction port; rules/ is the rule-based extractor
internal/ingest        use case: bring a memory snapshot into the graph
internal/query         use case: search, detail, traversal, history, communities
internal/recall        use case: answer a question from the memories and the graph
internal/adapter       engram (source), sqlite (store), cli, mcp, tui
```

The core (`graph`, `extract`, `ingest`, `query`, `recall`) imports only the
standard library. Adapters import the core and never each other. The tests in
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
