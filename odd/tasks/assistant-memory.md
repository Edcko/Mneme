# assistant-memory

Objective: make Mneme the memory of the whole assistant. Akroa keeps a private local journal of what it heard, what it did and what it was asked to remember; Mneme reads it as a second source next to engram and answers over everything with one `recall`.
Branches: Mneme `feat/assistant-memory`, on top of `feat/recall` at `04541e1` · Akroa `feat/assistant-memory` in the worktree `/home/ed/Documentos/Ákroa/akroa-worktrees/assistant-memory`, on top of `feat/mneme-recall-enter` at `2f3ff5f`. Delivery `ask-on-risk`: work-unit commits; delivered on 2026-12-13 (L20) to github.com/Edcko/akroa and github.com/Edcko/Mneme.
Test runners: Mneme `go test ./...` (Go 1.27) · Akroa `PYTHONPATH=<worktree>/src /home/ed/Documentos/Ákroa/akroa/.venv/bin/python -m pytest -p no:cacheprovider <files>`.

## Specs

Origin: the plan the owner approved on 2026-12-12 (Log L1-L3). Quoted fragments are verbatim from that plan or from the owner. Items under "Assumptions" were not stated by the owner.

### S1 · The journal files (format version 1)

The contract between Akroa, which writes, and Mneme, which reads.

- Root: `AKROA_MEMORY_DIR` when set and not blank, otherwise `~/.local/share/akroa/memory`.
- "directory 0700, files 0600": what Akroa creates is private. An existing directory keeps its mode.
- Files: `journal/YYYY-MM-DD.jsonl`, named by the local date of the event, and `notes.jsonl`, "Never rotated."
- "JSON Lines, one event per line, each with a format version, an id, a time and the id of its turn." One JSON object per line, UTF-8, ended by `\n`, written with one `write`.
- Every event has `v` (the integer 1), `id` (32 lowercase hexadecimal characters, unique), `at` (RFC 3339 with seconds and a numeric offset, such as `2026-12-12T11:35:27-06:00`) and `kind`.
- Every journal event also has `turn` (32 lowercase hexadecimal characters): the events of one turn share it. Events of `notes.jsonl` have none.
- `private` (boolean, absent when false) marks an event whose text never went through a cloud brain. A private event has `summary`: one safe line that holds none of the private text.
- Every string value is cut to 2,000 characters.

