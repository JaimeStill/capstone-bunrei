# goal · capstone.data-intelligence.bunrei

- **State:** building
- **Task:** profiles
- **Branch:** profiles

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
10. [ ] profiles
11. [ ] messaging-follow
12. [ ] jobs
13. [ ] prompts
14. [ ] event-stream
15. [ ] tool-packaging
16. [ ] foundation-notes

## Task brief · profiles

**Problem**

Bunrei takes jobs but can't run any. No processing profile exists, so nothing builds a docinfer
pipeline, ListProfiles answers 404, and Submit accepts any profile name. Bunrei also has no
gateway key. docinfer's settings and pipeline assembly live inside cmd/docinfer, where no other
host can reach them. `jobs` needs the pipelines first.

**Behaviors**
1. docinfer exports a `profile` package. It holds each capability's settings as JSON (vision,
   transcription, extraction with `window_runes`, embeddings with its chunker, plus pending, batch
   bytes, embed batch, and words per second) and validates them under docinfer's no-defaults rule.
2. The package resolves each capability's served model from its client's model listing (the
   entry's `root`), else from `served_model`. It refuses a listing that disagrees with
   `served_model`, and a capability that has neither, naming the capability, the endpoint, and the
   model.
3. The package builds a `docinfer.Pipeline` from the settings, the host's clients for each
   capability and the tokenizer, a `Bounds` the host passes in, and a cache. Each host keeps its
   own transport, environment, and reports.
4. cmd/docinfer builds through the package. Its configuration keys, `layer_words` among them, and
   its environment, manifests, and reports are unchanged. It gains an `extraction` block, and a run
   option that names an extract (name, prompt, schema) to run.
5. Bunrei's configuration holds a gateway section (Torii's base URL for each alias, its response
   header timeout, and the token from `AI_GATEWAY_TOKEN`), per-replica bounds (vision 4,
   transcription 32, extraction 4, embeddings 4), and named, versioned profiles, each one set of the
   package's settings. The starting profile follows docinfer's acceptance: Gemma 4's card sampling,
   `max_pixels` 2,580,480, `layer_words` 100, chat transcription at temperature 0 with `max_tokens`
   512, e5's input types, 8,192 chunk runes, and `window_runes` 100,000.
6. At startup Bunrei resolves every profile's served models and builds one pipeline per profile.
   All share one `Bounds` and docinfer's PostgreSQL cache. A profile that can't resolve fails the
   start, naming the profile and capability.
7. ListProfiles at `GET /api/profiles` returns a bare JSON array of `client.Profile`: each name with
   its pipeline's resolved docinfer `Profile`, in configuration order.
8. Submit and CompleteUpload refuse a profile Bunrei doesn't serve with a 422
   `urn:standards-lab:bunrei:problem:unknown-profile`, before anything is staged or appended. They
   refuse the same way any extract (Extract, Document, or Timeline) on a profile that has no
   extraction model.
9. The `client` module exports `ProblemUnknownProfile` and `ErrUnknownProfile`;
   `Client.ListProfiles` returns the served profiles. Released as `client/v0.2.0`.
10. Bunrei holds its gateway key in an age-encrypted fnox file with one age provider (recipients
    `laptop` and `backup`), wired through mise. Its check runs a secrets lint that refuses an
    undescribed secret, a plaintext value, a tracked age key, and an unignored local override.
11. Torii admits Bunrei's bulk key: the key-list entry `bunrei`, class `bulk`, is in ai-hosting's
    key list, and gb10-2 has rendered it. A live test, gated on the token, resolves the starting
    profile against Torii and embeds one text under the key.

**Test seams**
- The `profile` package's API, against go-ai's `aitest` servers.
- cmd/docinfer's existing integration tier.
- Bunrei's HTTP API through `client.Client`, with `aitest` standing in for Torii.
- The live tier, gated on `AI_GATEWAY_TOKEN`.

**Slices**
1. **Upgrade docinfer**: go-ai v0.6.0 in the base, cmd/docinfer, and acceptance modules, go-core
   v0.14.0 in cmd/docinfer; done when docinfer's currency exits 0 and its check passes.
   (ai-hosting reports only a held item; capstone-bunrei is current.)
2. **docinfer's `profile` package** (behaviors 1–3), with v0.7.0's changelog entry.
3. **cmd/docinfer on the package** (behavior 4), with its next changelog entry.
4. **Bunrei's profiles** (behaviors 5–6), on docinfer v0.7.0 and go-ai v0.6.0 through a transient
   `replace` removed once v0.7.0 is tagged, before Bunrei merges.
