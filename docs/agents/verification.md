## Verification

- Merge gate `go` requires every application CI job in `.github/workflows/ci.yml` to succeed on pull requests and merge-queue candidates.

- CI's `go-fuzz-wasm` job runs `node scripts/test-overview.mjs`: actual dashboard IDs, strict audit-evidence labels, capsule counts, failed responses and recovery, and every Overview evidence state. It evaluates the shipped script with a minimal DOM stub, not a browser. The overview must distinguish stored capsule counts, custodian directory size and audit append availability from a verified restore.
- CI's `browser` job runs the real dashboard and WASM ceremony on desktop/phone Chromium against owned servers. `tests/browser/AGENTS.md` owns fixture isolation and coverage limits. Main publication and tag releases require this job; dependency installation and browser execution have separate budgets.

Run all unit and integration tests across the repository:
```bash
go test -race -count=1 ./...
```

CI also fuzzes `FuzzParseSMBEndpoint`, `FuzzTargetLocation`, `FuzzKeyringOpen` and `FuzzCapsuleNames` for a fixed exec count each (`go test -fuzz=… -fuzztime=Nx`). A crasher kept under `testdata/fuzz/<Target>/` replays in the normal test run.

- On a push to `main` that passes every job, `publish` pushes the exact image the Docker check ran against (handed over as an artifact, no rebuild) to `ghcr.io/busnes-app/kyrecovery-server:<commit sha>`, attests it and verifies the attestation pinned to this workflow on `main`; `promote` then moves `:latest` to that digest, only at the tip of `main`, and asserts the tag resolves to the attested digest. `docker-compose.yml` names the published image and never builds; source installs add `docker-compose.build.yml` to the `COMPOSE_FILE` chain in `.env` (overlay tags `kyrecovery-server:local`) so every compose command, recovery docs included, uses the local build.
- The version has one source: `internal/appversion/VERSION` (`X.Y.Z`, the release line). `kyrecovery version` prints `appversion.String()`; a release image build sets the tag's full version through `-ldflags -X …/internal/appversion.release`, so images report `X.Y.Z` or `X.Y.Z.N` and source builds report the line.
- Publishing a GitHub release `vX.Y.Z` or `vX.Y.Z.N` runs `release-image.yml` (a dispatch on a published release's tag runs it too). It refuses a malformed tag, a tag whose `X.Y.Z` disagrees with `internal/appversion/VERSION`, and any commit on which a ci.yml job in its `REQUIRED` list (`go`, `security`, `docker` and `browser`) did not pass. It then builds `:X.Y.Z[.N]` with provenance and SBOM, attests and verifies it (identity `release-image.yml@refs/tags/<tag>`), and moves `:stable` to that digest only for the highest non-prerelease. It never moves `:latest`; `main` CI owns that. A job added to ci.yml must be added to `REQUIRED` too.
- `dependency-release.yml` runs daily at 23:17 UTC: if Dependabot commits landed on `main` since the newest release on the current line and the push CI run on `main`'s tip succeeded, it publishes the next `vX.Y.Z.N` (one per day however many PRs merged) and dispatches `release-image.yml` on it, since a `GITHUB_TOKEN` release raises no release event. Run by hand, it releases `main` without the Dependabot condition. It waits while the line in `VERSION` has no `vX.Y.Z` release: bump `VERSION` and publish `vX.Y.Z` by hand for a new line.

Prove the restic overlay (Docker; owns a per-run image tag, projects, loopback ports and a temp dir, and removes its artifacts):
```bash
scripts/verify-restic-overlay.sh
```

Verify the binary builds and the CLI answers. `internal/server` embeds `ceremony.wasm`, which is never committed, so build it first; without it the server does not compile:
```bash
scripts/build-wasm.sh
go build -o kyrecovery cmd/kyrecovery/main.go
./kyrecovery help
```

The runtime image is distroless static (`gcr.io/distroless/static-debian12`, digest-pinned): no shell, `wget`, `su-exec` or package manager, and the server runs no external program. It starts as `USER 0:0` with `ENTRYPOINT ["/app/kyrecovery"]`; `dropRoot` in `cmd/kyrecovery/main.go` (only as root and only when the executable is `/app/kyrecovery`) does what `docker-entrypoint.sh` did: `chown -Rh` `/app/data` to 10001:10001 without following symlinks (warn and continue on failure; skipped for `healthcheck`), then `Setgroups([])`, `Setgid`, `Setuid` to 10001 and refuses to run unless all ids are 10001. Every subcommand, `docker exec` included, runs as 10001; `--user`/`runAsNonRoot` starts skip it. The image keeps a `kyrecovery` (10001) passwd/group entry for `-u kyrecovery`. `HEALTHCHECK` and Compose checks run `/app/kyrecovery healthcheck [--port 8095]` (loopback `/healthz`, 200 only). The binary must stay in `main.go`: release builds compile that file alone. The `go-tests` job runs `TestBecomeAppAsRoot` under `sudo`; the other drop tests run unprivileged. Directories and passwd entries are made in a builder stage and copied with `COPY --chown`; the builder runs on `$BUILDPLATFORM` and cross-compiles for `$TARGETARCH`.

The `go-tests` job's `release binary is repeatable` step builds `cmd/kyrecovery/main.go` the way the Dockerfile does (`build-wasm.sh`, `-trimpath`, from a `git archive` copy) in two directories and requires identical bytes. Keep the Dockerfile's builds and that step in step; `docs/VERIFYING-RELEASES.md` gives users the same command.

Run the ceremony module; the diff proves the committed `wasm_exec.js` matches the toolchain's:
```bash
scripts/build-wasm.sh && git diff --exit-code -- internal/server/static/wasm
node scripts/test-wasm.mjs
```
