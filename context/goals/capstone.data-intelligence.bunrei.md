# goal · capstone.data-intelligence.bunrei

- **State:** building
- **Task:** event-stream
- **Branch:** event-stream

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
15. [ ] event-stream
16. [ ] tool-packaging
17. [ ] foundation-notes

## Task brief · event-stream

**Problem**

The worker passes on only the job's lifecycle events from docinfer's `job.Update`. It drops
parts, outputs, warnings, inferences, and batches, so a job's subject doesn't carry the content
consumers ingest, and `completed`'s manifest counts no batches. The fold already accepts all 13
event types, and docinfer v0.7.0 already yields every update, so docinfer doesn't change. Each
append re-reads the job's subject from the start, which comes to about 1.1 million decodes on a
500-page PDF. Consumers outside Bunrei need the event type and extension names and the manifest
tally, and `client/v0.4.0` releases them.

**Behaviors**

1. **Every content update becomes an event.**
   - The worker appends a part for a part's own `Event`, plus an output, a warning, an inference,
     and a batch.
   - `Progress` and `Done` are not events.
   - The stamp sets `correlationid`, `jobsequence`, `layer`, and `dataschema` on each one, as it
     already does.
2. **Causation follows events.md.**
   - A part names its parent part's own event. A part with no parent names `started`.
   - An output, a warning, or an inference names its part's own event.
   - A batch names `started`.
3. **Part event IDs are UUIDv7s minted per attempt.**
   - A `causationid` can name a part event that its attempt never appended, because the attempt
     failed, was fenced, or died first.
   - Lineage then falls back to the part's ID and parent, which docproc keeps stable.
4. **A resumed attempt re-emits.**
   - Content that a resumed attempt replays from cache or a checkpoint is appended again, under
     that attempt's own IDs.
   - Consumers de-duplicate on source and docproc's part ID.
5. **`completed` counts the batches.** Its manifest holds:
   - the chunk counts, summed;
   - a SHA-256 over each batch digest, each digest prefixed by its length as 8 big-endian bytes.

   The fold computes both with `client`'s tally, so a consumer gets the same manifest by tallying
   the batches it read.
6. **Batch size is bounded.**
   - Each profile keeps its docinfer `batch_bytes`, which is 512 KiB today.
   - Startup refuses a value over 768 KiB.
7. **An attempt appends on its held fold.**
   - The attempt keeps its folded job and the last stream sequence.
   - Each append starts from them and reads the subject only after a conflict, and then only from
     the last sequence onward.
   - The guards, fencing, and the retry of an unknown outcome are unchanged.
8. **The `client` module gains:**
   - the 13 event type names and the 6 extension names, which `domain/jobs` uses and doesn't
     copy;
   - the manifest tally, a small type that adds a batch and returns the manifest counts.

   `client` requires no package of the service. A test in the check fails when `client`'s module
   requires the root module.
9. **STANDARDS points to the service-client-module principle** in one line.

**Test seams**

- At the integration tier, against a running Bunrei, the subject of a submitted job:
  - carries parts, outputs, warnings, inferences, and batches with the causation of behavior 2;
  - holds a `completed` manifest equal to the client tally's result over the batches read from
    the subject.
- At the integration tier, a killed replica's job resumes and re-emits its replayed content
  under new IDs, which proves behavior 4.
- At the unit tier, the worker's mapping from `job.Update` to events, tested with a fake runner:
  - each kind, with its causation, and the updates that become no event;
  - a causation naming a part event that was never appended.
- At the unit tier, `Append` given a held fold:
  - with no conflict, it reads nothing;
  - after a conflict, it reads only from the held sequence onward.
- At the unit tier, the client tally against a known digest, and configuration finalization's
  refusal of `batch_bytes`.

**Slices**

1. **Client names and tally.**
   - The type and extension names and the manifest tally move into `client`. `domain/jobs` and
     the fold use them through their existing `client` import.
   - The test that `client` requires no root module, and the pointer in STANDARDS.
   - Demonstrated: the existing fold and stamp tests pass on the client names, and the tally
     reproduces a known digest.
2. **Held-fold append.** `Append` takes an attempt's folded job and last sequence. Demonstrated
   by the unit seam's read counts.
3. **Batch bound.** The startup refusal over 768 KiB and its configuration documentation.
4. **Content events.**
   - The worker maps every content update, with causation and per-attempt IDs, and appends it on
     the held fold.
   - `completed` carries the tallied manifest.
   - The integration proof: submit, then read parts, outputs, warnings, inferences, and batches
     from the subject, and match the manifest.
5. **Resumed re-emission.** The integration proof that a killed replica's job re-emits its
   replayed content under new IDs.
6. **Release preparation.**
   - The `client` changelog entry for v0.4.0: the names and the tally.
   - The configuration documentation, the docs that describe the job's events, and the
     capability map marking the event stream built.

**Out of scope**

