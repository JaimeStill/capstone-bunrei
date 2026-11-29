# goal · capstone.data-intelligence.bunrei

- **State:** building
- **Task:** jobs
- **Branch:** jobs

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
13. [ ] jobs
14. [ ] prompts
15. [ ] event-stream
16. [ ] tool-packaging
17. [ ] foundation-notes

## Task brief · jobs

**Problem**

Bunrei accepts jobs and enqueues them on BUNREI_WORK, but nothing runs them: every job stays
`queued` until its 30 days pass. This task adds the worker side: docproc's dispatch and the
profile's docinfer pipeline through `job.Runner` under a `docproc` settings block; checkpoints,
cache replay, and fencing, so a redelivered or cancelled job recovers or stops cleanly; and a
dead-letter worker that ends each job past its deliveries. Requires docproc v0.11.0 and
go-messaging v0.7.0.

**Behaviors**

1. **Configuration.**
   - `docproc` block: merged key by key across the config layers, then decoded by docproc's
     `settings.Decode`; each key overridable by `BUNREI_DOCPROC_<KEY>`, read as JSON or else as a
     JSON string; a refused value names the file key or variable it came from. The four optional
     keys may be omitted; `config.json` starts from cmd/docproc's values; a set 0 for
     `concurrency`, `pdf_dpi`, or `output_writes` is refused.
   - `jobs` block: `workers` (default max(1, GOMAXPROCS/2)); `checkpoint_every` 100; `work_dir`
     required, no default; `exclude` route names, empty by default; `index_lease` 2m,
     `index_flush` 256; work worker max deliver 5, ack wait 30s, backoff 30s, 2m, 10m;
     dead-letter worker max deliver 10, ack wait 30s, backoff 10s, 1m.
   - `messaging` block with `source` `bunrei`.
   - Every key has an environment override. The configuration page describes each block and the
     sizing rule: the volume under `work_dir` needs at least `workers` × `max_bytes` plus the
     tools' scratch space, provisioned by the consumer without a quota like /tmp's.
2. **Startup.** Refuses an unset `work_dir`, a `work_dir` that doesn't exist, and an unknown route
   in `exclude`. Empties `work_dir`'s contents, never the directory, before the dispatcher is
   built. Builds docproc's stages from the assembled settings with `exclude` and an empty tool
   `Env`; logs docproc's stage table and requires no route (a route without tools is
   `no_processor`). Builds one dispatcher over docproc's PostgreSQL index and the content store,
   then one `job.Runner` per profile.
3. **Running a delivery.** The work worker's handler loads the job:
   - an ended job is acknowledged, nothing appended;
   - a job with `cancel_requested` gets `cancelled`, caused by that event, without starting;
   - a job whose profile this replica doesn't serve fails the attempt as transient, appending
     nothing (no `started`, no `attempt.failed`);
   - otherwise it appends `started` (the delivery's attempt, the host name, the resolved
     `Profile`) and runs with the staged input read by its SHA-256, `After` at the last
     checkpoint, the `queued` event's three extracts, and `Options.Final` from
     `messaging.Worker.Final`.
4. **During the run.** Each `Checkpoint` appends `checkpoint`, caused by the attempt's `started`.
   Parts, outputs, warnings, inferences, batches, and progress append nothing (`event-stream`). At
   `Done`, `completed`, whose `Manifest` is `Job.Results` with the attempt's `Done`, counting no
   batches yet. A redelivery resumes from the last checkpoint and replays finished work from the
   cache; a job with a document extract restarts from the beginning.
5. **Fencing.** While a run lasts, the worker follows the job's subject with `Journal.Follow`,
   headers only, from its own `started`. A `cancel_requested` ends the run, appends `cancelled`,
   and acknowledges; a newer `started` ends the run and appends nothing. An append refused because
   another write landed first re-decides from the stored job with the same outcomes. A lost
   stream surfaces at the job's next append.
6. **Failure.** An attempt that ends without completing, unfenced, with deliveries left (a drain
   and a lost extension included) appends `attempt.failed` with its error, through a bounded
   context detached from the ended one, then returns a transient error. An error
   `docinfer.Permanent` recognizes, or a missing staged input, returns as permanent. A full disk
   under `work_dir` fails the attempt as transient.
7. **Dead letters.** The dead-letter worker takes `bunrei.work.dead`, parking its own dead letters
   on `bunrei.work.dead.parked`. For each it appends `failed` with the attempt count and last
   error from the headers, caused by the job's last `started`, or with no `causationid` when the
   job never started, then acknowledges. A job already ended is acknowledged, nothing appended.
8. **Workers.** Each replica runs `workers` work-worker members and one dead-letter member, each
   through `messaging.Runtime.Work`, started after the schema, pipelines, and dispatcher and
   drained before them.
9. **Docs and context.** The composition root's package doc describes the new nodes; the context
   README's capability map marks jobs built; the configuration page gains the three blocks and the
   sizing rule; the repository's development configuration names a `work_dir` explicitly.

**Test seams**
- The jobs worker's handlers at the unit tier: go-messaging's memory journal and queue, a
  dispatcher over stand-in stages, pipelines over aitest.
- The config package's load and finalize.
- The integration tier: the composed binary against the compose stack and the stand-in gateway.