5. **ListProfiles and the refusals** (behaviors 7–8), through the client.
6. **The client module's release readiness** (behavior 9).
7. **Secrets** (behavior 10), with the README's configuration.
8. **The key** (behavior 11): the session runs `hosting key issue bunrei bulk` on Bunrei's
   repository, commits Bunrei's fnox file and ai-hosting's key list on the `profiles` branches;
   once ai-hosting merges, it renders on gb10-2 over ssh in its own call, then runs the live test.

**Out of scope**

Running jobs (workers, dispatch, checkpoint, dead letters, fencing, working directory: `jobs`);
following a subject (`messaging-follow`); prompt overrides (`prompts`); stage, inference, and
batch events (`event-stream`); renaming `layer_words`; any change to docproc, go-messaging, or
Torii's routes and classes; tool packaging.

**Door**

One-way for the tags, which reach consumers outside the repositories, and in practice for the key:
its ciphertext enters Bunrei's public history and the render admits it on the live gateway
(withdrawn by `hosting key revoke bunrei` and another render). Everything else is two-way.

**Release**
- docinfer: `v0.7.0`, then, on its `profiles-require` branch, `postgres/v0.1.5` and
  `cmd/docinfer/v0.5.0`.
- capstone-bunrei: `client/v0.2.0`. The service itself is not tagged.
- ai-hosting: no tag.

## Progress

slices 0/8 committed · standards — · spec — · editor —

## Decisions

- capstone: contracts (`chunks`, `protocol`, `events`) are designed in `.foundation` at capstone-data-intelligence; Bunrei and Mikoshi build against them, and a task that reads one opens its summary with "Waits on".
- capstone: items join contexts by reference and a context covers its descendants; chunks and embeddings stay keyed by content and carry no context.
- metadata-text: Skype conversation records are not rendered (backlog).
- text-layer: a page's text layer stands in for its vision text when it holds at least the
  threshold's words, a word being a run of letters or digits. A page with no layer always goes
  to vision. 100 is a starting value, to be tuned from the live run's measurements of thin
  pages skipped and vision words lost. Rejected OCRmyPDF's any-text rule, which skips every thin
  page, and bitmap coverage, which needs a Python layout pass or a new docproc adapter.
- text-layer: Bunrei's profile carries the threshold, set at `jobs`.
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
  `jobs` builds pipelines from configured prompts only. Whether Bunrei and Mikoshi share an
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
- state: go-messaging unchanged; in-order delivery within a group goes to `event-stream`;
  following one job's subject for fencing goes to `jobs` (or polling `Read`).
- document-extraction: docinfer's `Options` carries `Document` and `Timeline` as optional
  `*Extract`s beside the per-source `Extract`, each with its own prompt and schema; Bunrei's
  Submit, CompleteUpload, and `queued` carry all three (`api`). Rejected a scope setting on one
  Extract.
- document-extraction: a text past `Extraction.WindowRunes` is windowed by `chunk.Splitter` and
  combined by repeated calls with the same Extract under a fixed combine instruction, every call
  cached by its own input's SHA-256. A rune bound, since the gateway can't tokenize for `agent`.
  No default; Bunrei's profile sets it at `jobs`. Rejected Athena's 10,000-character truncation,
  marking long texts incomplete, and langchaingo's map-reduce chain.
- document-extraction: `job` yields no checkpoint while `Document` is set; Bunrei's `jobs` resumes
  such a job from the start. Rejected carrying text SHA-256s in `Checkpoint`.
- api: Submit and CompleteUpload enqueue each job on BUNREI_WORK; `jobs` only consumes it.
- api: CancelJob cancels only a `queued` job; `jobs`' fencing ends a started one.
- api: ListProfiles is `GET /api/profiles`, a bare JSON array of `client.Profile`; `jobs` serves it.
- api: the unknown-profile refusal is `jobs`'.
- api: Bunrei's own Commands and Queries refuse with `client`'s
  `urn:standards-lab:bunrei:problem:<name>` types; the upload protocol keeps go-web-sdk's and the
  draft's types, and an unmatched route keeps `about:blank`.
- profiles: a library that serves several hosts exports its settings and their assembly; each host
  keeps its own transport, environment, and reports. docinfer's `profile` package (v0.7.0) builds
  pipelines for cmd/docinfer and Bunrei. Rejected: Bunrei's own copy of cmd/docinfer's config.
- profiles: one `docinfer.Pipeline` per profile, one shared `Bounds` per replica (vision 4,
  transcription 32, extraction 4, embeddings 4): the bulk key's in-flight cap ai-hosting leaves to
  Bunrei.