- Any docinfer change, and any go-messaging work:
  - A durable consumer filtered by subject, and in-order delivery within a delivery group, are met
    by `Journal.Read` and `Journal.Follow` on each job's subject.
  - Multi-event appends stay in the backlog.
- Mikoshi's `ingest`.
- De-duplication by Bunrei itself.
- An upper bound on `batch_bytes` below 768 KiB, or one shared by all profiles.
- Tool packaging and the docproc routes it requires.
- The architecture principle's text, which is a pending edit.

**Door**

- The `client/v0.4.0` tag is one-way: its names and its tally reach Mikoshi.
- Everything else is two-way.
  - There is no schema migration.
  - Events on a job's subject expire with BUNREI_JOBS.
  - The new startup refusal accepts every value configured today.

**Release**

- capstone-bunrei: `client/v0.4.0`

## Progress

slices 5/6 committed · standards — · spec — · editor —
- slice 2: the fence still appends through `Append` (reads from 0), once per fenced attempt; the
  held fold lacks the events the follow saw.
- slice 4: the integration fixture is a UTF-16LE text with a lone surrogate (a warning, no child
  parts; parent-to-child causation proven at the unit tier); part event IDs come from the job
  root's `ids`.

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
- vision: Mikoshi's chat agent system prompt (`.mikoshi` `agent-prompt`) follows Bunrei's
  prompt-override pattern.
- vision: kept card sampling; rejected the finding's lower vision temperature (temperature 0 loops
  at 1,120 image tokens, and overflow is tested only at 1.0).
- messaging-work-queue: a work-queue stream takes one worker group per subject, so two kinds of
  work need two queues.
- state: GetJob finds no job past BUNREI_JOBS's 30 days.
- state: the job root's callers pass UUID job IDs and set `causationid`; `Append` folds the
  decided event before appending, so one the fold can't apply appends nothing, and retries an
  unknown outcome itself (3 times); its subject prefix is `nats.prefix`, through `Options.Prefix`.
