# Changelog

All notable changes to Bunrei's service image (`ghcr.io/jaimestill/capstone-bunrei`) are
documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
the image adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Each `image/v*`
tag publishes the image for linux/amd64 only, built from the repository's root `Dockerfile`.

## [Unreleased]

## [v0.1.0] - 2026-12-01

### Added

- The service image: Bunrei's server, its base `config.json`, and every tool docproc's routes
  run, on Debian 13's (trixie's) slim image, running as the non-root user `bunrei` and listening
  on port 8080.
- The tags `0.1.0`, `0.1`, and `latest`.

[Unreleased]: https://github.com/JaimeStill/capstone-bunrei/compare/image/v0.1.0...HEAD
[v0.1.0]: https://github.com/JaimeStill/capstone-bunrei/releases/tag/image/v0.1.0
