# graph-companion

Objective: build Mneme as a standalone Go binary that turns engram memories into a temporal knowledge graph and serves it to agents through a CLI, an MCP server and a TUI. It never writes to engram's store.
Branch: `feat/graph-companion` · Delivery strategy: `ask-on-risk` (forecast about 4,000 authored lines, above the 400-line budget; it applies only when the user asks to publish).
Test runner: `go test ./...` (Go 1.27, module `github.com/Edcko/Mneme`). Reference code to port from: the fork `Edcko/Mneme` at commit `97a6508`.

## Specs

Origin: the architecture proposal the user approved on 2026-12-12 (Log L3, L4). Quoted fragments are verbatim from that proposal. Items under "Assumptions" were not stated by the user.

- S1. Product boundary. "Un binario Go independiente que convierte las memorias de engram en un grafo temporal y lo sirve a los agentes. Nunca escribe en la base de engram."
  - Acceptance: no code path opens or writes engram's database. Mneme keeps its own SQLite file.
- S2. Hexagonal core. "núcleo (sin I/O)" holding "ingest | query | recall" and "graph: Entity, Relation, Community", with output ports "MemorySource --> engram (JSON de export)", "Extractor --> reglas hoy, LLM después", "GraphStore --> SQLite propio".
  - Acceptance: `internal/graph`, `internal/extract`, `internal/ingest` and `internal/query` import only the standard library and each other. Adapters depend inward only.
- S3. Ingestion. "Ingesta por snapshot del export. `engram export` entrega un JSON donde cada observación trae `sync_id` (identidad estable) y `revision_count` (detección de cambios)." "Transporte inicial: el CLI. No exige que el daemon HTTP esté corriendo."
  - Acceptance: running ingest twice with no source change modifies nothing. A changed memory is re-derived. A memory that is soft-deleted (`deleted_at`), superseded (`superseded_by_sync_id`) or absent from the snapshot is retired. An empty snapshot never retires anything unless explicitly allowed.
- S4. Temporal relations. "Cuando una memoria cambia, sus relaciones se invalidan (`t_invalid`) en vez de borrarse."
  - Acceptance: relations are never deleted. A relation its memory no longer asserts gets an invalidation time and stays queryable as history. A relation a new revision still asserts is left untouched.
- S5. Extractor port. "La interfaz `Extractor` y `RuleExtractor` ya existen en tu fork; se portan tal cual y dejan abierto un adaptador LLM."
- S6. MCP tools. "Herramientas MCP con prefijo `graph_*`. En el fork se llamaban `mem_*` y chocarían con las de engram." and "Servidor MCP con ingesta perezosa: si el grafo está desactualizado, se refresca antes de responder."
- S7. CLI. "Esqueleto de punta a punta: `mneme ingest` y consultas por CLI sobre tus memorias reales."
- S8. TUI and recall. "TUI y recuperación compuesta (grafo más búsqueda de engram)." Only the TUI is in this round; composite recall depends on the engram adapter and the MCP tools, so it is sequential work (T9).
- S9. Extraction quality. "Calidad de extracción, midiendo el ruido con tus datos antes de decidir entre mejores reglas o LLM. Aquí sí recomiendo una investigación acotada del estado del arte." The research ran in this round (R1); the measurement needs T1-T7 done. Choosing rules or LLM is the user's decision.
- S10. Layout. `cmd/mneme/`, `internal/graph/`, `internal/ingest/`, `internal/extract/`, `internal/query/`, `internal/adapter/engram/`, `internal/adapter/sqlite/`, `internal/adapter/mcp/`, plus `internal/adapter/tui/` and `internal/extract/rules/`.
- S11. Contract. The exported API of `internal/graph`, `internal/extract`, `internal/ingest` and `internal/query` is the source of truth for every adapter. Adapter tasks do not change it; they report the need to the parent.

Assumptions:

