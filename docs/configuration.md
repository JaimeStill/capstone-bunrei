# Service configuration

This page describes the configuration blocks Bunrei owns, except `reads`. The
[README](../README.md#configuration) describes the library blocks and how the layers combine.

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

`gateway` configures how Bunrei reaches Torii, the model gateway ai-hosting runs on gb10-2, over
Chat Completions:

- `aliases` maps each alias a profile names as an endpoint or tokenizer to its base URL;
  `config.json` names `vision`, `audio`, `agent`, and `embedding`, each under
  `http://gb10-2:3000/`. `BUNREI_GATEWAY_ALIASES_<ALIAS>` overrides an alias a file names.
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
- `settings`, docinfer's profile settings, which startup decodes and validates.

Startup refuses a versioned name two profiles share, and a profile whose endpoint or tokenizer is
not one of the gateway's aliases.
