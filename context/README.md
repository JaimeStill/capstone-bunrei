# capstone-bunrei context

Bunrei (分霊, a kami's spirit divided so it can live in a new shrine while the original stays
whole) is capstone.data-intelligence's processing service. It never knows its caller: it turns
files and records into metadata, extracted text, inferences, chunks, and embeddings with docproc,
docinfer, and go-ai through Torii, and emits them as ordered events closed by a manifest, leaving
the source untouched.

It is generated from go-web-sdk-template. Its goal, `capstone.data-intelligence.bunrei`, lives in the coordinator's
roadmap, and its record is [`goals/capstone.data-intelligence.bunrei.md`](goals/capstone.data-intelligence.bunrei.md). The capstone's
architecture and scope are `standards-lab/context/data-intelligence.md`, and its design detail
`standards-lab/docs/data-intelligence.md`.

## Capability map

- **Protocol and client module** (built): the nested [`client`](../client/doc.go) module holds the job's types, the Queries and Commands, and the `Client` that calls Bunrei's API, released by `client/v*` tag with its own [changelog](../client/CHANGELOG.md).
- **Submit and idempotency** (built): the [`domain/submissions`](../domain/submissions/doc.go) package stages a document, appends `queued`, and enqueues the job, once per caller ID or completed upload.
- **Chunked upload** (built): the [`domain/uploads`](../domain/uploads/doc.go) package is go-web-sdk's resumable upload store over PostgreSQL rows and blob chunk objects, mounted at `/api/uploads`.
- **Outputs** (built): the [`domain/outputs`](../domain/outputs/doc.go) package streams an output's content from docproc's content store by its SHA-256.
- **Job root** (built): the [`domain/jobs`](../domain/jobs/doc.go) package loads a job by folding the events on its `bunrei.job.<job>` subject and appends the next event under the subject's expected last sequence; it serves GetJob and CancelJob.
- **Stores and retention** (built): PostgreSQL holds docproc's index, docinfer's cache, go-messaging's outbox and inbox, and the tables of Bunrei's own [`schema`](../schema/doc.go) package, migrated at startup by the schema node; S3 blob storage holds docproc's content under `content/`, each job's staged input under `input/`, and upload chunks under `upload/`; JetStream holds the BUNREI_JOBS and BUNREI_WORK streams; the sweeper reactor deletes rows and objects past their configured ages, through the [`expiry`](../expiry/doc.go) package for blobs; the composition root's [package documentation](../internal/app/doc.go) describes each.
- **Jobs and work queue** (built): the [`domain/jobs`](../domain/jobs/doc.go) package's worker runs each job from the BUNREI_WORK stream through docproc's dispatch and the profile's docinfer pipeline, checkpoints it and resumes it after a redelivery, and stops it when the job's subject records a cancellation or a newer attempt; its dead-letter handler appends `failed` to each job the work queue dead-letters. Each replica runs the `jobs` block's `workers` work workers and one dead-letter worker as reactors, which the composition root's [package documentation](../internal/app/doc.go) describes.
- **Processing profiles** (built): the root-level [`pipelines`](../pipelines/doc.go) package builds one docinfer pipeline per configured profile at startup through docinfer's `profile` package, and the [`domain/profiles`](../domain/profiles/doc.go) package serves ListProfiles and refuses a profile Bunrei doesn't serve; [Service configuration](../docs/configuration.md) describes the `gateway`, `bounds`, and `profiles` blocks.
- **Secrets** (built): the age-encrypted `fnox.toml` holds Bunrei's model gateway key, which `serve` and the live tier receive as `AI_GATEWAY_TOKEN`, and the check's secrets lint guards the file; [Secrets](../docs/secrets.md) describes both.
- **Prompt overrides** (built): the [`domain/prompts`](../domain/prompts/doc.go) package stores overrides of a profile's default vision or transcription instructions in PostgreSQL, at most one active per profile and stage, serves their Commands and Queries under `/api/prompt-overrides` and GetCurrentPrompt under `/api/profiles/{profile}/prompts/{stage}`, and refuses changing an override once an attempt has used it; each attempt resolves its prompts at its start through the [`runners`](../runners/doc.go) package's Resolver; [Prompt overrides](../docs/prompt-overrides.md) describes the API.
- **Event and result-batch stream** (built): the [`domain/jobs`](../domain/jobs/doc.go) package's worker appends each attempt's part, output, warning, inference, and batch events, each naming its cause, and `completed`'s manifest is the [`client`](../client/doc.go) module's `Tally` over every attempt's batches; [The job's events](../docs/events.md) describes the stream.
- **Tool image** (built): the root [`Dockerfile`](../Dockerfile) builds the service image with every tool docproc's routes run, and Bunrei runs each through docproc's exec runner, soffice included; the image tier, `mise run image`, proves every route wired in the image and one input per route completing; [The service image](../docs/image.md) describes running it.
- **Metadata capture** (planned): docproc's format stages capture metadata and Bunrei parses no format; Bunrei's output events carry docproc's metadata records, `docproc/context/bunrei.md`; the `capstone.data-intelligence.bunrei` goal, `standards-lab/roadmap/capstone.data-intelligence.bunrei.toml`.
