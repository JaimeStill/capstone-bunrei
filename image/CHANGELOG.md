# Changelog

All notable changes to Bunrei's service image (`ghcr.io/jaimestill/capstone-bunrei`) are
documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
the image adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Each `image/v*`
tag publishes the image for linux/amd64 only, built from the repository's root `Dockerfile`.

## [Unreleased]

### Changed

- Bunrei is built with Go 1.27.5.
- Bunrei requires go-messaging's `nats` provider v0.10.1. A follow that is waiting for events ends
  within a few seconds when its stream is deleted or recreated. A worker whose stream was deleted and
  created again re-creates its consumer instead of failing the service.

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

[Unreleased]: https://github.com/JaimeStill/capstone-bunrei/compare/image/v0.1.1...HEAD
[v0.1.1]: https://github.com/JaimeStill/capstone-bunrei/compare/image/v0.1.0...image/v0.1.1
[v0.1.0]: https://github.com/JaimeStill/capstone-bunrei/releases/tag/image/v0.1.0