- A1. Module path `github.com/Edcko/Mneme`, the same as the fork.
- A2. Entity identity is (project, type, canonical name). The fork's character-frequency similarity merge is not ported: it merges anagrams (node/deno) and near names (react/preact, vite/vitest).
- A3. The fork rule "a new relation invalidates every active outgoing relation of the same type from the same source" is not ported. Invalidation follows the source memory's lifecycle (S4).
- A4. Communities are computed on read as connected components. They are not stored.
- A5. Data lives in `~/.mneme/mneme.db`, overridable with `MNEME_DATA_DIR`. The engram binary is `engram` from `PATH`, overridable with `MNEME_ENGRAM_BIN`.
- A6. MCP tool set: `graph_search`, `graph_entity`, `graph_traverse`, `graph_history`, `graph_status`.

## Tasks

Route evidence: T2-T6 are independent units of behavior with disjoint edit surfaces, each several files and well over 100 lines, launched together in one turn (Writer trigger, parallelism). T0, T1, T7 and T8 have no writer reason and run inline.

- [ ] T0 · S1, S10 · inline · scaffold: module, dependencies, license, git · commit:
- [ ] T1 · S2, S3, S4, S11 · inline · core: graph domain, extract port, ingest and query use cases · commit:
- [ ] T2 · S5 · delegated, parallel · rule extractor port in `internal/extract/rules` · commit:
- [ ] T3 · S1, S4 · delegated, parallel · SQLite graph store in `internal/adapter/sqlite` · commit:
- [ ] T4 · S3 · delegated, parallel · engram export source in `internal/adapter/engram` · commit:
- [ ] T5 · S6 · delegated, parallel · MCP server in `internal/adapter/mcp` · commit:
- [ ] T6 · S8 · delegated, parallel · TUI in `internal/adapter/tui` · commit:
- [ ] T7 · S7 · inline · CLI, composition root, README · commit:
- [ ] T8 · S9 · inline · measure extraction noise on real data and report options
- [ ] T9 · S8 · not in this round · composite recall
- [x] R1 · S9 · delegated, read-only · state-of-the-art research (Log L6)

## Log

- L1. Original request, verbatim: "miraaaaa https://github.com/Edcko/Mneme / Hace tiempo comenzamos estoooo / Y es un fork https://github.com/Gentleman-Programming/engram / pero deje de darle mantinimiento. Asi que es momento de tomar lo mejor del mundo y los nuevos desarrollos y hacer algo increible con Mnemeeeeeeeeeeee / que opinas?"
- L2. 2026-12-12, user: "Excelente pregunta que seria lo mejor bajo tu opinion?" The assistant recommended a companion graph layer next to engram instead of a replacement fork.
- L3. 2026-12-12, user: "si", answering "¿Te parece bien ese rumbo para que pase a proponerte la arquitectura?"
- L4. 2026-12-12, user: "avanza en paralelo con las fases que no se solapen", answering "¿Arranco con la fase 1?" after the architecture proposal.
- L5. Evidence, upstream engram `2b5772c`, `internal/store/store.go`: `exportWithProjectScope` selects every observation with no `deleted_at` filter, so soft-deleted rows appear in the export with `deleted_at` set and hard-deleted rows are absent. `Observation` also carries `superseded_by_sync_id`. An observation with an empty project belongs to its session's project. Timestamps are `YYYY-MM-DD HH:MM:SS` in UTC.
- L6. Research R1 (2026-12-12). Only the Zep/Graphiti paper was opened in full; the rest is search-snippet level and must be re-verified before being quoted. Shortlist that fits the constraints: (1) corpus-level document-frequency filter on concept candidates, (2) conservative merge policy, normalized exact match plus alias table and never fuzzy alone, (3) co-occurrence graph as a ranking signal, (4) optional LLM confirmation for merge candidates, (5) YAKE or RAKE keyphrase scoring. Item 2 matches assumption A2.
- L7. Environment: Go 1.27.4. Receipt-driven development is off (global), so no native review runs. Git had no global identity; the repository uses the identity of the fork's own commits, set locally.
