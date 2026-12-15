# Mneme

Mneme answers questions from the memories you keep in
[engram](https://github.com/Gentleman-Programming/engram) and from the journal
the voice assistant Akroa keeps of what it heard and did. It turns engram's
memories into a temporal knowledge graph (which tools, languages, files and
concepts your projects mention, what appears next to what, and when) and
`mneme recall` returns the memories, links and entities that match a question,
or the memories of a period of time.

It is a companion, not a replacement. Mneme reads engram through
`engram export` and the journal from its files, keeps its own database, and
never writes to either. Each source is optional: Mneme works with engram
alone, with the journal alone, or with both.

> **Status: early.** Recall matches words, not meaning, and entities come from
> a fixed vocabulary: read [Known limits](#known-limits).

## Quick path

```sh
go install github.com/Edcko/Mneme/v2/cmd/mneme@latest   # needs Go 1.27.4 or newer, and engram on your PATH

mneme ingest                  # build or refresh the graph
mneme recall "why did we choose kafka for the queue?"
mneme recall --since 2h       # what was remembered in the last two hours
mneme search sqlite           # find entities
mneme entity SQLite --project myproject
mneme tui                     # browse it
```

`go install` puts `mneme` in Go's bin directory (`go env GOBIN`, or
`$(go env GOPATH)/bin` when that is empty), which has to be on your `PATH`.
From a checkout, `go build -o mneme ./cmd/mneme` builds the same program.

The first `ingest` over a few thousand memories takes about ten seconds. Later
runs only touch memories that changed and finish in about a second.

### Versions

Mneme's own releases start at `v2`, which is why the path to install ends in
`/v2`. The tags up to `v1.11.0` in this repository are engram's releases, kept
from the time the repository was a fork of it: the same command without `/v2`
finds those and fails. `mneme version` prints the version in use.

## Commands

| Command | What it does |
|---------|--------------|
| `mneme ingest [--project P] [--allow-empty]` | Refresh the graph from engram and from [the journal](#the-assistants-journal) |
| `mneme search [text...] [--project P] [--type T] [--limit N]` | List entities, most mentioned first |
| `mneme recall [--project P] [--since T] [--until T] [--source S] [--limit N] [--json] [--max-age D] [--no-refresh] [--] [question...]` | Answer a question from the memories, or list them by time and source ([details](#ask-a-question)) |
| `mneme entity <ref> [--project P]` | Show an entity, its relations and the memories that mention it |
| `mneme traverse <ref> [--project P] [--depth N] [--max-nodes N]` | Walk the neighborhood of an entity |
| `mneme history <ref> [--project P]` | Show every period in which a relation of the entity held |
| `mneme communities [--project P] [--limit N]` | List groups of connected entities |
| `mneme stats [--project P]` | Show how big the graph is |
| `mneme mcp` | Serve the graph to agents over MCP (stdio) |
| `mneme tui [--project P]` | Browse the graph in a terminal UI |
| `mneme version` | Print the version: the release the program was installed from, or the one of its commit when it was built from a checkout |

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

- **Memories**, best match first; a note whose topic the question names comes
  before them ([notes answer first](#the-assistants-journal)). A memory that a
  later one superseded never answers: the current one does, and lists what it
  `replaces`. Each memory carries an excerpt around the matching words and the
  links a judge settled in engram (`related`, `compatible`, `scoped`,
  `conflicts_with`).
- **Entities** the question names, with how many memories mention each and what
  appears next to it most often.

| Option | Default | Meaning |
|--------|---------|---------|
| `--project P` | every project | Restrict to a project. The name is matched without regard to case and accents and means every project it matches that way. A name that matches none restricts nothing, and a warning says so. The journal has no projects, so no journal memory answers. |
| `--since T` | | Only memories from `T` on, by the memory's own time. |
| `--until T` | | Only memories up to `T`. |
| `--source S` | every source | Only memories of one source: `engram` or `journal`. |
| `--limit N` | `5` | How many memories, at most `20`. |
| `--json` | off | Print one line with one JSON document instead of text. |
| `--max-age D` | `10m` | Refresh the graph from engram first when the last refresh is older than this (`90s`, `2h`). `0` always refreshes. It governs engram alone. |
| `--no-refresh` | off | Answer from what is stored, whatever its age. Nothing is read: neither engram nor the journal. |
| `--` | | Everything after it belongs to the question, even if it looks like an option. |

`T` is one of three things:

| Form | Example | Means |
|------|---------|-------|
| A span | `30m`, `2h`, `3d`, `1w` | That long before now |
| A date | `2026-12-11` | In local time: its first instant for `--since`, its last for `--until` |
| A time | `2026-12-11T08:30:00-06:00` | That instant (RFC 3339) |

With `--since`, `--until` or `--source` the question may be left out: the
memories in scope are then listed, newest first, up to `--limit`.

```sh
mneme recall --since 2h                      # the last two hours, newest first
mneme recall --source journal --since 1d     # what the assistant heard and did today
mneme recall --until 2026-12-11 deploy       # "deploy", up to the end of that day
```

A refresh that fails does not fail the command: the answer comes from what is
stored and a warning says so. Warnings go to stderr, or into `warnings` with
`--json`. Without `--since`, `--until` and `--source`, a question with no words
to search for (only words such as "the" or "de") is a usage error. So is a
value none of the three options understands, an empty one included (`--since=`
is not the same as no `--since`), and a `--since` later than `--until`.

The journal is read on every `recall` that can return its memories (no
`--project`, and `--source` not `engram`), unless `--no-refresh` is given.
`recall --source journal` never runs engram.

The JSON document, for programs:

| Field | Content |
|-------|---------|
| `question`, `project` | What was asked, as given |
| `since`, `until`, `source` | The window and the source, when they were given; the times in UTC |
| `terms` | The words that were searched for; empty when the memories were listed |
| `entities[]` | `name`, `type`, `mentions`, `projects` (omitted when the answer covers one project), `associated[]` (`name`, `type`, `weight`: the number of memories where both appear) |
| `memories[]` | `id` (engram's sync id; `journal:turn:…` or `journal:note:…` for the journal), `ref` (engram's observation id; `0` for the journal), `title`, `type`, `project`, `updated_at`, `source` (`engram` or `journal`), `private` (`true`, or omitted), `excerpt`, `replaces[]` (`ref`, `title`), `links[]` (`kind`, `ref`, `title`, `confidence`, `reason`) |
| `graph` | `memories` stored for what the answer covers and `ingested_at`, the last finished refresh |
| `warnings[]` | Omitted when there is none |

`entities` and `memories` are always arrays, never `null`. Times are UTC.

For a private memory, `title` is a safe line and `excerpt` is private text: a
program that hands the answer to a model outside this machine must leave the
`excerpt` of every private memory out. See [the journal](#the-assistants-journal).

## The assistant's journal

The journal is the private record the voice assistant Akroa keeps of what it
heard, what it did and what it was asked to remember. Mneme reads it as a
second source next to engram and answers over both with one `recall`. Mneme
only reads those files.

| Where Mneme looks, in this order | |
|---|---|
| `MNEME_JOURNAL_DIR` | When set |
| `AKROA_MEMORY_DIR` | The assistant's own variable: it starts `mneme` with its environment |
| `~/.local/share/akroa/memory` | The assistant's default |

What becomes a memory:

| In the journal | In Mneme |
|---|---|
| One turn: what was heard, each tool that ran, what was answered or sent | One memory of type `action`, titled by the phrase that was heard, dated by its last event |
| One note the assistant was asked to remember | One memory of type `note`, titled by its topic |
| A newer note on the same topic | Replaces the older one: `recall` answers with the newer and lists what it `replaces` |
| A request to forget a topic | Its notes leave the graph, and so do the earlier turns that mention the topic. The files keep every line: removing the `forget` line by hand brings them back |

A journal memory has no project, no number and no entities: it is found by its
words and by its time. In the text output it prints without a number.

**Notes answer first.** When a word of the question matches a word of a note's
topic, that note leads the answer, ahead of every other match. A note is a few
words, so memories that repeat the same words would otherwise push it out of
the answer. At most half of the answer, rounded up, is led this way (3 of the
default 5), best match first; the rest keeps its order. A note whose text holds
the words while its topic does not stays where its match puts it. No note leads
a listing by time, nor an answer narrowed to a project or to `--source engram`,
which hold no journal memory.

A turn is written as it happens, so the turn that asks a question is already
in the journal when the question is answered and can be part of its own answer.

**Forgetting.** A request to forget a topic takes out of the graph, besides the
notes of that topic, every turn that began at or before the request and
mentions the topic, the turn that asks to forget included. A turn mentions the
topic when it holds every word of it, function words aside, in what was heard,
said, sent or returned, or in a value a tool ran with. Each word is found the
way `recall` finds it: as the beginning of a word when it has 4 characters or
more, and by its singular. So a turn that used the word for another reason
stops answering too. The names of tools, of their arguments and of sessions do
not count, and a topic made of function words alone retires no turn. Nothing
leaves the files, and what is said after the request is kept.

**Private memories.** A turn is private when part of it never went through a
cloud model: speech sent straight to a coding session, a permission decided by
voice, a turn handled by a local model. Its title is a safe line that quotes
nothing; its text is shown only by `mneme recall`, marked `(private)`. A note
written in such a turn is private too: the safe line is its title, and its
topic opens its text, so it is still found by its topic.

The journal is reachable only through `mneme recall` on this machine. Mneme's
MCP server and TUI do not show memory text today, and that stays.

**Ingesting.** `mneme ingest` runs engram, then the journal, and prints one
report under `engram:` and one under `journal:`. `mneme ingest --project P`
leaves the journal out, because it has no projects. When engram is not
installed and there is a journal, that is a warning and the command succeeds.
A line of the journal that cannot be read is skipped with a warning that names
the file and the line, never the text.

**Deleting.** Mneme's database holds a copy of the journal's text. Delete a
daily file, or the whole directory, and its memories leave the graph the next
time the journal is read: at the next `mneme ingest`, or at the next
`mneme recall` that reads it. To leave nothing behind in the database file,
delete `mneme.db` together with `mneme.db-wal` and `mneme.db-shm`:
`mneme ingest` builds it again from what is left.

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
`mem_get_observation`. The journal's memories have no entities, so none of
them appears here.

## Configuration

| Variable | Default | Meaning |
|----------|---------|---------|
| `MNEME_DATA_DIR` | `~/.mneme` | Directory of Mneme's database (`mneme.db`) |
| `MNEME_ENGRAM_BIN` | `engram` | The engram executable to read from |
| `MNEME_JOURNAL_DIR` | `$AKROA_MEMORY_DIR`, then `~/.local/share/akroa/memory` | Directory of the assistant's journal |

The data directory and the database are created for their owner only, because
the database holds a copy of the text of your memories. A database written by
an earlier version is upgraded in place the first time it is opened, and closed
to everybody but its owner. An earlier `mneme` then refuses the file, because
its shape is newer than the one it knows: to go back, delete `mneme.db` and run
`mneme ingest` with the earlier program. Before the first run of this version,
stop the programs of the earlier one that are still running (an MCP server a
client keeps open, the TUI): one that already has the file open does not notice
the upgrade, and when it refreshes it may remove the journal's memories from
the graph. They return the next time the journal is read.

## How it works

| Topic | Decision |
|-------|----------|
| Reading engram | One `engram export` into a private temporary directory that is removed afterwards. No other engram command is ever run. |
| Reading the journal | Its files are read as they are, whole, at every run. A last line that is not finished is left for the next run: the assistant may be writing it. |
| Sources | Every memory belongs to one source, engram or the journal. A run of one source never changes or removes a memory of the other. |
| Staying in sync | Each memory has a fingerprint. An unchanged memory costs no write. |
| Memory text | Mneme keeps the type, title and text of each memory in its own database, with a full-text index, so a question needs neither engram nor the network. The copy is removed when engram no longer has the memory. |
| Judged links | The links between memories that a judge settled in engram are imported: `related`, `compatible`, `scoped`, `supersedes`, `conflicts_with`. Pending ones and `not_conflict` are left out. |
| Links between projects | `ingest --project P` reads only project P from engram, and engram leaves out of that the links that reach another project. Such links, and what they replace, are imported by `ingest` without `--project` and stay as that run left them in between. |
| Superseded memories | When a judged link says a memory supersedes another, the older one stops contributing facts to the graph. It stays stored and searchable, and `recall` answers with the one that replaced it. |
| Changed memories | Relations the memory no longer states are invalidated, never deleted, so history survives. |
| Deleted memories | Their relations are invalidated and their mentions removed. An empty export never retires the graph unless you pass `--allow-empty`. A journal with no files retires its memories without it: deleting the files is how the journal is pruned. |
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
- **The journal is read whole at every run**, and so at every `recall` that
  reads it. That is fast for months of use and will need an index of what was
  already read when the journal grows large.
- **Journal memories have no entities.** The rules know the vocabulary of
  software projects, not of what a voice assistant does.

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
internal/adapter       engram and journal (sources), sqlite (store), cli, mcp, tui
```

The core (`graph`, `extract`, `ingest`, `query`, `recall`) imports only the
standard library. Adapters import the core and never each other. The tests in
`internal/archtest` fail when either rule is broken.

`odd/` holds the working documents of each feature. Its own `go.mod` keeps it
out of the module that `go install` downloads.

## Development

```sh
gofmt -l .          # prints nothing when formatted
go vet ./...
go test ./...       # add -short to skip the test that runs the real engram
```

The engram integration test runs `engram export` against an empty store in a
temporary directory (`ENGRAM_DATA_DIR`). No test reads your memories, your
journal or your graph.

## License

MIT. Portions are derived from engram, see [LICENSE](LICENSE).
