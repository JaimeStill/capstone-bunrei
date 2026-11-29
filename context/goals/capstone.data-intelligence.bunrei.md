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
15. [x] event-stream
16. [x] tool-packaging
17. [ ] foundation-notes

## Task brief · tool-packaging

**Problem**

Bunrei has no image, so a replica runs only on a host with docproc's tools installed. docproc runs
soffice only in a docker container, so an image without the host's socket has no office route
(docx included) and no vision-converted route. Startup requires no route, so a missing tool shows
up only as unprocessed parts in each job. Checkpoint resume is proven only at the unit tier,
because the integration tier lacks docproc-mail. Showcase `services` waits on this image.

**Behaviors**

1. **docproc can run soffice through the exec runner.**
   - A `stages.Options` setting makes `Build` look soffice up on PATH and run it through the exec
     runner, under the same bounds as every other exec-run tool. Docker is never looked up for it.
   - Unset, soffice runs in `picture.LibreOfficeImage` as today; cmd/docproc is unchanged.
   - The stage rows name soffice's path as its source.
   - docproc's README describes the setting, and corrects the claim that `stages.Build` runs
     ffmpeg/ffprobe in `audio.FFmpegImage` (it runs them only through the exec runner).
   - docproc v0.12.0 releases it, with a changelog entry.
2. **Bunrei runs every tool through the exec runner**, soffice included, on docproc v0.12.0.
3. **Startup requires every route not in `jobs.exclude`.**
   - Startup refuses when a route has no processor, naming each missing route with its stage
     row's reason.
   - An excluded route may be absent.
4. **Bunrei's image holds every tool docproc's routes need.**
   - It builds on `debian:13.8-slim` (glibc 2.41).
   - Debian packages: poppler-utils, ImageMagick 7.1, Ghostscript, qpdf, and util-linux's
     `prlimit`. LibreOffice 26.8.3 comes from trixie-backports, which is used for nothing else.
   - ffmpeg and ffprobe come from `COPY --from=mwader/static-ffmpeg:9.1`, and 7zz from 7-Zip's
     26.06 release tarball.
   - docproc-ooxml, docproc-mail, and docproc-onenote are fetched by their `tools/<format>/v*`
     tags, never latest, each verified against its release's SHA256SUMS.
   - The image builds for the target architecture, amd64 or arm64.
   - Every tool meets docproc's stated minimum.
5. **The image runs as a fixed non-root user**, and the tools run as that user.
   - The image carries the base configuration and no secrets.
   - A deployment supplies the database password, the storage key, and `AI_GATEWAY_TOKEN` through
     the environment.
6. **One volume per replica.**
   - The image declares it and sets both `TMPDIR` and `jobs.work_dir` to it.
   - Startup empties `work_dir`, which also reclaims a killed replica's tool scratch.
7. **Every image pin is under currency.**
   - Bunrei's currency reports each trailing `FROM` line and build-argument pin of the service
     Dockerfile: the base, the builder, the static ffmpeg image, 7zz, and each docproc-* tool tag.
   - Bunrei's upgrade moves each of them.
8. **docproc-mail is a pinned tool of Bunrei's**, by the `tools/mail/v` tag prefix, so the check and
   the integration tier have it on PATH.
9. **A killed replica's mail-store job resumes from its checkpoint.** When a job on an mbox is
   killed after a checkpoint, another replica finishes it from that checkpoint, and the messages
   before the checkpoint aren't dispatched again.
10. **The image tier proves the image.**
    - It starts the image against the compose stack with a stand-in gateway.
    - Every route is wired at startup, and one input per route reaches `completed`.
    - soffice converts under the 2 GiB `RLIMIT_AS`, and Debian's ImageMagick reads the picture
      formats docproc converts.
    - CI runs the tier on push to main and on demand.
11. **The documentation covers running the image.**
    - Its volume and how to size it, its environment, and its secrets.
    - Sizing a replica's memory from docproc's limits and peak measurements.
    - The startup refusal.
    - The capability map marks the tool image as built.

**Test seams**

- docproc unit: `stages.Build` with the setting, through a recording lookup. soffice is looked up
  on PATH and docker never is; with the setting unset, the container is kept.
- docproc integration: one real soffice conversion through the exec runner.
- Bunrei unit: startup over a fake stage builder. A missing route that isn't excluded is refused
  with its reason, and an excluded one is allowed.
- Bunrei integration: the killed-replica mbox job, observed on the job's subject and in the
  gateway's requests.
- Bunrei image tier: the startup log, and one job per route through the API.
- Bunrei currency, run against a Dockerfile pin set that trails its latest versions.

**Slices**

1. **docproc: soffice through the exec runner.** The setting and its tests, the README (the setting
   and the corrected ffmpeg sentence), and the v0.12.0 changelog entry.
2. **Bunrei: exec-run soffice and required routes.** Bunrei builds against docproc's branch through
   a temporary replace until v0.12.0 is tagged. The harness excludes the routes its host lacks.
3. **docproc-mail and checkpoint resume.** The mise pin and the killed-replica mbox test; the
   harness stops excluding the mail route.
4. **The image.** The Dockerfile for behaviors 4–6, and currency and upgrade reading its pins.
   Demonstrated by a build whose startup wires every route.
5. **The image tier.** `mise run image`, one input per route, and its CI job. A soffice failure at
   2 GiB stops the slice and escalates.
6. **Documentation**, for behavior 11.

**Out of scope**

- Publishing the image (registry, service tag, multi-arch push), which goes to the backlog.
- A musl docproc-ooxml, and any base other than Debian 13 slim.
- A cmd/docproc variable for the soffice setting.
- The docker runner and mounting the host's socket.
- Replica count and orchestration, which belong to showcase `services`.
- Re-measuring tool peaks beyond soffice's 2 GiB proof.
- Mikoshi's image.

**Door**

docproc's `v0.12.0` tag is one-way: it reaches the module proxy and every module that requires
docproc. Everything else is two-way. The image is built, not published; the refusal loosens
through `jobs.exclude`; and nothing changes a schema.

**Release**

- docproc: `v0.12.0`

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
- event-stream: each profile keeps its docinfer `batch_bytes`, and startup refuses a value over
  768 KiB. Rejected: one value shared by all profiles.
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
