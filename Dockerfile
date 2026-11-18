# Kilta with Litestream, which restores any missing SQLite database from
# S3-compatible object storage on boot and streams every change back while
# the server runs. That makes it safe on hosts whose filesystem does not
# survive a redeploy, and gives a continuous off-site copy on hosts where it
# does (deploy/upcloud mounts a disk at /data).
#
# There must be exactly one writer: keep the replica count at 1. Two copies
# would each restore the same databases and then overwrite each other's
# history in the bucket.
#
# deploy/start.sh describes what happens at boot and the environment it reads.

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Generated code is committed, so neither sqlc nor templ is needed here.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kilta ./cmd/kilta

FROM debian:bookworm-slim

ARG LITESTREAM_VERSION=0.5.18

RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl sqlite3; \
    arch="$(uname -m)"; \
    case "$arch" in \
      x86_64)        ls_arch=x86_64 ;; \
      aarch64|arm64) ls_arch=arm64  ;; \
      *) echo "unsupported architecture: $arch" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/litestream.tar.gz \
      "https://github.com/benbjohnson/litestream/releases/download/v${LITESTREAM_VERSION}/litestream-${LITESTREAM_VERSION}-linux-${ls_arch}.tar.gz"; \
    tar -xzf /tmp/litestream.tar.gz -C /usr/local/bin litestream; \
    rm /tmp/litestream.tar.gz; \
    litestream version; \
    apt-get purge -y curl; \
    apt-get autoremove -y; \
    rm -rf /var/lib/apt/lists/*; \
    useradd --system --uid 10001 --home-dir /data kilta; \
    mkdir -p /data; \
    chown kilta:kilta /data

COPY --from=build /out/kilta /usr/local/bin/kilta
COPY deploy/start.sh /usr/local/bin/kilta-start

ENV KILTA_DATA=/data
USER kilta
EXPOSE 8080
CMD ["kilta-start"]
