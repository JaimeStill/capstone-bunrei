# Changelog

All notable changes to Bunrei's client module (`github.com/JaimeStill/capstone-bunrei/client`)
are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the module adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). This changelog covers this
sub-module only; the service at the repository root is not released as a module.

## [Unreleased]

## [v0.4.1] - 2026-12-11

### Changed

- The module requires docinfer v0.9.0, docproc v0.14.1, and go-web-sdk v0.22.0. None of the
  module's own types changes.

## [v0.4.0] - 2026-11-29

### Added

- The job's 13 event types, `TypeQueued` through `TypeCancelled`, each `bunrei.job.` followed by
  the type's name, and the six extension attributes of its events, `ExtCorrelation`,
  `ExtCausation`, `ExtLayer`, `ExtSequence`, `ExtBatchDigest`, and `ExtBatchChunks`.
- The values of the `layer` extension, `LayerBunrei`, `LayerDocproc`, and `LayerDocinfer`, and
  `Source`, `bunrei`, the source of every event Bunrei appends.
- `Tally`, which counts a job's batches into a `Manifest`'s `Batches`, `Chunks`, and `Digest`.
  `Add` takes each batch's digest and chunk count in sequence order, and `Manifest` returns the
  counts, so a consumer that tallies the batches it read gets the manifest that `completed`
  carries.

## [v0.3.0] - 2026-11-29

### Added

- `Stage`, the stage of a profile's pipeline whose instructions a prompt override replaces, and
  its constants `StageVision` and `StageTranscription`.
- `PromptOverride`, instructions stored at runtime that replace a profile's default instructions
  for one stage while the override is active, and `CurrentPrompt`, the prompt a profile sends for
  a stage now: its active override, if any, the effective instructions, and the specification.
- The Commands `CreatePromptOverride` and `UpdatePromptOverride`, and `ListPromptOverrides`, the
  page and filters of the ListPromptOverrides Query.
- One `Client` method per new Command and Query: `CreatePromptOverride`
  (`POST /prompt-overrides`), `UpdatePromptOverride` (`PUT /prompt-overrides/{id}`),
  `DeletePromptOverride` (`DELETE /prompt-overrides/{id}`), `ActivatePromptOverride`
  (`POST /prompt-overrides/{id}/activate`), `DeactivatePromptOverride`
  (`POST /prompt-overrides/{id}/deactivate`), `GetPromptOverride` (`GET /prompt-overrides/{id}`),
  `ListPromptOverrides` (`GET /prompt-overrides`, a page in go-web-sdk's `Page` envelope, newest
  first), and `GetCurrentPrompt` (`GET /profiles/{profile}/prompts/{stage}`).
- `ProblemPromptOverrideNotFound`, `urn:standards-lab:bunrei:problem:prompt-override-not-found`, a
  404 for a prompt override ID no override holds; `ProblemPromptOverrideUsed`,
  `urn:standards-lab:bunrei:problem:prompt-override-used`, a 409 refusing an
  `UpdatePromptOverride` or `DeletePromptOverride` of an override an attempt start has resolved;
  and `ProblemPromptOverrideNameTaken`,
  `urn:standards-lab:bunrei:problem:prompt-override-name-taken`, a 409 refusing a name another
  override of the same profile and stage holds; with their sentinels `ErrPromptOverrideNotFound`,
  `ErrPromptOverrideUsed`, and `ErrPromptOverrideNameTaken`.

### Changed

- `ProblemUnknownProfile` also refuses a `CreatePromptOverride`, `UpdatePromptOverride`,
  `ActivatePromptOverride`, or `GetCurrentPrompt` whose profile Bunrei doesn't serve, or whose
  stage that profile doesn't run.
- `ProblemInvalidRequest` also refuses a prompt override ID that is not a UUID, a prompt override
  missing its profile, name, or instructions, with a name past 255 bytes, or with a stage other than
  vision and transcription, a `ListPromptOverrides` with a malformed parameter, a filter it doesn't
  take, or a cursor it didn't issue, and a `GetCurrentPrompt` of a stage other than vision and
  transcription.
- `ProblemContentTooLarge` also refuses a prompt override's body past 1 MiB.
- The module requires docproc v0.11.0.

## [v0.2.0] - 2026-11-28

### Added

- `ProblemUnknownProfile`, `urn:standards-lab:bunrei:problem:unknown-profile`, a 422 refusing a
  `Submit` or `CompleteUpload` that names a profile Bunrei doesn't serve or asks an extract of a
  profile without extraction, and its sentinel `ErrUnknownProfile`.

### Changed

- The module requires docinfer v0.7.0.

## [v0.1.0] - 2026-11-28

### Added

- `Client`, built by `New` over the base URL the API's routes hang from, such as
  `http://bunrei:8080/api`, and the caller's `http.Client`, with one method per Command and
  Query: `Submit` (`POST /jobs`), `CompleteUpload` (`POST /uploads/{upload}/complete`),
  `CancelJob` (`POST /jobs/{id}/cancel`), `GetJob` (`GET /jobs/{id}`), `GetOutput`
  (`GET /outputs/{sha256}`, streamed), and `ListProfiles` (`GET /profiles`).
- `Client.Upload` sends a large document as a resumable upload under `/uploads`, resuming a send
  cut off partway from the offset the server holds within its `UploadOptions`, and returns the ID
  `CompleteUpload` names.
- The types: `Job`, `State` and its five states, `Manifest`, `Attempt`, `Profile`, the Commands
  `Submit` and `CompleteUpload`, the completed `Upload`, and the job's event data `Queued`,
  `Started`, `AttemptFailed`, and `Failed`, each at the wire version `Version`, `1`, which
  Bunrei's events name as `urn:standards-lab:bunrei:client:1`.
- `Problem`, the RFC 9457 refusal every method returns, its type constants under `ProblemPrefix`,
  and one sentinel per type for `errors.Is`: `ErrInvalidRequest`, `ErrContentTooLarge`,
  `ErrExtractionTooLarge`, `ErrSubmitConflict`, `ErrJobNotFound`, `ErrJobEnded`,
  `ErrOutputNotFound`, and `ErrUploadNotFound`.
- Requires `github.com/standards-lab/docinfer` v0.6.0, `github.com/standards-lab/docproc`
  v0.10.0, and `github.com/standards-lab/go-web-sdk` v0.20.0.

[Unreleased]: https://github.com/JaimeStill/capstone-bunrei/compare/client/v0.4.1...HEAD
[v0.4.1]: https://github.com/JaimeStill/capstone-bunrei/compare/client/v0.4.0...client/v0.4.1
[v0.4.0]: https://github.com/JaimeStill/capstone-bunrei/compare/client/v0.3.0...client/v0.4.0
[v0.3.0]: https://github.com/JaimeStill/capstone-bunrei/compare/client/v0.2.0...client/v0.3.0
[v0.2.0]: https://github.com/JaimeStill/capstone-bunrei/compare/client/v0.1.0...client/v0.2.0
[v0.1.0]: https://github.com/JaimeStill/capstone-bunrei/releases/tag/client/v0.1.0