- state: blob objects expire through the root-level `expiry` package (no library pages a storage
  prefix by age) on go-database's `sweep`; startup refuses a content or input age at or below the
  renew age. Rejected a bucket lifecycle rule (docproc/storage's recommendation): go-storage can't
  set one, the stack creates no bucket, SeaweedFS support unconfirmed.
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
- jobs: the worker appends only `started`, `checkpoint`, `attempt.failed`, `completed`, `failed`,
  and `cancelled`; `event-stream` appends parts, outputs, warnings, inferences, and batches, and
  until then `completed` counts no batches.
- jobs: fencing follows the job's subject through `Journal.Follow`, headers only. Rejected:
  polling `Read`, a KV watch, a core NATS subscription, cancellation on the queue's delivery
  context.
- jobs: startup requires no docproc route; `tool-packaging` decides the required routes.
- jobs: rejected Bunrei's own copy of cmd/docproc's bounds and its zero-as-default, one
  whole-block `BUNREI_DOCPROC` variable as `profiles` uses, a `work_dir` default under TMPDIR, and
  a startup free-space guard.
- jobs: the integration tier proves a killed replica's job resumes by cache replay, not from a
  checkpoint: docinfer checkpoints only mail-store inputs, which need docproc-mail; checkpoint
  resume is proven at the unit tier, and at the integration tier once `tool-packaging` installs
  docproc-mail.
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
- event-stream: the worker mints a part event's ID per attempt, as a UUIDv7.
  - A `causationid` can name a part event its attempt never appended, because the attempt failed,
    was fenced, or died first. Lineage then falls back to the part's ID and parent.
  - A resumed attempt re-emits what it replays, and consumers de-duplicate on source and docproc's
    part ID.
- event-stream: everything that crosses Bunrei's boundary lives in `client`, and `domain/jobs`
  keeps no copy:
  - the 13 event type names and the 6 extension names;
  - the manifest tally (a SHA-256 over each batch digest, each prefixed by its length as 8
    big-endian bytes, and chunk counts summed).

  The check fails when `client` requires the root module.
- event-stream: each profile keeps its docinfer `batch_bytes`, and startup refuses a value over
  768 KiB. Rejected: one value shared by all profiles.
- event-stream: a consumer reads a job in order through `Journal.Read` and `Journal.Follow` on
  that job's subject. Mikoshi's `ingest` follows each job it submits. No go-messaging work is
  needed. This retires the `state:` Decision "in-order delivery within a group goes to
  `event-stream`".
- event-stream: an attempt appends on its held fold and last sequence, and reads the subject only
  after a conflict. Rejected: re-reading from sequence 0 on each append.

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
  "Bunrei", detail "State": BUNREI_JOBS 30 days, BUNREI_WORK no max age; `content/` 67 days (renewed after
  7), `input/` 30, `upload/` twice the 24-hour upload lifetime; docproc's index 30, outbox and inbox
  7; a sweep reactor deletes each past its age, blobs by prefix; no BUNREI_UPLOADS. "API": routes
  under `/api`; uploads are PostgreSQL rows over blob chunks; `client` tags from `client/v0.1.0`.
  "Models and stages": an active override replaces a stage's default instructions, resolved at
  each attempt's start (Bunrei's `docs/prompt-overrides.md`); `started` records the composed
  prompt. "Tool packaging": the image holds poppler-utils 22.02+ (pdfinfo, pdftotext, pdfdetach)
  and ImageMagick 7.1+ (magick); deployments supply the database
  password, storage key, and `AI_GATEWAY_TOKEN` as secrets (README, "Configuration") and a
  `work_dir` volume of `workers` × `max_bytes` plus tool scratch, outside /tmp's quota
  (`docs/configuration.md`). "Distribution": per-replica `Bounds` (vision 4, transcription 32,
  extraction 4, embeddings 4) cap the bulk key; each replica runs `workers` work workers plus a
  dead-letter worker; another finishes a killed replica's job from cache.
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
  `bunrei.work.dead.parked`, both on BUNREI_WORK . "Requests to go-messaging":
  v0.4.0's `messaging.Journal` meets "A publish on a subject the caller names" with a guarded append
  and bounded read; per-subject `Read`/`Follow` meet the rest. "State and subjects": keys `content/ab/<sha256>` and `input/ab/<sha256>`
  (docproc/storage's layout), upload chunks `upload/<upload>/<offset>/<append id>`; PostgreSQL holds
  upload and submission tables; no BUNREI_UPLOADS; the retentions above; Bunrei's sweep replaces
  "The host sweeps content by age"; drop "The names and retentions are the `state` task's".
  "Assumptions": the `settings.Run` one holds (Bunrei's `docproc` block), and its dispatcher needs a
  consumer-provisioned `work_dir`.
- capstone-data-intelligence · `context/protocol.md` ("Ownership", "The client module") and
  `context/events.md` ("Ownership"): `state` creates `client` with the job types; `api` completes
  and releases it; `client` requires docinfer v0.6.0 and docproc v0.10.0, and its `Version`, `1`, is
  the wire version in `urn:standards-lab:bunrei:client:1`. `protocol.md`'s and `upload.md`'s
  "Ownership": uploads are PostgreSQL rows over blob chunks. `protocol.md`, `events.md`,
  `athena.md`: the `document-extraction:` Decisions' scopes (docinfer v0.6.0) and three extracts,
  under the 256 KiB cap; `inference` carries `scope`. `events.md`, "Lineage and layer": `failed` may
  lack `causationid`, or name an unappended part event (`event-stream:` Decisions). "Result batches": `batch_bytes` at most 768 KiB. `protocol.md`: `api`'s 409s, problem URNs, base64 Submit, and upload's
  problems; `profiles`' 422 `unknown-profile`; `client/v0.2.0`, `client/v0.3.0`, then `client/v0.4.0`
  as Bunrei's `client/CHANGELOG.md` lists;
  "Profiles and extraction": the `prompts:` Decisions' prompt split and immutability.
- coordinator · roadmap: `state`'s summary drops "uploads"; in
  `capstone.data-intelligence.mikoshi.toml`, `ingest` follows each job's subject, `agent-prompt` builds Mikoshi's own
  store on the `prompts:` Decisions' split and immutability, and `admin-overlay` reads each pair
  through Bunrei's GetCurrentPrompt. Backlog: picture metadata beyond EXIF (IPTC, maker notes,
  reverse geocoding); Skype conversation records (`MediaMailConversation`) as metadata text;
  docinfer's transcription cache key omitting go-ai's default instruction ; a Mikoshi prompt-tuning view of Bunrei's overrides; atomic multi-event appends (JetStream
  batch publish, once nats.go supports it); a Postgres `SKIP LOCKED` provider of go-messaging's
  work-queue contract; docinfer cache retention; go-messaging's nats `Read` outliving its context
  during ordered-consumer re-creation; consuming `bunrei.work.dead.parked`; honoring the gateway's
  `RetryAfter`; go-core's `processtest.Process` exposing Kill or a PID, and a reactor group as one
  lifecycle participant; a namesake node doubling its error prefix
  (`pipelines: pipelines:`).
- architecture · `principles/tool-beside-library.md`: the `profiles:` Decision on a library with
  several hosts (docinfer's `profile`). `standards/go-elemental/principles/domain-files.md`: a role
  for a work-queue handler file (`worker.go`). New `principles/association-immutability.md`: the
  `prompts:` immutability Decision as a principle, since freezing earlier locks out corrections
  (example: Bunrei's prompt overrides). New `principles/service-client-module.md`, indexed: the `event-stream:` client-module Decision (example: Bunrei's `client`).
- capstone-mikoshi · goal record: drop the sharing question; `prompts` chose Bunrei's own store.
