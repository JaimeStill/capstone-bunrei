# Service configuration

This page describes the configuration blocks Bunrei owns, except `reads`, and go-messaging's
`messaging` block. The [README](../README.md#configuration) describes the other library blocks
and how the layers combine.

## Objects, submissions, uploads, and sweep

`objects` sets the bucket prefixes that docproc's content (`content/`), each job's staged input
(`input/`), and the resumable uploads' chunks (`upload/`) are kept under, and the renew age (7
days) past which a put of an object already present writes it again. `submissions` sets the
small-document limit (`document_limit`, 4 MiB), past which a document goes through an upload
instead of Submit, and how long a Submit's idempotency record is kept (`retention`, 30 days).
`uploads` sets how long an upload, and then its completed record, lasts (`lifetime`, 24 hours), and
the most bytes one append carries (`chunk_size`, 4 MiB); the sweeper reclaims `upload/` at twice
the lifetime. `sweep` sets how often the sweeper runs each reclaimer, the budget of one pass, and
the age past which each reclaimer deletes: published outbox rows and handled inbox rows at 7 days,
docproc's index entries at 30, objects under `content/` at 67, and objects under `input/` at 30.
Startup refuses a content or input age at or below the renew age, since an object still in use is
rewritten only once it is older than that.

## Gateway

`gateway` configures how Bunrei reaches Torii, ai-hosting's model gateway, over Chat
Completions. Its HTTPS certificate comes from the lab's own CA, which the host or container running
Bunrei must trust:

- `aliases` maps each alias a profile names as an endpoint or tokenizer to its base URL;
  `config.json` names `vision`, `audio`, `agent`, and `embedding`, each under
  `https://agentgateway.lab.internal/`. `BUNREI_GATEWAY_ALIASES_<ALIAS>` overrides an alias a file names.
- `response_header_timeout` (600s) is how long the transport waits for each reply's header; 0
  waits as long as the reply takes (`BUNREI_GATEWAY_RESPONSE_HEADER_TIMEOUT`).
- `retry` is go-ai's retry policy for a request the gateway may answer later: `max_attempts` (3),
  `base_delay` (500ms), and `max_delay` (30s), overridden by `BUNREI_GATEWAY_RETRY_MAX_ATTEMPTS`,
  `BUNREI_GATEWAY_RETRY_BASE_DELAY`, and `BUNREI_GATEWAY_RETRY_MAX_DELAY`.

The bearer token of every request, Bunrei's consumer key, is read only from `AI_GATEWAY_TOKEN`,
never from a file; [Secrets](secrets.md) covers where it comes from.

## Bounds

`bounds` caps how many model requests of each capability the replica keeps in flight, across
every profile's pipeline: `vision` (4), `transcription` (32), `extraction` (4), and `embeddings`
(4). Each is at least 1, and `BUNREI_BOUNDS_<KEY>` overrides it.

## Profiles

`profiles` lists the processing profiles Bunrei serves, in the order `GET /api/profiles` lists
them. A file's list replaces the one beneath it whole, and so does `BUNREI_PROFILES`, a JSON array
of profiles. Each profile has:

- `name` and `version`, which make the versioned name a request names, such as `standard@v1`;
- `transcription_mode`, the transcription client's mode, `route` (when unset) or `chat`;
- `input_types`, the embedding model's input-type conventions, `{}` declaring none;
- `settings`, docinfer's profile settings, which startup decodes and validates. The vision and
  transcription `prompt` are each stage's default instructions. `batch_bytes` caps a result batch
  in bytes, 524288 (512 KiB) in `config.json`, and is at most 786432 (768 KiB), so a batch event
  fits under NATS's 1 MB `max_payload` with room for headers;
- `specification`, an object of `vision` and `transcription` strings, each stage's specification,
  empty when unset.

A stage's prompt is its instructions, a blank line, and its specification; an empty part is left
out with its blank line, and both empty send no prompt. docinfer receives the composed prompt.
An active [prompt override](prompt-overrides.md) replaces only the instructions, and the stage's
configured specification still follows them. The vision `prompt` can't be empty, since docinfer's
validation of the settings refuses it.

`config.json`'s `standard@v1` names no specification, so it sends its vision `prompt` unchanged,
byte for byte, as the vision prompt, and sends no transcription prompt.

Startup refuses a versioned name two profiles share, a profile whose endpoint or tokenizer is not
one of the gateway's aliases, a `batch_bytes` over 786432, and a specification for a stage the
profile's settings don't run.

## Messaging

`messaging` is go-messaging's block. `source` is the CloudEvents source of every event Bunrei
records and enqueues, `bunrei` for every replica, overridden by `BUNREI_MESSAGING_SOURCE`; startup
refuses it unset. `relay_poll` (250ms) and `relay_timeout` (10s) configure the outbox relay,
overridden by `BUNREI_MESSAGING_RELAY_POLL` and `BUNREI_MESSAGING_RELAY_TIMEOUT`.

