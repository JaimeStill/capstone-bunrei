# goal · capstone.data-intelligence.bunrei

- **State:** building
- **Task:** foundation-notes
- **Branch:** foundation-notes

## Tasks

1. [x] metadata
2. [x] metadata-text
3. [x] text-layer
4. [x] vision
5. [x] messaging-append
6. [x] messaging-work-queue
7. [x] state
8. [x] document-extraction
9. [x] api
10. [x] profiles
11. [x] messaging-follow
12. [x] docproc-settings
13. [x] jobs
14. [x] prompts
15. [x] event-stream
16. [x] tool-packaging
17. [ ] foundation-notes

## Task brief · foundation-notes

**Problem**

`.foundation` designed the protocol and upload contracts in the root's notes, but Bunrei's context
README doesn't point to them, so a reader of the capability map can't find the contract an entry
builds or learn that go-web-sdk's handler serves the upload protocol. The map also still marks
metadata capture planned, though metadata records reach consumers as output events. Bunrei's
currency reports the client module's docproc trailing. This is the goal's last task.

**Behaviors**

1. **Bunrei is current.** Bunrei's currency exits 0: the client module requires docproc v0.12.0,
   and the client changelog lists it under Unreleased. No client tag is cut.
2. **"Protocol and client module" cites the root's `protocol` note**,
   `capstone-data-intelligence/context/protocol.md`, in the README's backticked style.
3. **"Chunked upload" cites the root's `upload` note**,
   `capstone-data-intelligence/context/upload.md`, and says go-web-sdk's upload handler, mounted by
   Bunrei at `/api/uploads`, serves the protocol.
4. **"Metadata capture" is marked built.** docproc's format stages capture metadata and Bunrei
   parses no format; each record reaches consumers as a `bunrei.job.output` event, citing the root's
   `events` note's "Metadata outputs". The entry no longer points at the goal's roadmap file.

**Test seams**

- `mise run currency`, exiting 0.
- `mise run check`, with lint-context and lint-references passing over the README.

**Slices**

1. **Upgrade:** client/go.mod takes docproc v0.12.0, with its Unreleased changelog line; done when
   currency exits 0 and the check passes.
2. **The README:** behaviors 2–4.

**Out of scope**

- A client release.
- Editing the root's notes, which the sync's pending edits carry.
- Any other capability-map entry.

**Door**

Two-way: a dependency bump and prose, no tag.

## Progress

slices 2/2 committed · standards ✓ (no changes) · spec ✓ (no gaps) · editor ✓

## Decisions

- capstone: contracts (`chunks`, `protocol`, `events`) are designed in `.foundation` at
  capstone-data-intelligence; Bunrei and Mikoshi build against them, and a task that reads one opens
  its summary with "Waits on".
- capstone: items join contexts by reference and a context covers its descendants; chunks and
  embeddings stay keyed by content and carry no context.
- metadata-text: Skype conversation records are not rendered (backlog).
- text-layer: a page's text layer stands in for its vision text when it holds at least the
  threshold's words, a word being a run of letters or digits. A page with no layer always goes
  to vision. 100 is a starting value, to be tuned from the live run's measurements of thin
  pages skipped and vision words lost. Rejected OCRmyPDF's any-text rule, which skips every thin
  page, and bitmap coverage, which needs a Python layout pass or a new docproc adapter.
- text-layer: a OneNote picture is an image and uses vision. Its OCR text reaches chunks only
  through its page's Markdown, and there is no backlog entry for it.
- vision: Mikoshi's chat agent system prompt (`.mikoshi` `agent-prompt`) follows Bunrei's
  prompt-override pattern.
- vision: kept card sampling; rejected the finding's lower vision temperature (temperature 0 loops
  at 1,120 image tokens, and overflow is tested only at 1.0).
- messaging-work-queue: a work-queue stream takes one worker group per subject, so two kinds of
  work need two queues.
