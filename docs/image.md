# The service image

The root [`Dockerfile`](../Dockerfile) builds Bunrei's service image: the server, the base
`config.json`, and every tool docproc's routes run, on Debian 13's (trixie's) slim image. Bunrei
runs each tool through docproc's exec runner inside the container, soffice included, so the image
needs no docker socket and starts no container of its own.

## Building and testing it

`mise run image:build` builds the image for the host's platform as `capstone-bunrei:local`, and
`mise run image` builds it and runs the image tier against it.

### The image tier

The image tier is the `integration` package's suite under the `image` build tag, beside the
integration and live tiers the [README](../README.md#testing) describes. It runs the image as a
container on the host's network, with a fresh volume at its work directory and no route excluded,
against the [compose stack](../compose/README.md) and the harness's stand-in model gateway. It
proves every docproc route wired from the startup log, then submits one input per route and checks
each job completes on its route with its outputs and inferences. The office input's EMF converts
through soffice under the base configuration's `soffice_memory` bound, and a hostile SVG, whose
references name files in the image and a listener in the test process, renders all white with the
listener never reached. CI runs it on push to main and on demand, as it runs the integration tier.

## Publishing it

Each `image/v*` tag, `image/v0.1.0` and on, publishes the image to
`ghcr.io/jaimestill/capstone-bunrei` for linux/amd64 only, and cuts a GitHub release from the
image's own [changelog](../image/CHANGELOG.md). The release workflow tags the image with the
version, such as `0.1.0`, and, unless the version is a prerelease, with its major and minor,
`0.1`, and `latest`.

## What it holds

| Tools | Where they come from |
|---|---|
| ghostscript, ImageMagick and its HEIF plugins, poppler-utils, qpdf, util-linux (`prlimit`) | trixie's packages |
| rsvg-convert | Debian's `librsvg2-bin` |
| soffice (LibreOffice's Writer, Calc, Impress, and Draw, without a GUI) | trixie-backports |
| ffmpeg, ffprobe | the static binaries of the `mwader/static-ffmpeg` image |
| 7zz | 7-Zip's release tarball, which publishes no checksum |
| docproc-ooxml, docproc-mail, docproc-onenote | docproc's `tools/<format>/v*` releases, each archive verified against the release's `SHA256SUMS` |

An apt pin takes only LibreOffice and liborcus from trixie-backports; every other package comes
from trixie.

The Dockerfile holds every pin: the base and build images, the ffmpeg image, and the 7-Zip and
docproc tool versions. `mise run currency` reports each pin behind its latest, and
`mise run upgrade` raises each one that the `HOLDS` list in `mise.toml` doesn't hold, both through
[`scripts/currency-dockerfile.sh`](../scripts/currency-dockerfile.sh), which names each release
pin's `ARG` and the repository and tag prefix it reads the latest from.

## Running it

The image runs as the non-root user `bunrei`, uid and gid 10001, from `/app`, and listens on
port 8080. Its entrypoint is the server, with no arguments.

### Configuration and secrets

The base [`config.json`](../config.json) is baked in at `/app/config.json`, and no overlay or
secrets file is. A deployment supplies the rest through the environment, as the
[README](../README.md#configuration) lists the variables:

- the stack's endpoints, such as `BUNREI_DATABASE_HOST`, `BUNREI_DATABASE_PORT`,
  `BUNREI_STORAGE_ENDPOINT`, `BUNREI_STORAGE_ACCOUNT`, `BUNREI_NATS_URL`, and
  `BUNREI_NATS_QUEUE_URL`, and `BUNREI_GATEWAY_ALIASES_<ALIAS>` where the model gateway isn't at
  the base file's address;
- the database password, `BUNREI_DATABASE_PASSWORD`, and the storage key, `BUNREI_STORAGE_KEY`;
- the model gateway's key, `AI_GATEWAY_TOKEN`, which [Secrets](secrets.md) describes.

### The work volume

The image sets `work_dir` (`BUNREI_JOBS_WORK_DIR`) and `TMPDIR` both to `/var/lib/bunrei/work`,
a volume owned by `bunrei`. Mount one volume per replica there, sized as
[Sizing `work_dir`](configuration.md#sizing-work_dir) says. Since `TMPDIR` points into it, the
tools' scratch lands on the same volume, and startup's emptying of `work_dir` also reclaims the
scratch a killed replica left.

### Routes

The image holds every tool, so its replica wires every route. Startup refuses to run while a route
that `jobs.exclude` doesn't name is unwired, naming each such route and its reason, as
[Jobs](configuration.md#jobs) describes.

### Sizing a replica's memory

docproc bounds each tool run's address space, not its resident memory, through `prlimit`. The
[`docproc` block](configuration.md#docproc) sets `tool_memory`, 2 GiB for every tool but soffice,
and `soffice_memory`, 8 GiB, since soffice fails under 4 GiB of RLIMIT_AS
([docproc's memory bound](https://github.com/standards-lab/docproc/blob/v0.12.0/README.md#the-memory-bound)).
A tool run uses far less than its bound: the highest resident peak docproc has measured is
magick's, about 344 MiB
([Peak memory](https://github.com/standards-lab/docproc/blob/v0.12.0/docs/acceptance.md#peak-memory)),
and docproc-ooxml needs at least 384 MiB of address space
([Limits](https://github.com/standards-lab/docproc/blob/v0.12.0/docs/limits.md)), so a bound is
never set below that.

A replica runs `workers` jobs at once, each running its tools, and the dead-letter worker, which
runs none. Size its memory for `workers` tool runs at their resident peaks beside the server's
own, not for `workers` times the bounds.