## Docproc

`docproc` holds docproc's run settings, one flat object of docproc's `settings` package's keys,
which docproc's own documentation describes: the tools' memory (`tool_memory`), the unit and stream
timeouts, each dispatch's caps (`max_parts`, `max_bytes`, `max_depth`), the bomb rule, the PDF,
video, and ImageMagick bounds, and the claim release. `config.json` starts from cmd/docproc's
values: 2 GiB of tool memory, a 10m unit timeout and a 2m stream idle, 100,000 parts, 32 GiB, and
depth 16 per dispatch, the bomb rule at 1000 × 1 GiB, 100,000 archive entries, a 10s claim
release, the PDF text layer read, 64M pixels a page, 2048-pixel video frames, and ImageMagick's
256M pixels, 1 GiB of memory, 2 GiB of map, and 8 GiB of disk.

Bunrei runs every tool through docproc's exec runner, soffice included, never in a container.
The `soffice_memory` key bounds soffice's memory in whole bytes, and `tool_memory` bounds every
other tool's; zero sets no bound. `config.json` sets `soffice_memory` to 8 GiB, because soffice
fails under a 4 GiB bound.

Each layer's block merges onto the one beneath it key by key, so an overlay or secrets file sets
only the keys it changes, and a key set to `null` is unset. `BUNREI_DOCPROC_<KEY>`, the key
upper-cased, overrides each key: its value is read as JSON, or as a JSON string when it isn't
JSON, so `BUNREI_DOCPROC_MAX_PARTS=5000` sets a number and `BUNREI_DOCPROC_UNIT_TIMEOUT=10m` the
string `"10m"`. Startup decodes the result with docproc's `settings.Decode` and refuses a value
it refuses, naming the key, or the variable when the value came from one; startup also refuses a
variable that names no key. Every key is required except `soffice_memory`, which takes
`tool_memory`'s value when omitted, and `concurrency`, `pdf_dpi`, `audio_limit`, and
`output_writes`, which take docproc's defaults (1, 150 DPI, 30s, and 1). Startup refuses 0 for
`concurrency`, `pdf_dpi`, or `output_writes`.

## Jobs

`jobs` sets how a replica runs jobs, each key overridden by `BUNREI_JOBS_<KEY>`:

- `workers` is how many jobs the replica runs at once: by default half of `GOMAXPROCS`, at least
  1. A set value must be at least 1.
- `checkpoint_every` (100) is how many messages pass between a job's checkpoints.
- `work_dir` is the directory docproc's dispatches work under. It is required and has no default;
  startup refuses it unset or missing, and empties its contents, never the directory itself,
  before it builds the dispatcher. `config.local.json` names `tmp/work`, which `mise run serve`
  creates, and each integration test instance names its own temporary directory.
- `exclude` lists docproc routes the replica builds no stage for, empty by default; startup
  refuses a name that isn't one of docproc's routes. `BUNREI_JOBS_EXCLUDE` separates them with
  commas. Every route not excluded is required: startup refuses to run while the host lacks a
  route's tools, naming each such route with the reason its stage row gives. Every route but
  `text` needs a tool. `config.local.json` excludes `office` and `onenote`, whose tools mise
  doesn't install.
- `index_lease` (2m) and `index_flush` (256) are docproc's PostgreSQL index's claim lease and how
  many log items a claim buffers before it writes them.
- `work_worker` sets the work queue's worker group: `max_deliver` (5), the attempts on one job;
  `ack_wait` (30s), how long a delivery lasts with no successful extension; and `backoff` (30s,
  2m, 10m), the wait after each failed attempt, the last repeated. The group dead-letters a job
  onto the `nats_queue` block's `dead_letter` subject.
- `dead_letter_worker` sets the dead-letter worker group, which takes that subject:
  `max_deliver` (10), `ack_wait` (30s), and `backoff` (10s, 1m). The group parks its own dead
  letters on the same subject plus `.parked`.

`BUNREI_JOBS_WORK_WORKER_<KEY>` and `BUNREI_JOBS_DEAD_LETTER_WORKER_<KEY>` override the two
groups' keys, a backoff's durations separated by commas. Each replica runs `workers` members of
the work worker group and one member of the dead-letter worker group. Startup refuses an
`ack_wait` of 1m59.75s or more, past the work queue's deduplication window less its
acknowledgement margin.

### Sizing `work_dir`

The deployment mounts the volume at `work_dir`; the [service image](image.md#the-work-volume)
declares it, and the deployment sizes it. It needs at least `workers` × docproc's `max_bytes`,
since every job may hold a whole dispatch's parts at once, plus the tools' scratch space, such as
ImageMagick's `magick_disk`. Mount a volume without a quota like /tmp's, which a dispatch would
outgrow. Each replica on a host needs its own `work_dir`. Point `TMPDIR` at it too, as the image
does, so the tools' scratch lands on the sized volume and startup's emptying of `work_dir`
reclaims the scratch a killed replica left.