**Slices**
1. **Upgrade capstone-bunrei**: docproc v0.11.0 (root and `client`); docproc/postgres and
   docproc/storage v0.1.9; go-messaging and go-messaging/nats v0.7.0, go-messaging/postgres
   v0.6.0; claude-plugins 0.25.0, ignoring `.agent/state/` while keeping `.claude/briefs/`
   ignored; jdx/mise-action v5.4.0. Done when `marathon currency` exits 0, or reports only held
   items, with the check passing.
2. **The `docproc`, `jobs`, and `messaging` blocks**: layering, environment overrides, defaults,
   refusals, `config.json`'s starting values, the configuration page with the sizing rule. Demo:
   loading the configuration shows the assembled run; a bad key is refused naming its source.
3. **The dispatcher at startup**: `work_dir` checked and emptied, stages built with `exclude`, the
   stage table logged, the index, dispatcher, and one runner per profile composed. Demo: the
   service starts, logs its stage table, and refuses a missing `work_dir`.
4. **Running a job**: the work worker's handler from `started` through `completed`, checkpoints
   and resume, `Final`, the unserved-profile, permanent, disk-full, and drain outcomes, and
   `attempt.failed`, at the unit tier over the memory queue. Demo: a submitted text document
   reaches `completed` through GetJob.
5. **Fencing**: Follow-based fencing for `cancel_requested` and a newer `started`, and the
   refused-append path. Demo: CancelJob on a running job ends it `cancelled`.
6. **The dead-letter worker**: `failed` from the headers, with or without a `causationid`, and
   acknowledging a job already ended. Demo: a permanently failing job reaches `failed`.
7. **Workers per replica and recovery**: the `workers` members and the dead-letter member composed
   as reactors, the package doc and capability map; integration: two instances, each with its own
   `work_dir`, one killed mid-job, the other finishing from its checkpoint to `completed`.

**Out of scope**

Appending part, output, warning, inference, and batch events, and counting batches
(`event-stream`); prompt overrides (`prompts`); packaging the tools and the required routes
(`tool-packaging`); a startup free-space guard; settings for tool `Env`; consuming parked dead
letters; releasing `client`; changes to docproc, docinfer, go-messaging, or ai-hosting.

**Door**

Two-way. The task releases nothing; `client`'s docproc v0.11.0 requirement stays unreleased until
`prompts`.

## Progress

slices 1/7 committed · standards — · spec — · editor —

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
- docproc-settings: Bunrei's `docproc` block is decoded by `settings.Decode` and wired from
  `Settings.Assemble`'s `Run`, Bunrei adding its own `Exclude` and `Env`; it keeps `Decode`'s
  refusal of a set 0 for `concurrency`, `pdf_dpi`, and `output_writes`, not cmd/docproc's
  zero-as-default.
- messaging-follow: a lost stream never surfaces as an error from Follow on nats, so a job whose
  stream is gone fails at its own next `Append`. Rejected: a bounded `MaxResetAttempts`.
- messaging-follow: released as go-messaging v0.7.0, nats/v0.7.0, and postgres/v0.6.0, which `jobs`
  pins.

- jobs: the `docproc` block merges key by key across config layers, each key overridden by
  `BUNREI_DOCPROC_<KEY>` (JSON, else a string), then `settings.Decode`. Rejected: replacing it
  whole with one `BUNREI_DOCPROC`, as `profiles` does.
- jobs: `work_dir` is required with no default; the consumer provisions space with enough storage
  and no quota, unlike /tmp. Startup refuses it unset or missing and empties its contents, never
  the directory; each replica and test instance names its own. Rejected: a default under TMPDIR.
- jobs: `exclude` is a route list in the `jobs` block, empty by default, checked by
  `stages.ParseRoutes`; the tool `Env` stays empty.
- jobs: docproc's PostgreSQL index uses `index_lease` 2m and `index_flush` 256, `jobs` settings.
- jobs: a job whose profile the replica doesn't serve fails the attempt as transient, with no
  `started` or `attempt.failed`; the dead-letter worker's `failed` then has no `causationid`.
- jobs: `client`'s docproc v0.11.0 requirement stays unreleased until `prompts` releases `client`.
- jobs: no startup free-space guard; the volume under `work_dir` needs `workers` × `max_bytes`
  plus tool scratch; a full disk fails the attempt as transient.
- jobs: Bunrei builds a `messaging.Runtime` from a `messaging` block (`source` `bunrei`) to run its
  workers through `Runtime.Work`.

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
  within a group. Backlog entries: picture metadata beyond EXIF (IPTC, maker
  notes, reverse geocoding); rendering Skype conversation records (`MediaMailConversation`: topic,
  start, end, missed) as metadata text; go-ai's default transcription instruction (sent for an empty
  docinfer prompt) absent from docinfer's transcription cache key; a Mikoshi prompt-tuning view over
  Bunrei's prompt override Queries and Commands; appending several events atomically (JetStream
  atomic batch publish, once nats.go supports it); a Postgres `SKIP LOCKED` provider of
  go-messaging's work-queue contract; docinfer cache retention; go-messaging's nats `Read` outliving
  its context during an ordered-consumer re-creation (fix: as Follow does, stop the iterator on
  context end); consuming `bunrei.work.dead.parked`; honoring the gateway's `RetryAfter`.
- architecture · `principles/tool-beside-library.md`: a library with several hosts exports its
  settings and their assembly; hosts keep their own transport (docinfer's `profile`).
- capstone-data-intelligence · `context/events.md`, "Lineage and layer": `failed` may lack
  `causationid`.