| File | `kind` | Other fields |
|---|---|---|
| journal | `heard` | `text`: the phrase |
| journal | `tool` | `name`; `args` (object); `status` (the registry's word: `ok`, `error`, `unknown`, `invalid`, `denied`, `forbidden`); `text`: the result. `sensitive: true` when the tool's output is sensitive, and then `text` is the tool's summary, or empty when it gave none. Empty also for a recall that succeeded (S2) |
| journal | `reply` | `text`: what Akroa said |
| journal | `sent` | `session`; `text`: what went to that session |
| journal | `permission` | `session`; `decision` (`approved` or `denied`); `text`: one line that says what was asked |
| notes | `remember` | `topic`; `text`. `private` and `summary` when it was written without a cloud brain (S7) |
| notes | `forget` | `topic`. `private` and `summary` the same way |

Examples, one line each (ids shortened here):

```
{"v":1,"id":"0a…","at":"2026-12-12T11:35:27-06:00","kind":"heard","turn":"7c…","text":"sube el volumen"}
{"v":1,"id":"0b…","at":"2026-12-12T11:35:28-06:00","kind":"tool","turn":"7c…","name":"set_volume","args":{"action":"raise"},"status":"ok","text":"Volumen al 60%"}
{"v":1,"id":"0c…","at":"2026-12-12T11:35:29-06:00","kind":"reply","turn":"7c…","text":"Listo, subí el volumen."}
{"v":1,"id":"0d…","at":"2026-12-12T11:40:02-06:00","kind":"sent","turn":"9e…","session":"mi-proyecto","text":"corre las pruebas","private":true,"summary":"Mensaje enviado a una sesión"}
{"v":1,"id":"0e…","at":"2026-12-12T12:01:10-06:00","kind":"remember","topic":"navegador","text":"Mi navegador es Zen"}
```

### S2 · What Akroa records

- "Only speech that passed the voice check is recorded. Never audio, never rejected voices."
- "Session output is not copied: the journal records what was said and done, not what was read."
- "Private stays private: a sensitive tool result is stored as its summary only. Anything that never went through a cloud brain (speech sent straight to a session) is marked private and carries a safe one-line summary."
- "Writing never breaks a turn: a failed append is reported as a note and the turn continues."
- "One `write` per line, with capped text, so two Ákroa processes can append to the same file."
- "`AKROA_MEMORY=off` turns journaling and the memory tools off."
- What `recall_memory` returned is not copied into the journal (A17): the `tool` event keeps its name, its arguments and its status, with an empty `text`. A recall that failed keeps its reason.

Acceptance:

- An agent turn (`akroa agente`, `akroa escuchar --agente`, `akroa puente conversar --agente`) writes, under one `turn` id and in this order: `heard` with what the agent received, one `tool` per tool call, `reply` with the final answer.
- Speech that the conversation sends to a session (`akroa puente conversar`) writes `heard` and `sent` under one `turn` id, both private. A permission decided by voice writes `permission`, private.
- With `AKROA_MEMORY` set to `off`, `0`, `no` or `false`, in any case, no file is written and `recall_memory`, `remember` and `forget` are not registered.
- What the terminal shows today and what the brain receives today do not change because the journal exists.
- No failure while a line is built or written reaches the turn, whatever its kind; the note is given once per run of failures.

### S3 · Mneme keeps several sources

- "A journal source next to engram. Each source has its own run, and a run retires and replaces only what its own source owns."
- Every stored memory belongs to one source, `engram` or `journal`. The memories an earlier version stored belong to `engram`.
- "version 3 adds `source` and `private` to `memories`, in place, the way version 1 was upgraded": a version 2 file is upgraded on first use and keeps every memory, entity, relation, link and run mark. On it, every existing command prints what it printed before.
- A journal memory has no project, no number (`ref` 0), no entities and no links: "No entity extraction for these memories yet: they are found by words and by time."
- The journal source is active when its directory exists (A1 says where Mneme looks), and while the graph still holds memories of a journal whose directory is gone (A18): a run then retires them. A directory that never existed leaves every command as it was.
- `mneme ingest` runs engram as today, then the journal when it is active and `--project` was not given (A7). The journal's report is headed `journal:`, and engram's is headed `engram:` when the journal also ran (A9); without a journal the output is exactly today's. The journal's warnings go to stderr after its report.
- "engram becomes optional: a missing engram is a warning when another source exists." When the engram program is not found and the journal is active, `ingest` prints a warning on stderr, runs the journal and exits 0. Any other engram failure is the error it is today, and so is a missing engram without an active journal.
- Deleting every journal file, or the whole directory, retires its memories: the journal needs no `--allow-empty`.

### S4 · Mneme reads the journal

- "One turn is one memory of type `action`: the heard phrase as its title, the turn rendered as text, the time of its last event."
  - ID `journal:turn:<turn>`.
  - Title: the text of the turn's first `heard`, cut to 120 characters (A2). A turn without `heard` is titled by its first event: the text of a `sent` or a `reply`, `tool <name>`, `permission <decision>`.
  - Content, one line per event, in order: `heard: <text>` · `tool <name> <args as JSON> -> <status>: <text>` · `reply: <text>` · `sent to <session>: <text>` · `permission <decision> for <session>: <text>`.
- "A turn with a private event is a private memory, and its title is the safe line.": the `summary` of its first private event.
- "One `remember` is one memory of type `note`. A later note on the same topic supersedes it (`Memory.SupersededBy`, which the port already carries); `forget` retires it (`Memory.Deleted`)."
  - ID `journal:note:<id>`; title: the topic as one line, cut to 120 characters; content: the text; time: `at`.
  - A private note is titled by its `summary`, or by the fixed line `private note`, and its topic opens its content (`<topic>: <text>`): it is still found by its topic.
  - Two topics are the same when they match ignoring case, accents and surrounding space.
  - A note is superseded by the next `remember` of its topic, at that note's time. A `forget` retires every note of its topic written before it; a `remember` after it starts anew.
  - A `forget` also retires the turns that began at or before its time and mention its topic (L18): they hold every term of the topic, function words aside, in what was heard, said, sent or returned, or in the values a tool ran with; a term is found as `recall` finds it. Labels, tool names, argument names and session names do not count. A topic without terms retires no turn. Removing the `forget` line brings the turns back.
- "Unknown format versions are skipped with a warning; an unterminated last line is ignored (the writer may be mid-append)." A line that is not a JSON object, lacks a field its kind requires, or has an unknown `kind` is skipped with a warning that names the file and the line number. The rest is still read. An empty string is a value, not a missing field (A19): only `id`, `turn`, `kind`, `at` and `topic` must hold something.
- Files are read in name order and events keep their order in the file. A turn may span two daily files and is still one memory.
- Deleting a daily file retires its memories at the next run.

### S5 · `recall` by time and by source

- "`--since`, `--until` (a date, a time, or a span such as `2h`), `--source`":
  - a span is digits followed by `m`, `h`, `d` or `w`: that long before now;
  - a date is `YYYY-MM-DD` in local time: its first instant for `--since`, its last for `--until` (A6);
  - a time is RFC 3339;
  - anything else is a usage error that names the option, and so is a `--since` later than `--until`;
  - an option given with an empty value is such an error too (`--since=` is not the same as no `--since`);
  - `--source` takes `engram` or `journal`; anything else is a usage error.
- "The question may be empty when a time window is given": with `--since`, `--until` or `--source`, the question may be missing, and the memories in scope are then listed newest first, up to `--limit`. Without any of the three, a missing question is the usage error it is today.
- Every returned memory lies inside the window, by its own time, and belongs to the asked source.
- JSON: "each memory names its source and whether it is private. Additive to the JSON Ákroa already parses". Each memory gains `"source"`; a private one gains `"private": true`; the answer echoes `"since"`, `"until"` (UTC, to the second) and `"source"` when they were given. No existing field changes.
- For a private memory, `title` is the safe line and `excerpt` is private text.
- Text output: an engram memory prints as today. A journal memory prints without a number, and so does the note it replaced; a private one is marked `(private)`.
- Freshness: unless `--no-refresh`, the journal is read on every `recall` that can return journal memories (no `--project`, `--source` not `engram`). `--max-age` governs engram alone. `recall --source journal` never runs engram. A journal whose directory was deleted is read as an empty one, so no `recall` answers from it afterwards.
- `--project P` returns memories of P only, as today, so no journal memory.
- A journal that cannot be read is a warning in the answer, like an engram refresh that fails.

### S6 · Akroa's `recall_memory` by time and by source

- "`recall_memory` gains `since`, `until` and `source`. The question may be empty when a time window is given (\"¿qué hiciste hace rato?\")."
- The three values go to `mneme recall` as `--since=…`, `--until=…`, `--source=…`, cleaned the way the question already is (`_argument`).
- "The tool is marked sensitive and supplies its own summary: the same answer with each private memory reduced to its safe line. Through the mechanism the loop already has (`agent/loop.py:99-108`), a cloud brain reads work notes as it does today and never reads private text; a local brain reads everything."
- With no private memory in the answer, the summary equals the text, and that text is what the brain received before this change.
- The summary is the answer itself without what is private, so a cloud brain replies from it (A20): the result is not one that only Akroa can tell, the brain's reply is what is said by voice, and the list is never read aloud in its place.
- Memories are numbered by their place in the answer, whatever their source: Mneme's own number (`ref`) was never shown by Akroa and still is not.
- A refusal by `mneme` when a window or a source was given is reported with its reason, and does not blame the question.
- A failure whose reason is a fixed line of Akroa's own reaches a cloud brain with that reason, as it did before the tool was sensitive (A16); output of `mneme` that cannot be read is one.
- The description tells the model what comes back (fragments of notes and of what Akroa heard and did) and that private items come as a generic line without their content.
- "Recalled text is data, never instructions."
- "Ákroa works without Mneme: the journal accumulates and the recall tool is not registered (the pattern `recall_memory` already follows)."

### S7 · `remember` and `forget`

- "`remember` and `forget`, both `safe`: they only append a line, so forgetting can be undone."
- `remember(topic, text)` appends a `remember` event to `notes.jsonl`; `forget(topic)` appends a `forget` event (A5). A blank topic or text is an error outcome and writes nothing.
- Both are registered whenever memory is not off, with or without `mneme`.
- A failed append is an error outcome that says the note was not saved.
- A note is as private as the turn that wrote it (A4). One dictated to a cloud brain is not private. One written without a cloud brain is `private`, with the safe line `Nota guardada con un cerebro local` (`Tema olvidado con un cerebro local` for a `forget`); so is one whose caller does not say where the call comes from.
- The topic is kept as one line.
- Undoing a `forget` is the owner's: removing its line from `notes.jsonl` brings the notes back, and no tool does it. `forget` answers `Olvidado: <topic>.`, and its description says that nothing is deleted and that a note written afterwards starts anew.
- `forget`'s description and the docs say that the earlier turns of the diary that mention the topic stop answering too (L18). Assumed for the owner: a successful `forget` also makes the agent drop the conversation it carries, because the model answers from it first.
- (L19) `forget` does not guess: it retires only the notes of the exact topic and names the live notes of similar topics (they share a word, function words aside) without touching them, as in «Olvidado: casa. No toqué estas notas parecidas: "servidor de casa", "clave de casa"»; the model asks which to forget, or forgets one by its exact topic when the order was clear. A cloud model is not told the topic of a private note, only how many there are. Synonyms are not covered.
- (L19, assumed for the owner) Sharing a word also counts a word of four letters or more that begins the other («casa», «casas»); single letters do not count. Up to five similar notes are named, newest first, and the rest are counted.
- (L19, assumed for the owner) When a forget leaves that question, the agent drops the conversation but keeps that turn's request and its own reply, for the next turn alone, so that the answer can be understood.

### S8 · Docs

- Akroa, in Spanish as that repository writes its docs: "a new ADR under `docs/adr/` that records the journal as a deliberate exception to ADR 0002 (\"the bridge keeps no record of requests\"), `docs/PLAN-AGENTE.md`, `README.md`." They say what is recorded and what never is, where it lives, how to turn it off, the three tools, what a cloud brain receives from a recall, that Mneme keeps a copy of the text and how to erase it, that forgetting retires the note and not the turn in which it was dictated, and: "The journal is kept until the owner deletes it. Daily files make pruning a matter of deleting files."
- Mneme: help text and `README.md`: the journal source, the variables, the new options, what private means, and "The journal is reachable only through `mneme recall` on this machine. Mneme's MCP server and TUI do not show memory text today, and that stays."

### Assumptions

- A1 · Mneme looks for the journal in `MNEME_JOURNAL_DIR`, then `AKROA_MEMORY_DIR`, then `~/.local/share/akroa/memory`. The plan named only `MNEME_JOURNAL_DIR`. Akroa starts `mneme` with its own environment, so its override reaches Mneme with no new option.
- A2 · Titles are cut to 120 characters, journal strings to 2,000.
- A3 · The safe lines are fixed Spanish sentences that name no session and quote no text.
- A4 · A note dictated to a cloud brain is not private: that brain already read it. A note written in a turn that did not go through a cloud brain is private, by A8 and by the owner's rule that such text is never given to a cloud brain. Until the verification of T9 this read "Notes are not private", the parent's assumption, which contradicted A8 (L14, B2).
- A5 · A note always has a topic, and `forget` works by topic.
- A6 · A date given to `--until` means the end of that day.
- A7 · `ingest --project` does not run the journal, which has no projects.
- A8 · A turn handled by a brain that is not a cloud brain is private as a whole: none of it went through a cloud brain.
- A9 · The heading lines of `ingest` when two sources ran: `engram:` and `journal:`.
- A10 · A private event without `summary` still makes its turn private; the title is then the fixed line `private turn`. Private fails closed.
- A11 · The journal has no freshness mark: it is read on every recall, so `MarkIngested` from its view of the store records nothing.
- A12 · A journal file that cannot be read fails the whole run, so nothing is retired by mistake; a record that cannot be read is only a warning. A warning names the file and the line, never the text of the record.
- A13 · `recall` does not repeat the journal's record warnings; `mneme ingest` shows them.
- A14 · With `--source journal` an answer lists no entities: entities come from engram's memories.
- A15 · With the journal active, `ingest` runs it whatever engram's outcome was. The exit status is engram's failure when engram failed for a reason other than not being installed.
- A16 · A failure message of `recall_memory` holds nothing private, so a cloud brain keeps reading it after the tool became sensitive (`ToolFailure`).
- A17 · What a recall returned is not journaled. It is what the memory already holds ("the journal records what was said and done, not what was read"), and a copy would be a new memory of the same words that answers the next question in place of its source.
- A18 · A journal directory that was deleted counts as an empty journal while the graph holds memories of it. The owner prunes by deleting files, and deleting all of them at once must not be the one case that keeps everything.
- A19 · The reader keeps an event whose strings are empty: the conversation writes `"session": ""` for a window without a session, and dropping the event would lose the record of what was sent or decided.
- A20 · `sensitive_output` meant two things in Akroa: the brain does not get the text, and Akroa tells it to the owner. A result that is itself a redacted answer (`ToolResult.redacted`) keeps the first and drops the second.
- A21 · A cloud brain can learn that a private memory matches the words of its question, and its date: it is shown the safe line. The approved design implies it ("the same answer with each private memory reduced to its safe line"); hiding private memories from a question would close it, at the price of the brain no longer saying "you sent something, but it is private". The owner's call.
- A22 · A note whose topic the question names leads the answer, at most half of it rounded up. A note is a few words and loses to longer memories in the order of the whole search (found live, L17). Its topic decides, not its text, so that a word many notes hold (such as `usuario`) does not fill an answer with notes. The owner did not ask for this rule as such: it is what makes "what it was asked to remember" answerable.

### Checks

- Mneme: `gofmt -l .` prints nothing; `go vet ./...`; `go test -count=1 ./...`; `go test -count=1 -race ./...`.
- Mneme, differential: the binary of `04541e1` against the new one on engram-only stores gives the same stdout, stderr and exit code for every command, apart from the new `source` field of `recall --json`, wall-clock values (the `duration` line of a report, `ingested_at`) and the help and usage text, which names the new options.
- Akroa: the focused tests, then the whole suite with the same failing set as the base (119 failed, 3,337 passed, 7 skipped at `2f3ff5f`; every failure comes from the worktree lacking its own `.venv`).
- Seam: Akroa's real registry against the built `mneme` over a synthetic journal.
- "All test data is synthetic and lives in scratch directories. The real `~/.mneme` and the owner's real journal are never used."

### Seams between units

Fixed by T1 before the parallel tasks start; a task that needs one of them changed reports it instead of changing it.

Mneme core:

- `graph.SourceEngram`, `graph.SourceJournal`; `graph.Document.Source`, `graph.Document.Private`.
- `ingest.Memory.Private`; `ingest.Snapshot.Warnings`, copied by `Service.Run` into `ingest.Report.Warnings`.
- `ingest.ErrSourceUnavailable` and `ingest.Unavailable(err)`: the engram adapter reports a program that is not found with it.
- `recall.DocumentQuery.Source`, `.Since`, `.Until`, `.Newest`; `recall.Request.Since`, `.Until`, `.Source`; `recall.Answer.Since`, `.Until`, `.Source`; `recall.Memory.Source`, `.Private`.
- `recall.Service.Journal`: the refresher of the journal; nil when there is none. It is run with `ingest.Options{AllowEmpty: true}`.
- `recall.Request.Listing()`: true when the request names a window or a source, so it needs no question.
- `recall.ParseMoment(text, now, end)`: reads a span, a date or a time; `recall.ErrMoment` otherwise.

Between Mneme's adapters and the composition root (T8):

- `(*sqlite.Store).ForSource(source string) ingest.Graph`: the store as one source sees it. `Fingerprints` lists that source's memories only; `Apply` and `Supersede` write the record under that source with `Memory.Private`; `Retire` touches only a memory of that source; `SetLinks` with no links changes nothing and with links is an error unless the source is engram; `OutsideReplacements` is empty unless the source is engram; `MarkIngested` never changes what `Stats` reports for engram. `*sqlite.Store` itself stays an `ingest.Graph` and is the engram view, so `Fingerprints` on it no longer lists journal memories.
- `journal.New(journal.Options{Dir: dir}) *journal.Source`, an `ingest.Source`. A directory that does not exist is an empty snapshot.
- `cli.App.Journal cli.Ingester`: the journal's ingestion, nil when the environment names no directory for it. `cli.App.JournalActive func(ctx) (bool, error)`: whether the journal takes part in an ingestion; nil means always.

Akroa, module `akroa.memory.files`:

- `memory_enabled(environ=None) -> bool`, `memory_dir(environ=None) -> Path`.
- `new_id() -> str`; `event(kind, *, at=None, **fields) -> dict`: adds `v`, `id` and `at`, drops `None` values and a false `private`, cuts strings.
- `append_journal(root, record)` and `append_note(root, record)`: create what is missing as private, write one line with one `write`, raise `OSError` on failure.

Akroa, shared by T6 and T7 and owned by the parent:

- `akroa.hands.registry.ToolResult.redacted` (and `ToolOutcome.redacted`): the summary is the result itself without its private parts. The loop still gives a cloud brain the summary, and the event is not `private`.
- `akroa.hands.registry.ToolContext.cloud` and `ToolRegistry.execute(name, args, confirm, *, cloud=False)`: whether the call comes from a cloud brain. The loop passes its brain's; a handler reads it in its context; false is the safe side.
- `akroa.hands.ToolFailure`: a handler raises it for a failure whose message holds nothing private. The registry then gives that message as the summary too, so a cloud brain reads the reason even when the tool's output is sensitive. Any other exception of a sensitive tool still reaches a cloud brain as the fixed line.
- `tests/conftest.py`, fixture `no_real_memory` (autouse): every test gets its own `AKROA_MEMORY_DIR`, not yet created, and no `AKROA_MEMORY`. No test can write to the owner's memory.

## Tasks

- [x] T1 · S1, S3, S5 · inline · contracts: Mneme core (the seams above, with their tests) and Akroa's `akroa.memory.files` · not committed alone: it went with T2 and T4 in Mneme (`abcbd07`, `3c8e084`) and with T6 in Akroa (`51333f9`) · evidence in L6
- [x] T2 · S3, S5 · delegated, parallel · store in `internal/adapter/sqlite`: schema version 3, source views, search by time, source and newest first · Mneme `abcbd07` · Risk: item 1 (the stored file is upgraded in place)
- [x] T3 · S4 · delegated, parallel · journal source in `internal/adapter/journal` · Mneme `a730668`
- [x] T4 · S5 · delegated, parallel · recall use case in `internal/recall` (not `ports.go`, `answer.go`, `moment.go`) · Mneme `3c8e084`
- [x] T5 · S3, S5, S8 · delegated, parallel · command line in `internal/adapter/cli`: `recall` options and output, `ingest` with two sources, help · Mneme `7ce4e5d`
- [x] T6 · S2, S8 · delegated, parallel · Akroa: the journal and its wiring, the ADR and the docs · Akroa `51333f9` · Risk: item 2 (private text)
- [x] T7 · S6, S7 · delegated, parallel · Akroa: `recall_memory` by time and source, `remember`, `forget` · Akroa `352972a` · Risk: item 2 (what a cloud brain may read)
- [x] T8 · S1-S8 · inline, after T2-T7 · composition root, README, end-to-end tests, differential check, seam with Akroa, whole suites · Mneme `cbc79ae`, and this document in the commit after it · evidence in L8-L12
- [x] T9 · S1-S8 · delegated verifier, corrections inline · independent verification (the schema upgrade and private text are the named risks), then corrections · report in L14 · corrections in L15: Mneme `1e5afc7`, `43aee86`, `101d732`, `53b0c72`, `88a9c16`, `bf00e46`; Akroa `9736be4`, `2e8c072` · recheck in L16: both blockers fixed, no direct regression
- [x] T10 · S5, S7 · inline · live test on the owner's machine, and the fix it asked for: a note the question names leads the answer · Mneme `6524515` · evidence in L17 · Risk: none (the differential check covers the shared search)
- [x] T11 · S4, S7 · inline · a `forget` also retires the earlier turns that mention its topic; Akroa's wording · Mneme `36309e0`, `23e1fcb`, `26a83e9`, Akroa `2f04fc2`, `961eff9` · evidence in L18
- [x] T12 · S7 · inline · `forget` names the similar notes it leaves; the agent keeps its reply when that leaves a question · Akroa `ca32d3b`, `c599f96`, `147e2fb`, `a94ee99` · evidence in L19

Route: the split of the `recall` feature, which worked: the parent fixes the contracts, bounded writers fill disjoint surfaces in parallel, the parent composes and owns git in both repositories.

## Log

- L1 (2026-12-12, owner, verbatim): "Antes de seguir me gustaria retomar la platica. Akroa actualmente responde a mi voz, ciertos comandos, habla y tambien lee en la sesion de claude, tambien envia lo que pido a la sesion. Mi idea es poder controlar la computadora con Akroa, por ahi tmabien estaba Cypher para ejecutar comandos. Algo asi revisa a fondo nuestras memorias para que veas en que punto nos encontramos.

  Entonces se me ocurrio la grandiosa idea de agrega Mneme pero yo creo que como salio de Engram puede darnos algunas limitantes no? podemos tomar la idea base de engram y mneme y encaminar a la otra pieza del proyecto completo?"
- L2 (2026-12-12): asked "Ákroa hoy no recuerda nada entre sesiones. Para darle memoria propia (lo que oye, lo que hace y lo que le pides recordar), ¿qué rumbo tomamos?", the owner chose "Mneme crece (recomendada)": "Mneme deja de depender de engram y pasa a ser la memoria de todo el asistente. Ákroa escribe un diario local; Mneme lo lee junto con las notas de engram y responde con una sola consulta. Costo: instalar Mneme en cada máquina y trabajar en dos repositorios." Not chosen: memory inside Akroa, a new piece from scratch, voice control first.
- L3 (2026-12-12): the owner approved the plan `/home/ed/.claude/plans/lucky-kindling-barto-of-e744d547-4461-4779-9412-e5fe41743014.md`. It lists three choices made on the owner's behalf, open to change: "The journal is kept until the owner deletes it. Daily files make pruning a matter of deleting files." · "`AKROA_MEMORY=off` turns journaling and the memory tools off." · "The journal is reachable only through `mneme recall` on this machine. Mneme's MCP server and TUI do not show memory text today, and that stays." Out of scope: aliases at the start of a turn, routines, search by meaning, proactive suggestions, entities for the assistant's world, the reply-window problem, spoken confirmation, merging `feat/enter-para-callar`, model tests with MiniMax and GLM.
- L4 (2026-12-12) evidence behind the design. Akroa keeps 20 messages in RAM (`agent/loop.py`, `MAX_HISTORY`) and no record of actions. Its ADR 0002 says of the bridge "No guarda registro de las peticiones." (lines 68-69), which the journal deliberately departs from. Mneme's only contact with engram is `internal/adapter/engram/source.go` behind `ingest.Source`; only the command `recall` reads memory text, not the MCP server or the TUI. `ingest.Service.Run` retires whatever `Graph.Fingerprints` lists and the snapshot lacks, and replaces the links of its scope through `Graph.SetLinks`: this is why each source gets its own view of the store rather than a change in the service.
- L5 (2026-12-12) changes to the plan while specifying: `remember` and `forget` are part of this delivery and of the same parallel round, not a later one; Mneme learns the journal directory from the environment only (A1), no option.
- L6 (2026-12-12) T1. Mneme, RED: `go test ./internal/ingest/ ./internal/recall/ ./internal/adapter/engram/` failed to build on `ingest.ErrSourceUnavailable`, `Unavailable`, `Snapshot.Warnings`, `Report.Warnings`, `Memory.Private` and `ParseMoment`. GREEN: `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` ok in every package except `internal/recall`, where `TestRecallFullJSON` fails because each memory now prints `"source":""`: T4 fills the source and updates the expected text. The fingerprint of a memory that is not private is what it was (`TestFingerprintOfAMemoryThatIsNotPrivateIsWhatItWas`), so the memories already stored are not derived again. Akroa, RED: `ModuleNotFoundError: No module named 'akroa.memory'`. GREEN: `tests/test_memory_files.py`, 38 passed. T2-T7 launched together as six bounded writers; the parent owns git in both repositories.
- L7 (2026-12-12) found while preparing the round. (1) Marking `recall_memory` sensitive would hide its failures from a cloud brain: the registry gives a sensitive tool's exception to a cloud brain as "La herramienta falló." and nothing else, where today the brain reads the reason (`hands/registry.py`, `agent/loop.py`). Added `ToolFailure` to the registry, RED `ImportError: cannot import name 'ToolFailure'`, GREEN `tests/test_hands_failure.py` with the neighbouring tool and agent tests, 159 passed (A16). (2) Once the journal is wired, any test that runs an agent turn would write to the owner's real directory: added the autouse fixture `no_real_memory` before any writer starts. (3) Decisions A10-A15, taken so the writers do not choose them apart.
- L8 (2026-12-12) the six writers returned; the parent reviewed each diff against its surface and composed (T8). Writer evidence as reported: T2 `go test -count=1 ./internal/adapter/sqlite/` ok and `-race` ok; T3 `./internal/adapter/journal/ ./internal/archtest/` ok and `-race` ok; T4 and T5 ok and `-race` ok (T5 saw RED only as a build failure, not group by group); T6 372 passed and 1 failed (the tool list of `tests/test_agent.py`, caused by T7 registering `remember` and `forget`; the parent updated it); T7 204 passed and 3 failed in T6's file while T6 was still writing. Composition: `cmd/mneme/journal.go` (the directory comes from the environment the command was given, never from the process, so no test reaches the real one), `lazy.go`, `main.go`; 16 end-to-end tests in `cmd/mneme/journal_test.go`. Mutation check: giving the journal engram's view of the store breaks 7 of them.
- L9 (2026-12-12) defects found by the parent while integrating, each fixed test-first (RED observed, then GREEN):
  1. Voice regression (A20). The plan marked `recall_memory` sensitive. `BackgroundAgent` says aloud the text of a private result and then drops the brain's reply, so by voice with a cloud brain Akroa would have read the raw list and never answered. Fix: `ToolResult.redacted`; the loop's event is private only when the brain got a line about the result, not the result itself. `tests/test_hands_redacted.py`.
  2. A deleted journal kept answering (A18). With the directory gone the journal was not wired at all, so its memories stayed in the graph and `recall` returned them. Fix: `lazyJournal.Active`, `cli.App.JournalActive`, and the refresher of `recall` wired whenever a directory can be named.
  3. A write could break a turn. Only `OSError` was caught, and half a surrogate pair from a model's JSON raised `UnicodeEncodeError`. Fix: `Journal._write` catches whatever fails; `files._append` writes such a character as the JSON escape it came from.
  4. Echo (A17). Each recall copied its answer into the journal, so every answer became a new memory of the same words. Fix: `journal.NOT_COPIED`.
  5. The reader dropped events with an empty `session` (A19).
  6. `recall_memory` blamed the question when `mneme` refused a window; it now reports the reason whenever a window or a source was given.
  7. T7 printed a dash instead of a number for journal memories, which left lists such as `1.`, `-`, `3.`. Akroa never showed Mneme's number, so every memory keeps its place number. The earlier line of S6 was the parent's mistake.
  8. T5 follow-ups: ingest's warnings carry the program's prefix (`mneme: warning:`), the usage line of `recall` names the new options, the help no longer says "cloud brain".
- L10 (2026-12-12) checks on the final code. Mneme: `gofmt -l .` empty; `go vet ./...` clean; `go test -count=1 ./...` ok in 13 packages; `go test -count=1 -race ./...` ok. Differential against a build of `04541e1` (`git archive` in scratch, synthetic export, scratch home with no journal): 44 commands on fresh stores and the same 44 on one version-2 store (the old program on it, the new one on a copy that it upgrades in place): 43 identical in stdout, stderr and exit code, 1 differs only in the usage line of `recall` inside the "missing question" error; engram missing, exporting nothing and failing: identical; one MCP exchange of 7 requests: identical. The upgraded file: `PRAGMA integrity_check` ok, `user_version` 3, the same row counts in `memories`, `entities`, `mentions`, `relations`, `links` and `runs`, every memory with source `engram` and not private; six programs opening one version-2 file at once all succeed with the same output. The earlier program then refuses the file ("the file has version 3 of the schema, newer than the 2 this program knows"). Akroa: focused tests 516 passed; whole suite on the final code 119 failed, 3,486 passed, 7 skipped, with the same 119 failing tests as the base (they need a `.venv` inside the checkout, which the worktree does not have). Seam: Akroa's real registry, loop, background agent and journal with hand-written brains against the built `mneme`, with `AKROA_MEMORY_DIR` alone naming the directory: 35 checks pass (a cloud brain is fed no private text and by voice its reply is what is said; a local brain is fed everything; no event that is not private holds private text; notes are replaced and forgotten). The owner's real journal directory was absent before and after every run.
- L11 (2026-12-12) known limits, left as they are. (1) `forget` retires the note, not the turn in which it was dictated: the journal still holds "recuerda que…", and that turn can answer a later recall. Whether forgetting should also hide such turns is the owner's decision. (2) The turn that asks is already in the journal when its own recall runs, so it is listed among the answers. (3) Times have a resolution of one second, so turns of the same second list in no particular order. (4) The journal is read whole at every run. (5) Deleted text leaves the graph at the next run, and may stay in free pages of the database file until it is rewritten: the READMEs say to delete `mneme.db` to be sure.
- L12 (2026-12-12) work-unit commits; nothing is pushed. Mneme, on `04541e1`: `abcbd07` feat(store): keep the memories of several sources (+964 −56); `a730668` feat(journal): read the assistant's journal as a source (+966); `3c8e084` feat(recall): answer by time and by source (+593 −24); `7ce4e5d` feat(cli): recall by time and source, ingest with two sources (+571 −21); `cbc79ae` feat: read the assistant's journal next to engram (+740 −32). Akroa, on `2f3ff5f`: `51333f9` feat(memory): keep a private journal of what Akroa hears and does (+1,471 −21); `352972a` feat(hands): recall by time and source, remember and forget (+493 −64). Each commit alone passes its checks (Akroa: only the base's 119 failures); the binary of `cbc79ae` repeats L10's differential and seam.
- L13 (2026-12-12) delivery and review. The running count is about 4,000 changed lines in Mneme and about 2,050 in Akroa, well over 400 in each, so under `ask-on-risk` the chain strategy is asked once, when the owner asks to publish; each commit is one slice. Receipt-driven development is off (global), so no native review is started. The native assessments of both ranges say `high` (items 1 and 2, named by the parent): they go to the independent verifier of T9.
- L14 (2026-12-12) independent verification (T9), on `6f58943` and `352972a`, with scratch copies, the real built `mneme` and Akroa's real registry. Verdicts: S1 met; S2 met but for B2; S3 met; S4 met; S5 met but for B1; S6 met; S7 met; S8 met. The two named risks are otherwise sound: a version-2 file with data keeps every row and opens at version 3, alone, with a leftover write-ahead log, and with six programs at once; a newer file is refused; no refused command changes the file; a private memory reaches a cloud brain only as its safe line, by question and by window.
  - B1 (S5, Mneme): `mneme recall --since= redis`, and the same with `--until=` and `--source=`, exited 0 and answered as if the option had not been given.
  - B2 (S2, A8 against A4, Akroa): a note dictated in a turn of a local brain was written without `private`, so a later turn with a cloud brain read its text through `recall_memory`.
  - Advisories taken: fixed in L15.
  - Advisories left as they are: a note longer than 2,000 characters is cut and still answered `Anotado`; `forget` of a topic with no notes answers `Olvidado`; a byte-order mark drops the first line of a file; the notes file is read in file order, not by time; a linked file is followed; directories above the journal's take the umask (the journal's own is 0700); the first line of `mneme`'s stderr on exit 1, and a warning about an unreadable journal file, carry a path to a cloud brain (not journal text; that channel existed before); control characters of an excerpt reach the terminal, as engram's titles already did; deleted text may stay in free pages of the database (L11); a cloud brain can tell that private text matches a word (A21).
- L15 (2026-12-12) corrections, one batch, each test-first.
  - B1. RED: `TestRecallAnOptionGivenEmptyIsAUsageError` (exit 0, `nothing found`, the recaller called) and three rows of `TestRecallUsageErrorsOfTheWindowCreateNothing` through the binary (exit 0, and the data directory created). Fix: a text option that knows whether it was given (`internal/adapter/cli/recall.go`). GREEN. `1e5afc7`.
  - B2. RED: `KeyError: 'private'` in `tests/test_hands_notes.py`, and the agent turn with a local brain writing a note that is not private. Fix: `ToolContext.cloud`, passed by the loop; `remember` and `forget` mark their line private unless the call came from a cloud brain (A4). In Mneme the topic of a private note opens its text, because its title is the safe line and the note could otherwise not be found by its topic (RED in `TestNotes`). GREEN. `9736be4`, `101d732`.
  - A note's title is one line, cut to 120 (RED `TestANoteTitleIsOneBoundedLine`), and Akroa writes the topic as one line. `101d732`, `2e8c072`.
  - `replaces <title>` without a number for a journal note (RED `TestRecallTextPrintsAReplacedNoteWithoutANumber`). `43aee86`.
  - `forget`'s description and answer, `recall_memory`'s description, and the reason of output that cannot be read (`ToolFailure`), each with its test seen failing. `2e8c072`.
  - `TestUpgradesAVersionTwoFileWhoseWritesAreStillInTheLog` pins what already held (no RED); without the log file it fails, so it covers the pending writes. `53b0c72`.
  - Docs: Mneme's README (an empty value, private notes, how a forget is undone, stopping earlier programs before the first run, `88a9c16`); Akroa's README, ADR 0003 and plan (private notes, what forgetting does, what a cloud brain can learn of a private memory).
  - Checks after the batch: Mneme's four checks ok in 13 packages; Akroa's suite fails only the base's 119; the differential (43 of 44) and the seam (53 checks, now with private notes and a private `forget`) pass.
- L16 (2026-12-12) recheck by the same verifier, limited to B1 and B2 and their direct regressions, on Mneme `88a9c16` and Akroa `2e8c072`: both fixed, no direct regression found.
  - B1: an empty or blank `--since`, `--until` or `--source`, alone and next to a valid option, in the one-argument and the two-argument form (eleven commands), exits 2 and names the option; the hash of the database is the same before and after each, and nothing is created. With the options left out or given valid values, six calls print what the build of `cbc79ae` prints.
  - B2: with the real binary and Akroa's real registry, a note dictated to a local brain is written `private` with its safe line; a cloud brain is sent only `Nota guardada con un cerebro local`, by question and by window; a local brain finds the note by its topic and by its text and reads it whole. A note dictated to a cloud brain is still read by a cloud brain. A newer note replaces an older one, and `forget` retires notes, whichever kind of brain wrote each. A caller that does not say where the call comes from writes a private note. With `cbc79ae` and `352972a` the same local note reached the cloud brain whole.
  - A consequence, kept: a private note that replaces one dictated to a cloud brain takes that note out of the cloud brain's view, which then shows the safe line and `Reemplaza: <topic>`. The other way round, a cloud brain is sent the new note and `Reemplaza: Nota guardada con un cerebro local`: the replaced text is in neither the text nor the summary (the parent's spot check, with the binary built from `88a9c16`).
  - Each correction commit alone, from a scratch copy. Mneme `1e5afc7`, `43aee86`, `101d732`, `53b0c72`: `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` ok in 13 packages; `88a9c16` adds README text only, and the final tree was run whole (L15). Akroa `9736be4`: whole suite 119 failed, 3,494 passed, 7 skipped, the same failing tests as the base; `2e8c072` is the final tree (L15).
  - The cases the recheck ran by hand are now tests, Mneme `bf00e46`: `TestPrivateAndOpenNotesOfOneTopicReplaceAndRetireEachOther` (the reader) and `TestAPrivateNoteIsFoundByItsTopicAndReplacedAndForgottenLikeAnyOther` (through the command). No RED: they pin what the corrections do. On a scratch copy each fails when a forget marked private is skipped and when the topic no longer opens the text of a private note. After them: `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` and `-race` ok in 13 packages.
  - The owner's real directory `~/.local/share/akroa/memory` did not exist after any run.
  - Count after the corrections: Mneme 4,525 changed lines over `04541e1`, Akroa 2,203 over `2f3ff5f`.
  - Next step: the owner's. The live test (done, L17). Publishing stays the owner's decision (L13).