- state: GetJob finds no job past BUNREI_JOBS's 30 days.
- state: blob objects expire through the root-level `expiry` package (no library pages a storage
  prefix by age) on go-database's `sweep`; startup refuses a content or input age at or below the
  renew age. Rejected a bucket lifecycle rule (docproc/storage's recommendation): go-storage can't
  set one, the stack creates no bucket, SeaweedFS support unconfirmed.
- document-extraction: docinfer's `Options` carries `Document` and `Timeline` as optional
  `*Extract`s beside the per-source `Extract`, each with its own prompt and schema; Bunrei's
  Submit, CompleteUpload, and `queued` carry all three (`api`). Rejected a scope setting on one
  Extract.
- document-extraction: a text past `Extraction.WindowRunes` is windowed by `chunk.Splitter` and
  combined by repeated calls with the same Extract under a fixed combine instruction, every call
  cached by its own input's SHA-256. A rune bound, since the gateway can't tokenize for `agent`.
  No default. Rejected Athena's 10,000-character truncation, marking long texts incomplete, and
  langchaingo's map-reduce chain.
- document-extraction: `job` yields no checkpoint while `Document` is set, so such a job restarts
  from the beginning. Rejected carrying text SHA-256s in `Checkpoint`.
- api: Bunrei's own Commands and Queries refuse with `client`'s
  `urn:standards-lab:bunrei:problem:<name>` types; the upload protocol keeps go-web-sdk's and the
  draft's types, and an unmatched route keeps `about:blank`.
- profiles: a library that serves several hosts exports its settings and their assembly; each host
  keeps its own transport, environment, and reports. docinfer's `profile` package (v0.7.0) builds
  pipelines for cmd/docinfer and Bunrei. Rejected: Bunrei's own copy of cmd/docinfer's config.
- profiles: `layer_words` keeps its name everywhere; rejected renaming it.
- messaging-follow: a lost stream never surfaces as an error from Follow on nats, so a job whose
  stream is gone fails at its own next `Append`. Rejected: a bounded `MaxResetAttempts`.
- jobs: fencing follows the job's subject through `Journal.Follow`, headers only. Rejected:
  polling `Read`, a KV watch, a core NATS subscription, cancellation on the queue's delivery
  context.
- jobs: rejected Bunrei's own copy of cmd/docproc's bounds and its zero-as-default, one
  whole-block `BUNREI_DOCPROC` variable as `profiles` uses, a `work_dir` default under TMPDIR, and
  a startup free-space guard.
- jobs: the integration tier proves a killed replica's job resumes by cache replay, since
  docinfer checkpoints only mail-store inputs.
- prompts: Bunrei keeps its own override store. Rejected: a library shared with `.mikoshi`
  `agent-prompt`, because the scopes differ (per profile and stage, against one global prompt).
  Extract one only once both exist and duplicate.
- prompts: data becomes immutable only once it makes an association.
  - Until an attempt start resolves an override, its name, instructions, profile, and stage can
    be updated, and it can be deleted. The resolution transaction sets `used`, and after that
    both are refused with 409 `prompt-override-used`.
  - Activation is a separate action, and an active override that is moved arrives inactive.
  - Rejected: freezing at activation, and herald's unguarded Update and Delete.
- prompts: a prompt is overridable instructions plus a specification fixed per profile and stage
  in configuration. It is sent as the instructions, a blank line, then the specification, and
  docinfer is unchanged. `standard@v1` keeps today's vision prompt as its instructions, so the
  cache still hits. A vision specification needs `standard@v2` and a new acceptance run.
  Rejected: a specification in code (herald's way), and a specification field in docinfer.
- event-stream: everything that crosses Bunrei's boundary lives in `client`, including the event
  type and extension names and the manifest tally, and `domain/jobs` keeps no copy. The check
  fails when `client` requires the root module.
- event-stream: a consumer reads a job in order through `Journal.Read` and `Journal.Follow` on
  that job's subject. Mikoshi's `ingest` follows each job it submits. No go-messaging work is
  needed.
- event-stream: an attempt appends on its held fold and last sequence, and reads the subject only
  after a conflict. Rejected: re-reading from sequence 0 on each append.
- tool-packaging: the image builds on `debian:13.8-slim` (glibc), and an apt pin takes only
  src:libreoffice and src:liborcus from trixie-backports. Rejected: Alpine with a static musl
  docproc-ooxml; Ubuntu 26.04; Debian 13's LibreOffice 25.2; for ffmpeg 9, BtbN's rolling
  builds, a source build, and Debian testing.
- tool-packaging: soffice runs through the exec runner, through docproc v0.12.0's
  `stages.Options.LibreOfficeExec`, whose default stays the container. Rejected: the host's docker
  socket, and excluding the office and vision-converted routes.
- tool-packaging: soffice runs under its own bound, docproc's `soffice_memory` settings key, which
  takes `tool_memory` when unset. Bunrei sets 8 GiB, because soffice failed under a 4 GiB
  RLIMIT_AS on the host; in the image, Debian's build also converted under 2 GiB, a margin not
  measured.
- tool-packaging: docproc renders SVG through rsvg-convert, at least 2.58, because Debian's
  ImageMagick lacks librsvg. Rejected: a source-built ImageMagick, refusing SVG, and ImageMagick's
  own MSVG renderer, which follows hrefs.
- tool-packaging: startup requires every docproc route not in `jobs.exclude`. Rejected: a separate
  `jobs.require`.
- tool-packaging: the image is built from its Dockerfile, not published, and showcase `services`
  builds it. Publishing goes to the backlog.

## Pending edits

- coordinator · `docs/data-intelligence.md`. "Open items": drop `state`'s question; go-messaging
  v0.5.0 dead-letters a job whose last delivery died; docproc v0.10.0 resolves `metadata`;
  `text-layer` resolved; OneNote pictures use vision. "Text layer and vision": cite docs-corpus
  v0.2.0, not ~/docs; docinfer v0.5.0's 100-layer-word skip resolves `text-layer` (pdftotext reads
  columns separately; misses are words split across them); `vision` resolved, keeping the starting
  prompt and card sampling (2 of 1,234 pages with 100+ layer words come back described, one an
  unreadable table; docinfer's `docs/acceptance.md`, "Described pages"); the `prompts:` Decisions'
  rule for a vision specification. "docinfer's configuration": `layer_words` 100 in cmd/docinfer and
  Bunrei (docinfer's `docs/acceptance.md`, "The layer-word threshold"); Bunrei's
  `Extraction.WindowRunes` 100,000; hosts build through docinfer's `profile` package; the `prompts:`
  Decisions' per-stage specification and default instructions (`prompt`), `standard@v1` unchanged.
  "Bunrei", detail "State": BUNREI_JOBS 30 days, BUNREI_WORK no max age; `content/` 67 days (renewed
  after 7), `input/` 30, `upload/` twice the 24-hour upload lifetime; docproc's index 30, outbox and
  inbox 7; a sweep reactor deletes each past its age, blobs by prefix; no BUNREI_UPLOADS. "API":
  routes under `/api`; uploads are PostgreSQL rows over blob chunks; `client` tags from
  `client/v0.1.0`. "Models and stages": an active override replaces a stage's default instructions,
  resolved at each attempt's start (Bunrei's `docs/prompt-overrides.md`); `started` records the
  composed prompt. "Tool packaging": the `tool-packaging:` Decisions and Bunrei's
  `docs/image.md` (rsvg-convert from librsvg2-bin, `soffice_memory`, 7zz 26.06). "Distribution":
  per-replica `Bounds` (vision 4, transcription 32, extraction 4, embeddings 4) cap the bulk key;
  each replica runs `workers` work workers plus a dead-letter worker; another finishes a killed
  replica's job from its checkpoint or from cache.
- capstone-data-intelligence · `context/chunks.md`, "Fields" and "Source occurrence": a source's
  text SHA-256 is its `sha256`, else its `output`'s; a metadata source may carry the record output
  it renders, whose `sha256` is the record's; links move to docinfer v0.4.0 and docproc v0.10.0.
- docs-corpus · `docs/baseline.md`, "v0.2.0": add the runs `docproc-v0.10.0/` (binaries
  `bin-v0.10.0/`) and `docinfer/text-layer/`; link docinfer's
  `docs/acceptance.md#docs-corpus-v020-with-the-text-layer-skip`.
- coordinator · `context/messaging.md` and `docs/messaging.md`, "A stream-backed root": drop
  "(planned)"/"Planned."; go-messaging builds, on nats, append and read as `messaging.Journal`
  (v0.4.0), the work queue as `messaging.Queue` (v0.5.0), and subject follow as `Journal.Follow`
  (v0.7.0), each with a `docs/usage.md` section. `context/messaging.md`: Bunrei's job root uses the
  Journal and its workers fence through Follow; retire "A dead-letter stream, deferred…" (the queue
  dead-letters onto its stream's own subject; replay unbuilt); "Open": a replicated stream
  deduplicates before the expected-sequence check, so a stale repeat in the window gets the
  original's sequence, not `ErrConflict`; "Decisions": work-queue workers run through
  `messaging.Runtime.Work` because go-core's reactor detaches handlers from their source's
  cancellation (go-core unchanged); Follow retries consumer re-creation until its context ends, then
  ends quietly; "Assumptions", outbox bullet: Bunrei appends job events through `messaging.Journal`.
  `docs/messaging.md`, "The capability ledger", Standard rows: a durable-job work queue with
  extension, retry limit, backoff, dead letters (`messaging.Queue`, apart from `Broker`); following
  a stream subject from a sequence, optionally headers only (`messaging.Journal.Follow`).
- coordinator · `context/data-intelligence.md` go-messaging asks: append, work queue, and subject
  follow are built; per-subject `Read`/`Follow` meet the rest.
- docproc · `context/bunrei.md`: drop "is planned". "The profile": the vision prompt and sampling;
  its prompts are defaults a runtime override replaces; "the extraction spec" becomes three optional
  extracts. "A job" and the last request: the work queue extends a running delivery (v0.5.0);
  `docinfer.Options.Final` comes from `messaging.Worker.Final`. "Fencing": `Journal.Follow`. "A dead
  last delivery" closes: the queue dead-letters past `MaxDeliver` without running the handler;
  Bunrei's dead-letter worker appends `failed` from `bunrei.work.dead` and parks its own on
  `bunrei.work.dead.parked`, both on BUNREI_WORK. "Requests to go-messaging": v0.4.0's
  `messaging.Journal` meets "A publish on a subject the caller names" with a guarded append and
  bounded read; per-subject `Read`/`Follow` meet the rest. "State and subjects": keys
  `content/ab/<sha256>` and `input/ab/<sha256>` (docproc/storage's layout), upload chunks
  `upload/<upload>/<offset>/<append id>`; PostgreSQL holds upload and submission tables; no
  BUNREI_UPLOADS; the retentions above; Bunrei's sweep replaces "The host sweeps content by age";
  drop "The names and retentions are the `state` task's".
- capstone-data-intelligence · `context/protocol.md` ("Ownership", "The client module") and
  `context/events.md` ("Ownership"): `state` creates `client` with the job types; `api` completes
  and releases it; `client` requires docinfer v0.6.0 and docproc v0.10.0, and its `Version`, `1`, is
  the wire version in `urn:standards-lab:bunrei:client:1`. `protocol.md`'s and `upload.md`'s
  "Ownership": uploads are PostgreSQL rows over blob chunks. `protocol.md`, `events.md`,
  `athena.md`: the `document-extraction:` Decisions' scopes (docinfer v0.6.0) and three extracts,
  under the 256 KiB cap; `inference` carries `scope`. `events.md`, "Lineage and layer": `failed` may
  lack `causationid`, or name an unappended part event (Bunrei's `docs/events.md`). "Result
  batches": `batch_bytes` at most 768 KiB. `protocol.md`: `api`'s 409s, problem URNs, base64 Submit,
  and upload's problems; `profiles`' 422 `unknown-profile`; `client/v0.2.0` through `client/v0.4.0`
  (event, extension, and layer names, `Source`, `Tally`) as Bunrei's `client/CHANGELOG.md` lists;
  "Profiles and extraction": the `prompts:` Decisions' prompt split and immutability.
- coordinator · roadmap: `state`'s summary drops "uploads"; in
  `capstone.data-intelligence.mikoshi.toml`, `ingest` follows each job's subject, `agent-prompt`
  builds Mikoshi's own store on the `prompts:` Decisions' split and immutability, and
  `admin-overlay` reads each pair through Bunrei's GetCurrentPrompt. Backlog: picture metadata
  beyond EXIF (IPTC, maker notes, reverse geocoding); Skype conversation records
  (`MediaMailConversation`) as metadata text; docinfer's transcription cache key omitting go-ai's
  default instruction; a Mikoshi prompt-tuning view of Bunrei's overrides; atomic multi-event
  appends (JetStream batch publish, once nats.go supports it); a Postgres `SKIP LOCKED` provider of
  go-messaging's work-queue contract; docinfer cache retention; go-messaging's nats `Read` outliving
  its context during ordered-consumer re-creation; consuming `bunrei.work.dead.parked`; honoring the
  gateway's `RetryAfter`; go-core's `processtest.Process` exposing Kill or a PID, and a reactor
  group as one lifecycle participant; go-core's lifecycle doubling error prefixes
  (`pipelines: pipelines:`; Bunrei's runners' `runners: stages:`, `runners: index:`); publishing
  Bunrei's image (showcase `services` builds it).
- architecture · `principles/tool-beside-library.md`: the `profiles:` Decision on a library with
  several hosts (docinfer's `profile`). `standards/go-elemental/principles/domain-files.md`: a role
  for a work-queue handler file (`worker.go`). New `principles/association-immutability.md`: the
  `prompts:` immutability Decision as a principle, since freezing earlier locks out corrections
  (example: Bunrei's prompt overrides). New `principles/service-client-module.md`, indexed: the
  `event-stream:` client-module Decision (example: Bunrei's `client`).
- capstone-mikoshi · goal record: drop the sharing question; `prompts` chose Bunrei's own store.
- docproc · a note on cmd/docproc's move to v0.12.0: bounds tests set `LibreOfficeMemory` to
  `Memory`; hosts need rsvg-convert, which `docs/command.md`'s unit-timeout list gains.
