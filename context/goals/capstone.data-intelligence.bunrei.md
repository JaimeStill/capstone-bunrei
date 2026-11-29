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
12. [x] docproc-settings
13. [x] jobs
14. [x] prompts
15. [ ] event-stream
16. [ ] tool-packaging
17. [ ] foundation-notes

## Task brief · prompts

**Problem**

A profile's vision and transcription prompts are fixed in configuration, so tuning one takes a
redeploy. Overrides stored at runtime should replace the overridable part of a prompt per profile
and stage. Each attempt runs the prompts active when it starts, and its `started` records them. An
override stays correctable until it first runs. Mikoshi's admin overlay waits on the Queries and
Commands, which `client/v0.3.0` releases.

**Behaviors**

1. **Specification and instructions.**
   - A profile's prompt for a stage is its instructions plus its specification.
   - Each profile's configuration holds a specification per stage beside its settings, and the
     settings' `prompt` is the default instructions.
   - Bunrei sends docinfer the instructions, a blank line, then the specification. An empty part
     is left out along with its blank line, and both parts empty sends no prompt.
   - Startup refuses a specification for a stage the profile doesn't run.
2. **docinfer is unchanged.** It receives the composed text, and that text is what the identity,
   the cache key, and `started` record.
3. **Defaults keep today's prompts.** `standard@v1` keeps today's vision prompt whole as its default
   instructions, with an empty vision specification. With no override active, every profile sends
   what it sends today.
4. **Stages and keys.**
   - A stage is `client.Stage`: `vision` or `transcription`. Any other value is refused with 400
     `invalid-request`.
   - An override keys on a versioned profile name.
5. **CreatePromptOverride** takes a profile, a stage, a name, and instructions, and stores the
   override inactive.
   - An empty name, empty instructions, or a name over 255 bytes is refused with 400
     `invalid-request`.
   - A profile the replica doesn't serve, or a stage that profile doesn't run, is refused with 422
     `unknown-profile`.
   - A name that an override of the same profile and stage already holds is refused with the new
     409 `prompt-override-name-taken`.
6. **UpdatePromptOverride** changes an unused override's name, instructions, profile, or stage,
   with Create's refusals.
   - An active override moved to another profile or stage arrives inactive, and its old pair
     falls back to its default.
7. **DeletePromptOverride** deletes an unused override, active or not. When the deleted override
   was active, its pair falls back to its default.
8. **A used override can't change.** Once any attempt start has resolved an override, Update and
   Delete are refused with the new 409 `prompt-override-used`. An unknown override ID is the new
   404 `prompt-override-not-found`.
9. **ActivatePromptOverride** makes an override its pair's one active override and deactivates the
   previous one, in one transaction.
   - Activating the active override returns it unchanged.
   - Concurrent activations on one pair leave exactly one active.
   - An override whose profile is no longer served is refused with 422 `unknown-profile`.
10. **DeactivatePromptOverride** returns its pair to the default. Deactivating an inactive
    override returns it unchanged.
11. **GetPromptOverride and ListPromptOverrides.**
    - GetPromptOverride returns one override: ID, profile, stage, name, instructions, active,
      created, updated, and used (null until first used).
    - ListPromptOverrides pages them in go-web-sdk's `Page` envelope, newest first, with optional
      filters on profile, stage, active, and used.
12. **GetCurrentPrompt** returns `CurrentPrompt` for a profile and stage. It holds the active
    override (null when the default applies), the effective instructions, and the specification.
    It refuses with Create's 422.
13. **Each attempt resolves its prompts at its start.**
    - Before its guarded append of `started`, the worker reads the profile's active overrides and
      marks each one used, in one transaction.
    - When the resolved prompts differ from the profile's current pipeline, it rebuilds the
      pipeline and its job runner from the models resolved at startup, without listing models
      again.
    - `started` carries the rebuilt pipeline's Profile.
    - Running attempts finish on the runner they started with. Every replica does this on its
      own, with no notification.
14. **ListProfiles shows the prompts active when it is called**, through the same resolution,
    without marking anything used.
15. **The `client` module** gains:
    - the types `Stage`, `PromptOverride`, and `CurrentPrompt`;
    - one method per new Command and Query;
    - the three new problems and their sentinels;
    - the override cases in `unknown-profile`'s documentation.

    It requires docproc v0.11.0.

**Test seams**

- `client.Client` against a running Bunrei, at the integration tier: every Command and Query, the
  refusals, and proof that activating an override changes the next attempt's `started` Profile
  and cache key.
- The prompts service over PostgreSQL: the store, the one-active-per-pair rule, the used mark,
  concurrent activation, and moving an override between pairs.
- The resolution the worker and ListProfiles share, tested with fakes: rebuild when the prompts
  differ, reuse when they are the same, and a running attempt keeping its runner.
- Configuration finalization: the specification keys and their refusals.

**Slices**