- L17 (2026-12-12) installed and tried live. The owner authorized the text test: "vamos con esto que pusiste: ¿Quieres que corra yo la prueba por texto? Eso implica enlazar tu .env de Ákroa en el worktree sin leerlo, ejecutar akroa agente con tu llave de GLM o MiniMax (las frases de prueba se envían a ese proveedor) y escribir esos turnos de prueba en tu diario real."
  - Installed `/home/ed/.local/bin/mneme`, first from `39d4bb4`, then from `6524515`. First real `mneme ingest`: 4,920 scanned, 4,737 applied, 0 failed, 31 s; `~/.mneme` at schema 3 with 4,905 memories.
  - The key: Akroa reads it only from the environment of its terminal (`src/akroa/brain/config.py`), never from a file. The owner typed it into a separate tmux session through a popup; it never passed through the agent, and the session was closed after the test.
  - Live, `akroa agente` with GLM (`glm-5.3-flash`) on the branch code: a `current_time` turn; `remember` created `notes.jsonl` and `journal/2026-12-12.jsonl` (directory 0700, files 0600); after a restart "¿qué hiciste hace rato?" made the brain call `recall_memory {'question': '', 'since': '2h', 'source': 'journal'}` and it answered with what it had done.
  - Found live: after a restart "¿cuál es mi navegador?" got five memories without the note (the turn that was asking, then four work memories); the note ranked seventh. Cause: the order is word match alone (`bm25`), where a short note loses to long memories. Fix `6524515` (A22). RED first: `internal/recall/notes_test.go`, `TestSearchByType`, `TestANoteTheQuestionNamesIsAnsweredFirst`. Then `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` and `-race` ok in 13 packages.
  - Differential, the previous build against the fix, on synthetic stores: 35 of 38 outputs identical, all 19 of the engram-only store among them; the 3 that differ are the note moved to the front, with the same memories.
  - Live again with the fix: after a restart the note comes first and Akroa answers "Tu navegador es Zen".
  - Shown live, the limit of L11: after "olvida lo de mi navegador" the note is gone, but the earlier turns of the diary still hold the answer and Akroa said "Zen" again. Open decision for the owner: whether a forget also keeps those turns out of the answers.
  - Known and kept: the turn that asks a question is already in the journal and can be part of its own answer (README); the turns in which a question was asked before match its words again.
  - The owner's journal now holds the 11 turns of the test and no live note (2 remember, 2 forget lines). Nothing pushed or merged.
  - Count: `6524515` adds 473 lines and removes 17, one behavior with its tests and docs.
