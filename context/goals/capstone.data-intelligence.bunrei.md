# goal · capstone.data-intelligence.bunrei

- **State:** idle
- **Task:** none
- **Branch:** none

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
12. [ ] docproc-settings
13. [ ] jobs
14. [ ] prompts
15. [ ] event-stream
16. [ ] tool-packaging
17. [ ] foundation-notes

## Task brief · docproc-settings

**Problem**

docproc's run settings live only inside cmd/docproc, filled from 20 `DOCPROC_` environment
variables with no JSON shape. Bunrei's `jobs` builds a dispatcher and needs the same settings.
The `profiles:` Decision says a library with several hosts exports its settings and their
assembly, and rejects a host's own copy. This task gives docproc a `settings` package that
cmd/docproc and Bunrei both use, released as docproc v0.11.0, which `jobs` requires.

**Behaviors**

1. docproc gains a `settings` package exporting `Settings`, `Decode`, `Settings.Validate`, and an
   assembly into `stages.Options`, `dispatch.Limits`, the claim release bound, and the puts in
   flight. It imports only the standard library and docproc's own packages, so the base module
   still requires `golang.org/x/text` alone.
2. `Settings` holds 21 flat snake-case keys, each named for its `DOCPROC_` variable without the
   prefix, plus `puts`:
   - `tool_memory`, `unit_timeout`, `stream_idle`
   - `max_parts`, `max_bytes`, `max_depth`
   - `bomb_ratio`, `bomb_size`, `archive_entries`, `claim_release`
   - `concurrency`
   - `pdf_dpi`, `pdf_text`, `pdf_max_pixels`
   - `frame_max_side`
   - `magick_area`, `magick_memory`, `magick_map`, `magick_disk`
   - `audio_limit`, `puts`
3. Every key whose zero means "no bound" or silently changes output is required:
   - `tool_memory`, `unit_timeout`, `stream_idle`
   - `max_parts`, `max_bytes`, `max_depth`
   - `bomb_ratio`, `bomb_size`, `archive_entries`, `claim_release`
   - the four `magick_*` limits
   - `pdf_max_pixels`, `frame_max_side`, `pdf_text`

   `Validate` refuses each one left unset and names every missing key in one error. An explicit
   `0` is accepted and means no bound.
4. Only these four keys are optional, each defaulting to docproc's own value, which the package
   doc names by its constant:
   - `pdf_dpi`: `document.DefaultDPI` (150)
   - `audio_limit`: `audio.DefaultWindowLimit` (30s)
   - `concurrency`: 1
   - `puts`: 1
5. In JSON, a duration (`unit_timeout`, `stream_idle`, `claim_release`, `audio_limit`) is a Go
   duration string such as `"10m"`, read by `time.ParseDuration`. A number or an unparsable
   string is refused, naming the key. Sizes are integer bytes, counts are integers,
   `bomb_ratio` is a number, and `pdf_text` is a boolean.
6. `Validate` refuses each of the following, naming the key, and every refusal matches the
   package's `ErrRequest`:
   - a negative value
   - `bomb_ratio` and `bomb_size` with exactly one of them zero
   - a set `pdf_dpi`, `concurrency`, or `puts` below 1
   - a set `audio_limit` that the audio cutter refuses
   - anything `stages.Build`'s option check would refuse
7. `Decode` decodes and validates in one step. It refuses an unknown member and input that isn't
   JSON, each matching `ErrRequest`.
8. A validated `Settings` assembles into three parts. An optional key left unset assembles to its
   documented default.
   - A `stages.Options` carrying the run bounds, the inspection options, the PDF request, the
     frame's largest side, the Magick limits, the audio window limit, and the concurrency. Every
     field no key covers stays zero, so `Exclude` and `Env` remain each host's own.
   - A `dispatch.Limits` of the three caps.
   - The release bound and the puts in flight.
9. cmd/docproc's starting values become one `Settings` with all 21 keys set: today's values, and
   `puts` at 1.
   - Each `DOCPROC_` variable overrides its key, and a new `DOCPROC_PUTS` overrides `puts`. An
     unset or empty variable keeps the starting value.
   - A bad value still fails the run before any tool is looked up, naming every bad variable.
   - Its command line, exit codes, run directory, and every existing variable's meaning are
     unchanged.
10. Documentation and releases:
    - docproc's API docs gain the package's section: its key table, which keys are required and
      which optional, the formats, and the defaults.
    - The command docs gain `DOCPROC_PUTS`.
    - Each module's CHANGELOG states its release, and `storage`, `postgres`, and `cmd/docproc`
      require base v0.11.0.

