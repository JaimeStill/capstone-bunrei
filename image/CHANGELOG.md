# Changelog

All notable changes to Bunrei's service image (`ghcr.io/jaimestill/capstone-bunrei`) are
documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
the image adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Each `image/v*`
tag publishes the image for linux/amd64 only, built from the repository's root `Dockerfile`.

## [Unreleased]

## [v0.2.0] - 2026-12-11

### Added

- The NATS connections take credentials, through go-messaging's `nats` provider v0.11.0: a user and
  password, a token, or a credentials file, set by `BUNREI_NATS_USER`, `BUNREI_NATS_PASSWORD`,
  `BUNREI_NATS_TOKEN`, or `BUNREI_NATS_CREDS_FILE`, and their `BUNREI_NATS_QUEUE_` counterparts for
  the work queue. The service refuses to start with two forms at once, or a user or password alone.

### Changed

- **Breaking:** Bunrei requires docproc v0.14.1, whose routing reads less content as text. Content
  of no routed signature whose head holds a control byte (but no NUL byte), such as a log holding
  terminal escapes, or whose head is neither UTF-8 nor windows-1252, now routes as unrouted and
  yields no text output, where it used to be read as text. A byte order mark still makes content
  text.
- **Breaking:** Bunrei requires go-web-sdk v0.22.0. A JSON request body whose strings hold invalid
  UTF-8 or an unpaired surrogate escape, such as `\ud800`, is refused with 400 and changes nothing,
  where its bad bytes were read as U+FFFD.
- Bunrei requires sqlate v0.9.0 and its PostgreSQL dialect v0.10.0. A page of the prompt-override
  list past the last, or an empty page after a cursor, now reports the total.
- Bunrei requires docinfer v0.9.0 and its `postgres` cache v0.2.0, docproc's `storage` and
  `postgres` modules v0.2.0, go-database v0.14.0 and its `postgres` provider v0.8.0, and
  go-messaging v0.11.0 and its `postgres` provider v0.8.0.
- Bunrei requires go-storage v0.9.0 and its `s3` provider v0.4.0. An upload to the object store in
  parts holds at most part size × (concurrency + 2) bytes of a body at once, and a one-part upload
  carries a CRC32 checksum.
- Bunrei is built with Go 1.27.5.
- Bunrei requires go-messaging's `nats` provider v0.11.0. A follow that is waiting for events ends
  within a few seconds when its stream is deleted or recreated. A worker whose stream was deleted
  and created again re-creates its consumer instead of failing the service. A NATS connection that
  fails to start names each server by scheme, host, and port, without any credentials its URL
  carries.
- The image carries docproc-mail 0.2.1 and docproc-onenote 0.1.3. docproc-onenote, through
  onenote_parser 2.1.1's fix for GHSA-m4pm-6wqh-gmjr, refuses a file whose file chunk reference
  overflows with the parser's reason, where it caught a panic; neither tool's output otherwise
  changes.

## [v0.1.1] - 2026-12-02

### Changed

- Bunrei requires go-ai v0.7.0, whose chat-mode transcription sends the instruction before the
  audio, so a recording with no speech no longer transcribes as an echo of the instruction.
- Bunrei requires docinfer v0.8.0, whose transcription cache key is at request version 4 and keys
  go-ai's default instruction when the prompt is empty, so every transcript cached before misses
  once and is transcribed again.
- Bunrei requires docproc v0.13.0, which adds `route.MediaType`.
- Bunrei requires go-web-sdk v0.21.0, whose upload handler accepts an upload creation with no
  Content-Type, recording it as `application/octet-stream`; a malformed Content-Type is still
  refused with 415.
- Bunrei requires go-core v0.15.0, and go-messaging and its `nats` provider v0.10.0, under which
  a follow on a deleted or recreated stream ends with `ErrStreamReplaced` instead of retrying.

## [v0.1.0] - 2026-12-01

### Added

- The service image: Bunrei's server, its base `config.json`, and every tool docproc's routes
  run, on Debian 13's (trixie's) slim image, running as the non-root user `bunrei` and listening
  on port 8080.
- The tags `0.1.0`, `0.1`, and `latest`.

[Unreleased]: https://github.com/JaimeStill/capstone-bunrei/compare/image/v0.2.0...HEAD
[v0.2.0]: https://github.com/JaimeStill/capstone-bunrei/compare/image/v0.1.1...image/v0.2.0
[v0.1.1]: https://github.com/JaimeStill/capstone-bunrei/compare/image/v0.1.0...image/v0.1.1
[v0.1.0]: https://github.com/JaimeStill/capstone-bunrei/releases/tag/image/v0.1.0