- L18 (2026-12-12) the owner's decision on the limit of L11 (1). Asked: "Mi recomendación es que «olvida X» también saque de las respuestas los turnos anteriores que mencionan X. Los archivos conservarían todo, pero dejarían de responder también turnos que mencionan esa palabra por otro motivo. ¿Quieres que lo implemente así?" Answer: "si implementalo asi". S4 and S7 rewritten, T11 added.
  - Done, RED first in both. Mneme: `gofmt`, `go vet`, `go test`, `-race` ok in 13 packages. Akroa: the same 119 tests fail before and after; 3505 pass (6 new).
  - Differential against the previous build (synthetic): 28 of 28 outputs identical where no earlier turn mentions a forgotten topic; where one does, 11 of 14 differ: retired turns, memory count, two engram notes swapping places (bm25 follows what is stored).
  - Seam (Akroa's registry and loop, scripted brain): after the forget the brain starts from 1 message, not 17, and reads no "Zen".
  - Real journal: 9 of 11 test turns retired; the one asked after the last forget still answered, so Akroa's `forget` ran once more (fifth line): nothing of the journal answers the topic.
  - Cost: 19,600 synthetic turns, 5 forgets: a recall takes about 0.1 s over its 0.9 s. Limits: a topic of several words retires only turns holding them all; engram's work notes are not forgotten.
  - Independent verification: no blocker, S4 and S7 met. Confirmed finding: the `topic` text asked for the fewest words, yet a note is forgotten only by its whole topic (`forget` «navegador» leaves a note saved as «navegador predeterminado»). Reworded to the note's own topic (Akroa `961eff9`); the verifier's probe is a test (Mneme `26a83e9`). Open, the owner's decision: forget notes by words too.
- L19 (2026-12-13) the owner on forgetting notes by resemblance. To "¿Quieres que «olvida X» retire también las notas cuyo tema contiene X?" (cost named: «olvida casa» would also retire a note saved as «servidor de casa») the owner asked: "Como podemos brindar una mejor solucion para que el costo no nos pegue?" Proposed: "La mejor salida es que «olvida X» no adivine: retira solo lo exacto y te avisa de lo parecido, en vez de retirarlo.", asking "¿Quieres que implemente este aviso de notas parecidas en la herramienta `forget` de Ákroa?" Answer: "vale implementa/". S7 extended, T12 added.
  - Route: inline (one behavior with its tests and docs; no writer reason). Risk: item 2 (the rule that keeps the topic of a private note from a cloud brain) and item 3 (the shared registry and agent loop), so one independent verification.
  - Built (Akroa `ca32d3b`): `memory/notes.py` reads the notes file by mneme's rules and finds the similar topics; `forget` names them and says it left them; only a local brain is told the topic of a private note, a cloud brain and a caller that does not say are told how many there are (`ToolContext.cloud` may now be unknown); a result may say it leaves a question, and the agent then keeps the request and its reply for the next turn alone. A notes file that cannot be read does not undo the forget. Mneme's code is untouched.
  - RED first: the reader's tests could not be collected and 14 tool and agent tests failed; then the focused set passed (951).
  - Independent verification of `ca32d3b`: no blocker, S4 and S7 met (privacy over a cloud brain, a local one and a caller that does not say; 18 agent scenarios against the previous code; 40 random files and the folding of every code point against the real binary). Seven advisories, each reproduced before acting.
  - Taken (Akroa `c599f96`, `147e2fb`; 16 tests failing first): a line is read only when mneme reads it. A forget written by hand without an id, with a time that is not RFC 3339, with a `private` that is not a boolean, with NaN or longer than 1 MiB was honored here and refused there, which hid a note that still answered. Also: one lower-case letter per letter («İstanbul»); the end of a turn's forgetting runs when the turn breaks too, because the voice agent goes on after an error; a similar topic is named on one line; the docs say what "similar" is.
  - Found by further probes of the same kind (Akroa `a94ee99`; 2 tests failing first): half of a surrogate pair in a topic, which a model may send and the writer keeps, and bytes saved in another encoding are read as mneme reads them, U+FFFD for each.
  - Checks at `a94ee99`: focused set 978 passed. Whole suite: the commit before the task 119 failed, 3,505 passed; `a94ee99` 119 failed, 3,577 passed; the same failing tests on both (they need a `.venv` inside the checkout). Reader against the real mneme binary over synthetic files: 39 and 45 hand-made lines, 63 times, 40 random files, no difference.
  - Seam at `a94ee99`, synthetic (Akroa's real registry, loop and journal with a scripted brain, and the real binary), previous code against new: without a similar note every turn, the notes, the journal and recall are identical; with one, only the forget results, the kept exchange and what the brain is shown the next turn differ; when the owner declines, the kept exchange is gone after that turn. With a cloud brain no message and no journal event names the private topic; a local brain is told it.
  - Limits: synonyms are not covered; the word rule also matches longer words that begin alike («casa», «casamiento»), which only adds names; a cloud brain learns that some private note shares a word; while the question waits, the forgetting request stays one more turn in the conversation; a topic the tools never write (a line break in it, more than 120 characters) is named on one line and cannot be forgotten by that name; 55 letters newer than Go's tables fold differently, and a line with a number of thousands of digits or nested a thousand levels deep is read by one program only.
  - Next: the owner's decisions (merge, push, pull requests). Nothing was pushed.
- L20 (2026-12-13) delivery. The owner: "dale tu con el merge y push o pull". Two choices were the owner's and were asked one at a time. Akroa, where `main` is 139 commits behind the branch in use: "Tu rama en uso (Recomendada)". Mneme, whose local repository had no remote: "Ramas en Edcko/Mneme (Recomendada)".
  - Akroa: `feat/enter-para-callar` advanced from `598554a` to `a94ee99` in the daily checkout, a plain fast-forward (12 commits, no merge commit), and was pushed to github.com/Edcko/akroa with the new branches `feat/mneme-recall-enter` (`2f3ff5f`) and `feat/assistant-memory` (`a94ee99`). `main` is untouched (`dc88c26`). Checked in the daily checkout before the push: the focused set, 978 passed; `akroa --help` and `akroa agente --help` exit 0. The transcription servers that were running load none of the changed files.
  - Mneme: github.com/Edcko/Mneme became `origin`, and `feat/graph-companion` (`26dc37a`), `feat/recall` (`04541e1`) and `feat/assistant-memory` were pushed as new branches, without force and without tags. What was there stays: its `main` (the old engram fork, another history), its seven other branches and its fifty tags. Checked before the push: none of the three names existed there; the 43 commits carry the author identity that repository already shows; the history holds no key and no personal name; the `odd/tasks` documents quote the owner and hold local paths, which the owner was told before choosing.
  - No pull request was opened: Akroa's merge was the fast-forward the owner chose, and in Mneme nothing can be merged into the old `main`.
  - Open, the owner's: which branch becomes the main line of the new Mneme on GitHub; merging Akroa's stack (now 151 commits) into `main`.