**Test seams**
- `settings.Decode` and the assembly: table tests with JSON in, refusals and assembled options
  out.
- cmd/docproc's configuration node, through its existing app test harness with the environment
  set.

**Slices**
1. Upgrade docproc. Done when docproc's currency reports only held items and its check passes.
   - go-core v0.14.0 in cmd/docproc
   - rust 1.100.1 and cargo-deny 0.22.2 in the mail and OneNote tools
   - gotenberg 9.10.3-libreoffice as `picture.LibreOfficeImage`, with a CHANGELOG entry
   - jdx/mise-action v5.4.0
   - MimeKit, MsgKit, and typed-path stay held
2. `Settings` and `Decode`: the shape with its JSON formats, and `Validate` with the required and
   optional rules and every refusal, with the package doc.
3. Assembly into `stages.Options`, `dispatch.Limits`, the release bound, and puts, with the
   optional defaults. Proven by building stages from an assembled value over the unit tier's
   stand-in tools. Includes the API docs section.
4. Move cmd/docproc onto `settings`, adding `DOCPROC_PUTS`. The existing environment and
   integration tests pass unchanged, and the command docs gain the row.
5. Release prep:
   - the base CHANGELOG's v0.11.0
   - `storage`, `postgres`, and `cmd/docproc` require it, with CHANGELOG entries v0.1.9, v0.1.9,
     and v0.2.9
   - the check passes in every module

**Out of scope**

Bunrei's `docproc` block and its adoption (`jobs`). A JSON config file or `--config` flag for
cmd/docproc. Settings for `Exclude`, the tool `Env`, `Inspect.Policy`, the picture request,
`pages_per_process`, the other video and audio request fields, and the postgres index's lease and
flush. Any library default beyond the four existing ones. Upgrading MimeKit, MsgKit, or
typed-path.

**Door**

One-way for the four tags, since pushed module versions reach the module proxy and Bunrei. Every
step before tagging is two-way.

**Release**

`v0.11.0`, `storage/v0.1.9`, `postgres/v0.1.9`, `cmd/docproc/v0.2.9`

## Decisions

- capstone: contracts (`chunks`, `protocol`, `events`) are designed in `.foundation` at capstone-data-intelligence; Bunrei and Mikoshi build against them, and a task that reads one opens its summary with "Waits on".
- capstone: items join contexts by reference and a context covers its descendants; chunks and embeddings stay keyed by content and carry no context.
- metadata-text: Skype conversation records are not rendered (backlog).
- text-layer: a page's text layer stands in for its vision text when it holds at least the
  threshold's words, a word being a run of letters or digits. A page with no layer always goes
  to vision. 100 is a starting value, to be tuned from the live run's measurements of thin
  pages skipped and vision words lost. Rejected OCRmyPDF's any-text rule, which skips every thin
  page, and bitmap coverage, which needs a Python layout pass or a new docproc adapter.
- text-layer: a OneNote picture is an image and uses vision. Its OCR text reaches chunks only
  through its page's Markdown, and there is no backlog entry for it.
- vision: Bunrei's profile prompts are defaults; an active override stored at runtime replaces
  each, as ~/code/herald does. Overrides are scoped per profile and stage (`vision`,
  `transcription`), at most one active per pair; the extraction prompt stays the caller's.
  Rejected: prompts fixed in code or configuration only, and per-request prompt overrides.
- vision: Bunrei rebuilds a profile's docinfer pipeline when its resolved prompts change; docinfer
  gains no per-run prompt, so `Profile` stays known before any job runs.
- vision: a retried job's attempt uses the prompts active when it starts; its `started` records
  them.
- vision: the override Queries and Commands join the protocol and the `client` module.
- vision: a new task, `prompts`, after `jobs`, builds the override store, API, and resolution;
  `profiles` builds pipelines from configured prompts only. Whether Bunrei and Mikoshi share an
  override library is decided when `prompts` is planned.
- vision: Mikoshi's chat agent system prompt (`.mikoshi` `context-tools`) follows the same pattern.
- vision: kept card sampling; rejected the finding's lower vision temperature (temperature 0 loops
  at 1,120 image tokens, and overflow is tested only at 1.0).
- messaging-work-queue: the queue extends a running delivery itself and ends the handler's
  context once no extension has succeeded within `AckWait`; Bunrei's fencing (`jobs`) covers the
  overlap.
- messaging-work-queue: a work-queue stream takes one worker group per subject, so two kinds of
  work need two queues.