1. **Specification split.** The per-stage specification in profile configuration, its startup
   refusals, and the composed prompt passed to docinfer. Defaults are unchanged (behavior 3), so
   ListProfiles shows today's prompts.
2. **Override store and API.**
   - The schema migration, with a partial unique index on the active pair and a unique index on
     (profile, stage, name).
   - The prompts domain service and routes: Create, Update, Delete, Activate, Deactivate, Get,
     and the paged List, with their problems.
   - The `client` types and methods.
   - Demonstrated through the client: create, rename, move, activate, delete.
3. **GetCurrentPrompt.** The Query and its client method. Demonstrated: the default before
   activation, the override after it, and the default again after Deactivate.
4. **Resolution at attempt start.**
   - On-demand rebuilds of pipelines and runners from the stored models and the shared
     dispatcher.
   - The worker's resolution transaction, with the used mark, and ListProfiles' read.
   - The 409 `prompt-override-used` guard on Update and Delete.
   - The integration proof: activate an override, submit, see it in `started`, and find Update
     refused.
5. **Release preparation.**
   - The `client` changelog entry for v0.3.0, including the docproc v0.11.0 requirement.
   - The configuration documentation for the specification keys.
   - The capability map marking prompt overrides built.

**Out of scope**

- An override library shared with Mikoshi, and Mikoshi's `agent-prompt` and `admin-overlay`.
- Overrides of the extraction prompt or of sampling, and per-request prompts.
- Any docinfer change.
- Auth on Bunrei's API.
- Retention or sweeping of overrides.
- The parts, outputs, and batches events, which belong to `event-stream`.

**Door**

The `client/v0.3.0` tag is one-way: its types, methods, and problem URNs reach Mikoshi. The schema
migration stores rows that a down-migration would discard. Everything else is two-way.

**Release**

- capstone-bunrei: `client/v0.3.0`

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
  follow are built; the rest move to `event-stream`.
- docproc · `context/bunrei.md`: drop "is planned". "The profile": the vision prompt and sampling;
  its prompts are defaults a runtime override replaces; "the extraction spec" becomes three optional
  extracts. "A job" and the last request: the work queue extends a running delivery (v0.5.0);
  `docinfer.Options.Final` comes from `messaging.Worker.Final`. "Fencing": `Journal.Follow`. "A dead
  last delivery" closes: the queue dead-letters past `MaxDeliver` without running the handler;
  Bunrei's dead-letter worker appends `failed` from `bunrei.work.dead` and parks its own on
  `bunrei.work.dead.parked`, both on BUNREI_WORK (stores diagram). "Requests to go-messaging":
  v0.4.0's `messaging.Journal` meets "A publish on a subject the caller names" with a guarded append
  and bounded read. "State and subjects": keys `content/ab/<sha256>` and `input/ab/<sha256>`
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
  lack `causationid`. `protocol.md`: `api`'s 409s, problem URNs, base64 Submit, and upload's
  problems; `profiles`' 422 `unknown-profile`; `client/v0.2.0`, then `client/v0.3.0`, whose
  prompt-override types, Commands, Queries, and problems Bunrei's `client/CHANGELOG.md` lists;
  "Profiles and extraction": the `prompts:` Decisions' prompt split and immutability.
- coordinator · roadmap: `state`'s summary drops "uploads"; `event-stream` takes in-order delivery
  within a group; in `capstone.data-intelligence.mikoshi.toml`, `agent-prompt` builds Mikoshi's own
  store on the `prompts:` Decisions' split and immutability, and `admin-overlay` reads each pair
  through Bunrei's GetCurrentPrompt. Backlog: picture metadata beyond EXIF (IPTC, maker notes,
  reverse geocoding); Skype conversation records (`MediaMailConversation`) as metadata text;
  docinfer's transcription cache key omitting go-ai's default instruction (sent for an empty
  prompt); a Mikoshi prompt-tuning view of Bunrei's overrides; atomic multi-event appends (JetStream
  batch publish, once nats.go supports it); a Postgres `SKIP LOCKED` provider of go-messaging's
  work-queue contract; docinfer cache retention; go-messaging's nats `Read` outliving its context
  during ordered-consumer re-creation; consuming `bunrei.work.dead.parked`; honoring the gateway's
  `RetryAfter`; go-core's `processtest.Process` exposing Kill or a PID, and a reactor group as one
  lifecycle participant; a root-level package wired as its namesake node doubling its error prefix
  (`pipelines: pipelines:`).
- architecture · `principles/tool-beside-library.md`: the `profiles:` Decision on a library with
  several hosts (docinfer's `profile`). `standards/go-elemental/principles/domain-files.md`: a role
  for a work-queue handler file (`worker.go`). New `principles/association-immutability.md`: the
  `prompts:` immutability Decision as a principle, since freezing earlier locks out corrections
  (example: Bunrei's prompt overrides).
- capstone-mikoshi · goal record: drop the sharing question; `prompts` chose Bunrei's own store.