- profiles: served models resolve at startup from the listing's `root`, else `served_model`; a
  profile that resolves neither fails the start.
- profiles: `layer_words` keeps its name everywhere (100); `window_runes` is 100,000.
- profiles: an unknown profile, and any extract on a profile with no extraction model, is a 422
  `unknown-profile` at Submit and CompleteUpload (`client/v0.2.0`).
- profiles: Bunrei's gateway key is consumer `bunrei`, class `bulk`, as `AI_GATEWAY_TOKEN`.
- jobs: fencing follows the job's subject through go-messaging's `Journal.Follow`, a headers-only
  ordered consumer on nats, built by `messaging-follow`. Rejected: polling `Read`, a KV watch, a
  core NATS subscription, cancellation on the queue's delivery context.
- jobs: appends only `started`, `checkpoint`, `attempt.failed`, `completed`, `failed`, and
  `cancelled`; `event-stream` appends the rest; until then `completed` counts no batches.
- jobs: `workers` defaults to max(1, GOMAXPROCS/2) with an override; memory (2 GiB per tool) and
  disk (`dispatch.Limits.Bytes` per job) are the operator's sizing.

## Pending edits

- coordinator · `docs/data-intelligence.md`, "Tool packaging": the image holds poppler-utils 22.02
  or later, whose pdfinfo docproc v0.10.0's document stage requires beside pdftotext and pdfdetach,
  and ImageMagick 7.1 or later, whose magick its vision stage requires, as the picture and
  office stages do. "Open items": `metadata` resolved by docproc v0.10.0; `text-layer` resolved;
  a OneNote picture is an image and uses vision.
- capstone-data-intelligence · `context/chunks.md`, "Fields" and "Source occurrence": a source's
  text SHA-256 is its `sha256` when present, else its `output`'s; a metadata source may carry the
  record output it renders, whose `sha256` is the record's, not the text's; links move to docinfer
  v0.4.0 and docproc v0.10.0. It reaches `.mikoshi`'s `ingest`, `contexts`, and `lineage`.