- messaging-work-queue: a dead letter is the original event on `bunrei.work.dead`, with attempt
  and last-error headers; `jobs`' worker on it appends `failed` and acks each.
- messaging-work-queue: `jobs` sets `docinfer.Options.Final` from `messaging.Worker.Final`.
- state: `jobs` owns running jobs. GetJob finds no job past BUNREI_JOBS's 30 days.
- state: `jobs` writes `completed`'s `Manifest` from `Job.Results` plus each attempt's `Done`.
- state: the job root's callers pass UUID job IDs and set `causationid`; `Append` folds the
  decided event before appending, so one the fold can't apply appends nothing, and retries an
  unknown outcome itself (3 times); its subject prefix is `nats.prefix`, through `Options.Prefix`.
- state: blob objects expire through the root-level `expiry` package (no library pages a storage
  prefix by age) on go-database's `sweep`; startup refuses a content or input age at or below the
  renew age. Rejected a bucket lifecycle rule (docproc/storage's recommendation): go-storage can't
  set one, the stack creates no bucket, SeaweedFS support unconfirmed.
- state: docproc/postgres v0.1.8 is fetched direct: the module proxy and sumdb 404 the tag, which
  exists on the public remote.
- state: in-order delivery within a group goes to `event-stream`.
- document-extraction: docinfer's `Options` carries `Document` and `Timeline` as optional
  `*Extract`s beside the per-source `Extract`, each with its own prompt and schema; Bunrei's
  Submit, CompleteUpload, and `queued` carry all three (`api`). Rejected a scope setting on one
  Extract.
- document-extraction: a text past `Extraction.WindowRunes` is windowed by `chunk.Splitter` and
  combined by repeated calls with the same Extract under a fixed combine instruction, every call
  cached by its own input's SHA-256. A rune bound, since the gateway can't tokenize for `agent`.
  No default. Rejected Athena's 10,000-character truncation,
  marking long texts incomplete, and langchaingo's map-reduce chain.
- document-extraction: `job` yields no checkpoint while `Document` is set; Bunrei's `jobs` resumes
  such a job from the start. Rejected carrying text SHA-256s in `Checkpoint`.
- api: Submit and CompleteUpload enqueue each job on BUNREI_WORK; `jobs` only consumes it.
- api: CancelJob cancels only a `queued` job; `jobs`' fencing ends a started one.
- api: Bunrei's own Commands and Queries refuse with `client`'s
  `urn:standards-lab:bunrei:problem:<name>` types; the upload protocol keeps go-web-sdk's and the
  draft's types, and an unmatched route keeps `about:blank`.
- profiles: a library that serves several hosts exports its settings and their assembly; each host
  keeps its own transport, environment, and reports. docinfer's `profile` package (v0.7.0) builds
  pipelines for cmd/docinfer and Bunrei. Rejected: Bunrei's own copy of cmd/docinfer's config.
- profiles: `layer_words` keeps its name everywhere; rejected renaming it.
- jobs: fencing follows the job's subject through `Journal.Follow` with `HeadersOnly`. Rejected:
  polling `Read`, a KV watch, a core NATS subscription, cancellation on the queue's delivery
  context.
- jobs: appends only `started`, `checkpoint`, `attempt.failed`, `completed`, `failed`, and
  `cancelled`; `event-stream` appends the rest; until then `completed` counts no batches.
- jobs: `workers` defaults to max(1, GOMAXPROCS/2) with an override; memory (2 GiB per tool) and
  disk (`dispatch.Limits.Bytes` per job) are the operator's sizing.
- jobs: an attempt that ends without completing, unfenced, with deliveries left appends
  `attempt.failed` with its error, a drain or a lost extension included; a `cancel_requested`
  fence appends `cancelled`, and a newer `started` appends nothing.
- jobs: only the dead-letter worker appends `failed`, caused by the job's last `started`, its
  attempt and error from the dead letter's headers; it acks a job that has already ended.
- jobs: the work worker starts at max deliver 5, ack wait 30s, and backoff 30s, 2m, 10m; the
  dead-letter worker at max deliver 10, ack wait 30s, and backoff 10s, 1m, dead-lettering onto
  `bunrei.work.dead.parked`; each a setting in the `jobs` block.
- jobs: `checkpoint_every` starts at 100, overridable.
- jobs: startup requires no docproc route and logs docproc's stage table; a route without tools is
  `no_processor`; `tool-packaging` decides the required routes.
- jobs: `started.replica` is the host name, `os.Hostname`, with no setting.
- jobs: recovery is proven at the unit tier over go-messaging's memory queue and by a two-instance
  integration test that kills one instance mid-job.
- jobs: docproc's run settings come from docproc's `settings` package (`docproc-settings`, docproc
  v0.11.0); Bunrei's `docproc` block is adopted in `jobs`. Rejected: Bunrei's own copy of
  cmd/docproc's bounds.
- docproc-settings: a key whose zero means no bound or silently changes output is required and
  refused by name when unset, `0` written for no bound; only `pdf_dpi`, `audio_limit`,
  `concurrency`, and `puts` are optional, each defaulting to docproc's own constant or 1.
- messaging-follow: a lost stream never surfaces as an error from Follow on nats, so a job whose
  stream is gone fails at its own next `Append`. Rejected: a bounded `MaxResetAttempts`.
- messaging-follow: released as go-messaging v0.7.0, nats/v0.7.0, and postgres/v0.6.0, which `jobs`
  pins.

## Pending edits

- coordinator · `docs/data-intelligence.md`. "Open items": drop `state`'s question; go-messaging
  v0.5.0's queue dead-letters a job whose last delivery died; `metadata` resolved by docproc
  v0.10.0; `text-layer` resolved; a OneNote picture is an image and uses vision. "Text layer and
  vision": cite docs-corpus v0.2.0, not the retired ~/docs pool. `text-layer`: resolved by docinfer
  v0.5.0's layer-word skip at 100; correct the claim that two-column layers interleave: pdftotext
  reads column by column, and the misses are words split across columns. `vision`: resolved, keeping
  the starting prompt and card sampling, since only 2 of docs-corpus v0.2.0's 1,234 pages with 100+
  layer words come back described, both one unreadable table (docinfer's `docs/acceptance.md`,
  "Described pages"). "docinfer's configuration": add vision's `layer_words`, 100 in cmd/docinfer
  and Bunrei, to be tuned from docinfer's `docs/acceptance.md` ("The layer-word threshold"), and
  `Extraction.WindowRunes`, 100,000 in Bunrei; hosts build through docinfer's `profile` package.
  "Bunrei", detail "State": BUNREI_JOBS keeps 30 days, BUNREI_WORK no max age; `content/` 67 days
  (renewed after 7), `input/` 30, `upload/` twice the 24-hour upload lifetime; docproc's index 30,
  outbox and inbox 7; a sweep reactor deletes past each age, blobs by prefix, not by a lifecycle
  rule; no BUNREI_UPLOADS. "API": routes under `/api`; the upload store keeps PostgreSQL rows over
  blob chunk objects; `client` is released by tag from `client/v0.1.0`. "Models and stages":
  Bunrei's configured vision and transcription prompts are defaults an active runtime override
  replaces per profile and stage. "Tool packaging": the image holds poppler-utils 22.02 or later
  (pdfinfo, for docproc v0.10.0's document stage, beside pdftotext and pdfdetach) and ImageMagick
  7.1 or later (magick, for its vision, picture, and office stages); a deployment supplies the
  database password, storage key, and `AI_GATEWAY_TOKEN` as secrets (Bunrei's README,
  "Configuration"). "Distribution": one `Bounds` per replica (vision 4, transcription 32, extraction
  4, embeddings 4) caps the bulk key; `jobs`' `workers`.
- capstone-data-intelligence · `context/chunks.md`, "Fields" and "Source occurrence": a source's
  text SHA-256 is its `sha256`, else its `output`'s; a metadata source may carry the record output
  it renders, whose `sha256` is the record's, not the text's; links move to docinfer v0.4.0 and
  docproc v0.10.0. It reaches `.mikoshi`'s `ingest`, `contexts`, and `lineage`.
- docs-corpus · `docs/baseline.md`, "v0.2.0": add the runs `docproc-v0.10.0/` (binaries
  `bin-v0.10.0/`) and `docinfer/text-layer/`; link docinfer's
  `docs/acceptance.md#docs-corpus-v020-with-the-text-layer-skip`.
- coordinator · `context/messaging.md`: "Open", "A stream-backed root": drop "(planned)";
  go-messaging builds the append and subject read as `messaging.Journal` (v0.4.0, nats/v0.4.0), the
  work queue as `messaging.Queue` (v0.5.0, nats/v0.5.0), and the subject follow as `Journal.Follow`
  (v0.7.0, nats/v0.7.0); Bunrei's job root appends and reads through the Journal; `jobs` fences
  through Follow and runs the queue's workers. Retire "A dead-letter stream, deferred until a
  consumer needs replay": the queue dead-letters onto a subject on its own stream; replay stays
  unbuilt. Add to "Open": a replicated stream deduplicates an append before checking its expected
  sequence, so a stale repeat within the window returns the original's sequence, not `ErrConflict`.
  "Decisions": a work-queue worker runs through `messaging.Runtime.Work`, since go-core's reactor
  detaches a handler from its source's cancellation; go-core is unchanged. Follow ends quietly with
  its context, retrying consumer re-creation until then. "Assumptions", the outbox bullet: Bunrei
  appends a job's events through `messaging.Journal`.
- coordinator · `docs/messaging.md`, "A stream-backed root": drop "Planned."; go-messaging builds
  the append as `messaging.Journal` (its `docs/usage.md`, "Appending to a stream-backed root"), the
  follow as `Journal.Follow` ("Following a subject"), and the work queue as `messaging.Queue` ("The
  work queue"). "The capability ledger": add Standard rows: a work queue of durable jobs with
  extension, a retry limit, backoff, and dead letters (`messaging.Queue`, apart from `Broker`);
  following a stream subject from a sequence, headers only on request (`messaging.Journal.Follow`).
- coordinator · `context/data-intelligence.md` go-messaging asks: append, work queue, and subject
  follow built (v0.4.0, v0.5.0, v0.7.0); remaining asks move to `event-stream` and `jobs`.
- docproc · `context/bunrei.md`. "The profile": the vision prompt and sampling; its vision and
  transcription prompts are defaults a runtime override replaces; "the extraction spec" becomes
  three optional extracts. "A job": the work queue extends a running delivery; "Fencing" follows
  through `Journal.Follow`; `docinfer.Options.Final` comes from `messaging.Worker.Final`. "A dead
  last delivery": closed; the queue dead-letters past `MaxDeliver` without running the handler, and
  Bunrei appends `failed` from the dead-letter subject, which BUNREI_WORK holds (the stores
  diagram). "Requests to go-messaging": v0.4.0's `messaging.Journal` meets "A publish on a subject
  the caller names" with a guarded append and a bounded read; v0.5.0's queue extends a running
  delivery itself. "State and subjects": keys are `content/ab/<sha256>` and `input/ab/<sha256>`
  (docproc/storage's layout), and an upload's chunks `upload/<upload>/<offset>/<append id>`;
  PostgreSQL holds Bunrei's upload and submission tables; no BUNREI_UPLOADS; the retentions above;
  Bunrei's sweep replaces "The host sweeps content by age"; drop "The names and retentions are the
  `state` task's".
- capstone-data-intelligence · `context/protocol.md` "Ownership" and "The client module";
  `context/events.md` "Ownership": `state` creates `client` with the job types; `api` completes and
  releases it. `client` requires docinfer v0.6.0 and docproc v0.10.0, and its `Version`, `1`, is the
  wire version `urn:standards-lab:bunrei:client:1` names. Its and `upload.md`'s "Ownership":
  Bunrei's upload store keeps PostgreSQL rows over blob chunk objects. `protocol.md`, `events.md`,
  `athena.md`: docinfer v0.6.0 builds both scopes as `Options.Document` and `Options.Timeline`;
  Submit, CompleteUpload, and `queued` carry all three extracts under the 256 KiB cap; `inference`
  carries `scope`. `protocol.md`: `api`'s 409s, problem URNs, base64 Submit, upload's problems;
  `profiles`' 422 `unknown-profile` and `client/v0.2.0`.
- coordinator · roadmap: `state` summary drops "uploads"; `event-stream` takes in-order delivery
  within a group; `jobs` takes emptying docproc's working directory at startup and cancelling a
  started job, and drops the enqueue. Backlog entries: picture metadata beyond EXIF (IPTC, maker
  notes, reverse geocoding); rendering Skype conversation records (`MediaMailConversation`: topic,
  start, end, missed) as metadata text; go-ai's default transcription instruction (sent for an empty
  docinfer prompt) absent from docinfer's transcription cache key; a Mikoshi prompt-tuning view over
  Bunrei's prompt override Queries and Commands; appending several events atomically (JetStream
  atomic batch publish, once nats.go supports it); a Postgres `SKIP LOCKED` provider of
  go-messaging's work-queue contract; docinfer cache retention; go-messaging's nats `Read` outliving
  its context during an ordered-consumer re-creation (fix: as Follow does, stop the iterator on
  context end).
- architecture · `principles/tool-beside-library.md`: a library with several hosts exports its
  settings and their assembly; hosts keep their own transport (docinfer's `profile`).
