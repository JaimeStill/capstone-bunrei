# Bunrei's service image: the server, its base configuration, and every tool docproc's routes run.
# See architecture/principles/minimal-footprint.md
# See architecture/principles/rolling-currency.md
FROM --platform=$BUILDPLATFORM golang:1.27.4-trixie AS build
ARG TARGETOS TARGETARCH
WORKDIR /src/bunrei
COPY --from=docproc --parents go.mod go.sum audio dispatch document email inspect internal media metadata office onenote picture route rundir settings sevenzip stages tool /architecture/docproc/
COPY go.mod go.sum ./
COPY client/go.mod client/go.sum ./client/
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags=-s -o /out/server ./cmd/server

FROM --platform=$BUILDPLATFORM debian:13.8-slim AS tools
ARG TARGETARCH
ARG SEVENZIP_VERSION=26.06
ARG DOCPROC_OOXML_VERSION=0.2.0
ARG DOCPROC_MAIL_VERSION=0.2.0
ARG DOCPROC_ONENOTE_VERSION=0.1.2
WORKDIR /fetch
RUN set -eu; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl xz-utils; \
    case "$TARGETARCH" in amd64) arch=x64 ;; arm64) arch=arm64 ;; *) echo "unsupported TARGETARCH $TARGETARCH" >&2; exit 1 ;; esac; \
    mkdir -p /out; \
    curl -fsSLo 7z.tar.xz "https://github.com/ip7z/7zip/releases/download/$SEVENZIP_VERSION/7z$(echo "$SEVENZIP_VERSION" | tr -d .)-linux-$arch.tar.xz"; \
    tar -xJf 7z.tar.xz -C /out 7zz; \
    for tool in ooxml:$DOCPROC_OOXML_VERSION mail:$DOCPROC_MAIL_VERSION onenote:$DOCPROC_ONENOTE_VERSION; do \
        format=${tool%%:*}; version=${tool#*:}; \
        asset="docproc-$format-v$version-linux-$arch.tar.gz"; \
        base="https://github.com/standards-lab/docproc/releases/download/tools/$format/v$version"; \
        mkdir "$format"; \
        curl -fsSLo "$format/$asset" "$base/$asset"; \
        curl -fsSLo "$format/SHA256SUMS" "$base/SHA256SUMS"; \
        (cd "$format" && grep "  $asset\$" SHA256SUMS | sha256sum -c -); \
        tar -xzf "$format/$asset" -C /out "docproc-$format"; \
    done

FROM debian:13.8-slim
COPY <<EOF /etc/apt/preferences.d/backports
Package: src:libreoffice src:liborcus
Pin: release n=trixie-backports
Pin-Priority: 500

Package: *
Pin: release n=trixie-backports
Pin-Priority: 100
EOF
RUN set -eu; \
    echo 'deb http://deb.debian.org/debian trixie-backports main' > /etc/apt/sources.list.d/backports.list; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        ghostscript \
        imagemagick \
        libheif-plugin-dav1d \
        libheif-plugin-libde265 \
        libmagickcore-7.q16-10-extra \
        libreoffice-calc-nogui \
        libreoffice-draw-nogui \
        libreoffice-impress-nogui \
        libreoffice-writer-nogui \
        librsvg2-bin \
        poppler-utils \
        qpdf \
        util-linux; \
    rm -rf /var/lib/apt/lists/*
COPY --from=mwader/static-ffmpeg:9.1 /ffmpeg /ffprobe /usr/local/bin/
COPY --from=tools /out/ /usr/local/bin/
RUN groupadd --gid 10001 bunrei \
    && useradd --uid 10001 --gid bunrei --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin bunrei \
    && mkdir -p /var/lib/bunrei/work \
    && chown bunrei:bunrei /var/lib/bunrei/work
WORKDIR /app
COPY config.json ./
COPY --from=build /out/server /usr/local/bin/bunrei
ENV TMPDIR=/var/lib/bunrei/work \
    BUNREI_JOBS_WORK_DIR=/var/lib/bunrei/work
VOLUME /var/lib/bunrei/work
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/bunrei"]
