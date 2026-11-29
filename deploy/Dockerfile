# syntax=docker/dockerfile:1
# Ferriage peer image (Phase 1.6). One image, one binary, every node.
#
# The peer needs, at runtime:
#   * the docker CLI + Compose plugin — deploy shells out to
#     `docker compose up -d` (session 009 decision; compose-go is a
#     Phase 3 evaluation)
#   * the Docker socket, bind-mounted — the daemon API is how the
#     peer lists containers, reads health, and copies volume data
#   * curl + ca-certificates — operator convenience (health probes,
#     debugging), not used by the binary itself
#
# Build:  docker build -f deploy/Dockerfile -t ferriage:dev .
# The repo root is the build context (Go module lives there).
#
# Release: pass --build-arg FERRIAGE_VERSION=vX.Y.Z
#          --build-arg FERRIAGE_COMMIT=<sha> (see scripts/release.sh).

FROM golang:1.25-alpine AS gobuild

# Build-time identity, stamped via -ldflags into internal/version.
# Defaults keep local dev builds reporting dev/unknown.
ARG FERRIAGE_VERSION=dev
ARG FERRIAGE_COMMIT=unknown

RUN apk add --no-cache git ca-certificates

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO off: the peer is pure Go (docker SDK over a unix socket).
# Static binary, no libc to ship.
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w \
        -X github.com/NopeNix/Ferriage/internal/version.Version=${FERRIAGE_VERSION:-dev} \
        -X github.com/NopeNix/Ferriage/internal/version.Commit=${FERRIAGE_COMMIT:-unknown}" \
      -o /ferriage-peer ./cmd/peer
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w \
        -X github.com/NopeNix/Ferriage/internal/version.Version=${FERRIAGE_VERSION:-dev} \
        -X github.com/NopeNix/Ferriage/internal/version.Commit=${FERRIAGE_COMMIT:-unknown}" \
      -o /ferriage ./cmd/ferriage

# Rust sidecar (ADR 0034, WP-2): ferriage-iroh.
# iroh 1.0.0 needs rustc >= 1.88; 1.91 is the pinned
# toolchain. The build is a static musl binary so the
# Go peer's pure-Go static story survives (no CGo chain
# in the Go build — the sidecar is a second binary).
FROM rust:1.91-alpine AS rustbuild

WORKDIR /src
COPY iroh/Cargo.toml iroh/Cargo.lock* ./
RUN apk add --no-cache musl-dev
# Vendor-free fetch is cached on Manifests only:
# editing src/ must not re-fetch (9 min -> seconds).
# A dummy target lets cargo parse the manifest
# without sources (cargo requires src/main.rs,
# src/lib.rs, or a [lib]/[[bin]] section to exist).
RUN mkdir -p src && touch src/main.rs && cargo fetch && rm -rf src
COPY iroh/src ./src
RUN cargo build --release
RUN mkdir -p /out && cp target/release/ferriage-iroh /out/

FROM alpine:3.20

# docker-cli-compose is the Compose plugin binary (/usr/libexec/docker/cli-plugins).
# restic is the backup engine (ADR 0011): the peer shells out to it.
RUN apk add --no-cache docker-cli docker-cli-compose restic ca-certificates curl

COPY --from=gobuild /ferriage-peer /usr/local/bin/ferriage-peer
COPY --from=gobuild /ferriage /usr/local/bin/ferriage
COPY --from=rustbuild /out/ferriage-iroh /usr/local/bin/ferriage-iroh
COPY deploy/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

# /stacks is the state dir (Compose files = source of truth, CONCEPT § hard 6).
# The socket must be bind-mounted at runtime; the peer talks to the
# host daemon through it.
ENV FERRIAGE_ADDR=:8080 \
    FERRIAGE_STATE_DIR=/stacks \
    FERRIAGE_IROH_SOCKET=/run/ferriage/iroh.sock \
    FERRIAGE_IROH_IDENTITY=/stacks/.ferriage/identity.json \
    FERRIAGE_PEER_HTTP_SOCK=/run/ferriage/peer.sock
VOLUME ["/stacks"]
EXPOSE 8080
ENTRYPOINT ["entrypoint.sh"]