- coordinator · `docs/data-intelligence.md`, "Text layer and vision": cite docs-corpus v0.2.0, not
  the retired ~/docs pool. `text-layer`: resolved by docinfer v0.5.0's layer-word skip at 100
  words; correct the claim that two-column layers interleave their columns: the
  finding shows pdftotext reads column by column, and the misses are words split across columns.
  `vision`: resolved by keeping the starting vision prompt and card sampling, since over
  docs-corpus v0.2.0 only 2 of 1,234 pages with at least 100 layer words come back described, both
  one unreadable table (docinfer's `docs/acceptance.md`, "Described pages").
- coordinator · `docs/data-intelligence.md`, "docinfer's configuration": add the vision
  layer-word threshold, cmd/docinfer's `vision.layer_words`, starting at 100, to be tuned from
  the thresholds docinfer's `docs/acceptance.md` measures ("The layer-word threshold"), and
  `Extraction.WindowRunes`, 100,000 in Bunrei; hosts build through docinfer's `profile` package.
- docs-corpus · `docs/baseline.md`, "v0.2.0": add the runs `docproc-v0.10.0/` (binaries
  `bin-v0.10.0/`) and `docinfer/text-layer/`; link docinfer's
  `docs/acceptance.md#docs-corpus-v020-with-the-text-layer-skip`.
- coordinator · `context/messaging.md`: "Open", "A stream-backed root": drop "(planned)";
  go-messaging builds the append and subject read as `messaging.Journal` (v0.4.0, nats/v0.4.0)
  and the work-queue package as `messaging.Queue` (v0.5.0, nats/v0.5.0); Bunrei's job root
  appends and reads through `messaging.Journal`, and its workers on the queue are `jobs`'. Retire
  "A dead-letter stream, deferred until a consumer needs replay": the queue dead-letters onto a
  subject on its own stream, and replay stays unbuilt. Add to "Open": a
  replicated stream deduplicates an append before checking its expected sequence, so a stale
  repeat within the window returns the original's sequence, not `ErrConflict`. "Decisions": a
  work-queue worker runs through `messaging.Runtime.Work`, since go-core's reactor detaches a
  handler from its source's cancellation; go-core is unchanged. "Assumptions", the outbox bullet:
  Bunrei appends a job's events through `messaging.Journal`.
- coordinator · `docs/messaging.md`, "A stream-backed root": drop "Planned."; go-messaging builds
  the append as `messaging.Journal` (its `docs/usage.md`, "Appending to a stream-backed root") and
  the work-queue package as `messaging.Queue` (its `docs/usage.md`, "The work queue"). "The
  capability ledger": add a row, a work queue of durable jobs with extension, a retry limit,
  backoff, and dead letters, classed Standard as `messaging.Queue`, apart from `Broker`.
- docproc · `context/bunrei.md`: "The profile": the vision prompt and sampling; its vision and
  transcription prompts are defaults a runtime override replaces; "the extraction spec" becomes
  three optional extracts. "A job": the work queue extends a running delivery; "Fencing" follows
  through `Journal.Follow`; `docinfer.Options.Final` comes from `messaging.Worker.Final`. "A dead
  last delivery": closed; the queue dead-letters past `MaxDeliver` without running the handler,
  and Bunrei appends `failed` from the dead-letter subject, which BUNREI_WORK holds (the stores
  diagram). "Requests to go-messaging": v0.4.0's `messaging.Journal` meets "A publish on a subject
  the caller names" with a guarded append and a bounded read; v0.5.0's queue extends a running
  delivery itself.
- coordinator · roadmap: `state` summary drops "uploads"; `event-stream` takes in-order delivery
  within a group; `jobs` takes emptying docproc's working directory at startup and cancelling a
  started job, and drops the enqueue.
- capstone-data-intelligence · `context/protocol.md` "Ownership" and "The client module";
  `context/events.md` "Ownership": `state` creates `client` with the job types; `api` completes and
  releases it. `client` requires docinfer v0.6.0 and docproc v0.10.0, and its `Version`, `1`, is
  the wire version `urn:standards-lab:bunrei:client:1` names. Its and `upload.md`'s "Ownership":
  Bunrei's upload store keeps PostgreSQL rows over blob chunk objects.
- docproc · `context/bunrei.md` "State and subjects": keys are `content/ab/<sha256>` and
  `input/ab/<sha256>`, as docproc/storage lays them out, and an upload's chunks
  `upload/<upload>/<offset>/<append id>`; PostgreSQL holds Bunrei's upload and submission tables;
  no BUNREI_UPLOADS; the retentions in the next edit; Bunrei's
  sweep replaces "The host sweeps content by age"; drop "The names and retentions are the `state`
  task's".
- coordinator · `docs/data-intelligence.md`: "Open items": drop `state`'s question; go-messaging
  v0.5.0's queue dead-letters a job whose last delivery died. "Bunrei", detail "State": BUNREI_JOBS
  keeps 30 days, BUNREI_WORK no max age; `content/` 67 days (renewed after 7), `input/` 30,
  `upload/` twice the 24-hour upload lifetime; docproc's index 30, outbox and inbox 7; a sweep
  reactor deletes past each age, reclaiming blobs by prefix, not by a lifecycle rule; no
  BUNREI_UPLOADS. "API": routes under `/api`; the upload store keeps PostgreSQL rows over blob chunk
  objects; `client` is released by tag from `client/v0.1.0`. "Models and stages": Bunrei's
  configured vision and transcription prompts are defaults; an active runtime override replaces
  each, per profile and stage. "Tool packaging": a deployment supplies the database password and
  storage key as secrets (Bunrei's README, "Configuration").
- coordinator · `context/data-intelligence.md` go-messaging asks: append, work queue built
  (v0.4.0, v0.5.0); remaining asks move to `event-stream` and `jobs`.
- capstone-data-intelligence · `context/protocol.md`, `events.md`, `athena.md`: docinfer v0.6.0
  builds both scopes as `Options.Document` and `Options.Timeline`; Submit, CompleteUpload, and
  `queued` carry all three extracts under the 256 KiB cap; `inference` carries `scope`.
  `protocol.md`: `api`'s 409s, problem URNs, base64 Submit, upload's problems; `profiles`' 422
  `unknown-profile` and `client/v0.2.0`.
- coordinator · roadmap backlog entries: picture metadata beyond EXIF (IPTC, maker notes, reverse
  geocoding); rendering Skype conversation records (`MediaMailConversation`: topic, start, end,
  missed) as metadata text; go-ai's default transcription instruction (sent when docinfer's
  prompt is empty) absent from docinfer's transcription cache key; a Mikoshi prompt-tuning view
  over Bunrei's prompt override Queries and Commands; appending several events atomically
  (JetStream atomic batch publish, once nats.go supports it); a Postgres `SKIP LOCKED`
  provider of go-messaging's work-queue contract; docinfer cache retention.
- architecture · `principles/tool-beside-library.md`: a library with several hosts exports its
  settings and their assembly; hosts keep their own transport (docinfer's `profile`).
- coordinator · `docs/data-intelligence.md`, "Distribution": Bunrei's bounds and `workers`.
