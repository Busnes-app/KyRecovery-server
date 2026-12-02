# Multi-stage build for kyrecovery-server
# The builder runs on the build host and cross-compiles, so an arm64 image needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS builder
ARG TARGETOS=linux TARGETARCH

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# The ceremony module is built here from cmd/ceremony-wasm, never taken from the context.
RUN sh scripts/build-wasm.sh
# Release builds pass the tag's version (X.Y.Z or X.Y.Z.N); other builds report internal/appversion/VERSION.
# -trimpath keeps the build directory out of the binary, so the same commit, Go version and
# VERSION give the same bytes wherever it is built (docs/VERIFYING-RELEASES.md).
ARG VERSION=
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X github.com/Busnes-app/kyrecovery-server/internal/appversion.release=${VERSION}" \
    -o kyrecovery cmd/kyrecovery/main.go

# Distroless static: CA certificates, tzdata, no shell, no package manager.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab AS runtime

# What the runtime image needs and has no shell to make: the data directory, and the
# kyrecovery user and group (10001) so `docker exec -u kyrecovery` keeps working.
FROM builder AS dirs
COPY --from=runtime /etc/passwd /etc/group /out/etc/
RUN mkdir -p /out/data && \
    echo 'kyrecovery:x:10001:10001:kyrecovery:/nonexistent:/sbin/nologin' >> /out/etc/passwd && \
    echo 'kyrecovery:x:10001:' >> /out/etc/group

FROM runtime

# KyRecovery needs no privilege beyond its own data directory, so it does not get
# any at runtime. The image starts as root (USER 0:0 overrides the base's nonroot)
# only so the binary can hand a bind-mounted ./data to the fixed uid 10001, then it
# drops to 10001:10001 before anything else runs (cmd/kyrecovery/main.go).
# /app and its executable stay root-owned so the app user cannot replace what root
# executes next boot; only /app/data is app-writable. USER comes before WORKDIR, which
# would otherwise create /app owned by the base's 65532.
USER 0:0
WORKDIR /app
ENV KYRECOVERY_DATA_DIR=/app/data
COPY --from=builder /app/kyrecovery /app/kyrecovery
COPY --from=dirs /out/etc/passwd /out/etc/group /etc/
COPY --from=dirs --chown=10001:10001 /out/data /app/data

EXPOSE 8095
VOLUME ["/app/data"]

HEALTHCHECK CMD ["/app/kyrecovery", "healthcheck"]
# serve is the default, not the only command: `docker run <image> audit` and
# `docker run <image> help` have to reach the CLI, so the subcommand is CMD.
ENTRYPOINT ["/app/kyrecovery"]
CMD ["serve", "--port", "8095", "--data-dir", "/app/data"]
