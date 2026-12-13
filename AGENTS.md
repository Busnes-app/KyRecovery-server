# KyRecovery Server

KyRecovery Server is the self-hosted **blind store** for the Ky Suite (KySignOn, KyPassword, KyBookmarks, KyNotes, KyPost) and the busnes.app ecosystem. Products seal their own `.kycap` containers with `ky-primitives/capsule` and deposit the ciphertext here. The server holds no recovery private key, no Shamir share and no plaintext, and no code path in it decrypts a capsule.

## Core Capabilities & Responsibilities

1. **Sealed-container deposit**: `POST /api/backup/deposit` takes an `application/octet-stream` body under a paired product's bearer token, reads `capsule.ReadUnverifiedManifest`, checks the manifest's recovery key ID against the pinned key and its service name against the token, hashes the bytes and stores them. `201` for a new capsule, `200` for a byte-identical re-send. The wire contract is `zero_code_pairing_handoff_spec.md`.
2. **Browser keypair ceremony**: `/admin/ceremony` (admin session) serves `ceremony.wasm`, a `GOOS=js GOARCH=wasm` build of `cmd/ceremony-wasm` compiled from this commit. It calls `recoverykey.Generate` and `recoverykey.Split` in the tab, prints custodian cards, and posts only `{public_key, threshold, total_shares}` to `POST /api/recovery-key`. The first import is single-shot; a second one is `409`. Rotation is a new ceremony posting the same fields plus `replaces_key_id` to `POST /api/recovery-key/rotate`: the new key becomes `current`, the old one `previous`. Only the current key is handed out at pairing and accepted on deposit, so products learn a new key only by re-pairing. `POST /api/recovery-key/retire` refuses while any capsule row names the key. `recovery_keys` holds every key; the legacy `recovery_key` singleton is copied once and never written.
3. **Zero-code product pairing**: ephemeral six-digit codes (`/api/pairing/*`). `POST /api/pairing/claim` returns the API token plus `recovery_public_key`, `threshold` and `total_shares`, and is refused `409` before the ceremony has run, without consuming the code. The generated service is authoritative: omission inherits it, mismatch is `409` without consumption, and only `auto-declare` accepts the claimer's service (omission then uses `generic`).
4. **Local admin bootstrap & KySignOn OIDC SSO**: local `admin` credentials on first start, PHC-format passwords via `ky-primitives/password`, SQLite session tokens, and an OIDC pairing portal with PKCE (`S256`). Every API route is authorized by `apiPolicy` in `internal/server/server.go` against `admin` > `operator` > `viewer`; SSO identities are verified against the issuer's JWKS before a session exists, and `POST /api/auth/backchannel-logout` ends them when KyIdentity does.
5. **Integrity attestation**: `POST /api/capsules/{id}/verify` (operator, cross-origin protected) re-hashes the stored blob and appends `capsule_verified` or `capsule_corrupt`, flagging the row; a sweep does the same for every capsule every 24 hours. `GET /api/capsules/{id}/download` returns the bytes with `X-Capsule-Digest` and `X-Capsule-Status`.
6. **Offsite replication (S3 / Cloudflare R2 / MinIO / local mounts)**: replicates stored containers through the tagged `ky-primitives/offsite v0.3.0` release pinned in `go.mod`, which includes the SSH key/algorithm guards. Absolute SFTP directories and S3 endpoints containing the bucket name retain compatibility clients to preserve existing destinations. SMB writes use `kycap-v1-<SHA-256 of exact capsule ID>.kycap`; a restricted read-only adapter finds historical mixed-case names only after canonical absence. Existing SMB replicas require matching size/digest before success. No historical objects are renamed. S3 requires HTTPS with no redirects.
7. **Capsule diff & timeline inspector**: `internal/diff` computes drift across deposits from `capsules` rows — the recorded manifest fields — never by opening a container.
8. **Hash-chained audit ledger**: `ky-primitives/auditchain`, keyed from the keyring, with the anchor (count, last hash) kept outside the log. `POST /api/audit/verify` returns `{valid, count, last_hash}` and `append_disabled` + `error` when the ledger is poisoned. A poisoned append latch refuses deposits with `503` until an operator repairs the log and restarts. A failed full verify persists `audit.verification_failed` in settings and reports `audit_chain_broken` in readiness and `chain_broken` in the health body (HTTP status unchanged). It never poisons appends; only a successful full verify clears the warning.
9. **Privacy-safe structured logging**: `LOGGING.md` — structured JSON/logfmt to stdout/stderr, never secrets, keys or capsule contents.
10. **Public service health**: `GET /healthz` serves `ky.health/1` for `kyrecovery`. It checks database reachability, the audit ledger's append latch and stored backup status, caches one bounded result for five seconds, and exposes fixed status codes only. A poisoned ledger is degraded; an unavailable database is down; a backup finding degrades with one reason from `backupstatus.Reasons`. The authenticated `/api/readiness` retains its capsule, custodian and audit fields.
11. **Backup status and restore planning**: `/api/backups/*` and the Backups tab. With `--restic-dir`/`KYRECOVERY_RESTIC_DIR` set, a scanner reads rest-server's data directory (names, sizes, mtimes only) on start and every 15 minutes. `restore-plan` returns `steps`: the documented offline restore (download, check the digest, the product's own `restore` with k shares). It prints no command until a suite-wide restore tool that takes a capsule exists. Design: `docs/superpowers/specs/2026-10-07-backup-status-restore-ui-design.md`.

## Package index

| Path | Holds |
| :--- | :--- |
| `cmd/kyrecovery` | The binary. `main.go` is the image's entrypoint (`dropRoot`); `app.Run` dispatches `serve`, `audit`, `pair`, `apply-setup`, `healthcheck`, `version`, `help`. |
| `cmd/ceremony-wasm` | The `js/wasm` ceremony module. The only code in the repo that generates or splits a private key. It never links into the server binary. |
| `internal/server` | Routes, `apiPolicy`, deposit, recovery-key import, verify sweep, limits, embedded dashboard and ceremony page under `static/`. |
| `internal/auth` | Sessions, local admin, OIDC/PKCE, back-channel logout tokens, role ranking. |
| `internal/db` | SQLite schema and every query, including `capsules`, `recovery_key` and `paired_apps`. |
| `internal/audit` | The ledger over `auditchain`, its anchor and health latch. |
| `internal/pairing` | Pairing code generation and claim. |
| `internal/replication` | Shared offsite adapter, product sync/audit ownership, and explicit legacy location compatibility clients. |
| `internal/secrets` | The keyring: master key from `KYRECOVERY_SECRET_KEY` or `<data-dir>/secret.key` via `ky-primitives/keyfile`. |
| `internal/crypto` | AES-256-GCM envelope used by the keyring, and nothing else. |
| `internal/diff` | The capsule diff and timeline inspector. |
| `internal/resticscan` | Reads restic repository metadata through an `os.Root`; never file contents. |
| `internal/backupstatus` | Pure classification of capsule and restic evidence, health reasons, and the restore plan. |
| `pkg/client` | The product-side SDK: `ClaimPairing`, `Client.Deposit`. |
| `scripts` | `build-wasm.sh` builds the embedded module (never committed) byte-for-byte; `test-wasm.mjs` runs it under Node; `verify-restic-overlay.sh` proves `docker-compose.restic.yml` with Docker. |

Absolute-SFTP compatibility uploads reconcile regular `.ky-offsite-compat-*` staging files before Put and connection tests, after the greater of the default/current transfer budget plus one minute. Recent files and unrelated names are preserved. Cleanup listing/removal errors are logged and do not block uploads or connection tests; transfer errors still fail the sync. SMB legacy names outside the admitted grammar count as absent, allowing canonical replication of any valid capsule ID.

## Security Invariants

- **Nothing in the server decrypts.** `recoverykey.Generate/Split/Combine/FromSeed`, `capsule.Open`, `capsule.Seal` and `hpke.NewRecipient` may not appear in any non-test `.go` file outside `cmd/ceremony-wasm`. `TestNothingInTheServerDecrypts` walks the repo and fails if one does. Do not weaken it to land a feature.
- A deposit's manifest is displayed, never obeyed. The only decision taken from it is comparing `RecoveryKeyID` with the current key ID, a hash of a public key the server already holds.
- A recovery key is never replaced silently. Rotation names the key it replaces, is admin-only, cross-origin protected and recorded in the ledger before it is made; the store never re-admits a key it has held; retirement's guards (not current, no capsule names it) live in the SQL `UPDATE`.
- The server must never store plaintext master keys, passwords or third-party credentials. Replication secret keys and the SSO client secret are sealed with the keyring in `internal/secrets`.
- Every `/api/` route has an entry in `apiPolicy`; anything unlisted defaults to `admin`. New routes must be added to the table and to `TestRequiredRolePolicy`.
- An `/api/` path is rejected unless it equals `path.Clean` of itself, and both the capsule policy and the capsule handler read the URL through `parseCapsulePath`. Authorization and dispatch must never parse a URL twice.
- Credentials are never serialised by default. `PairedAppRecord.APIToken`, `PairedAppRecord.PairingCode`, `SessionRecord.ID` and `CapsuleRecord.FilePath` are `json:"-"`; the pairing code is returned only by `POST /api/pairing/generate` and the token only by `POST /api/pairing/claim`, each building its response explicitly.
- Credentials are stored as hashes, never as issued: `sessions.id` and `paired_apps.api_token` hold the SHA-256 of the session ID and API token (`db.tokenHash`, as KyIdentity stores session tokens), and `paired_apps.pairing_code` an HMAC-SHA256 under the keyring's pairing-code key, since six digits are too few for an unkeyed hash. Every `db` method takes the raw value and hashes it; rows read back carry no `APIToken` or `PairingCode`. The API token is minted by `ClaimPairingCode`, so it exists in plaintext only in the claim response. `hashStoredTokens` rewrote older stores once (`schema_migrations`).
- An OIDC identity is only trusted after `verifier.Verify` accepts the ID token's signature, issuer, audience and expiry, and the login nonce matches. A failed ID token is never retried against `userinfo`; unknown role claims become `viewer`. An `email` is kept only when `email_verified` is `true`, so an unverified address never matches `AdminEmail`. A callback carrying an IdP `error` is refused before any exchange; only a code matching `oauthErrorCode` is echoed, never `error_description`.
- A back-channel logout token is trusted only after the same verifier accepts it and `VerifyLogoutToken` finds `iat`, `sub` or `sid`, the logout event as an object, no `nonce`, and a `logout+jwt` `typ` when one is present; every failure is `400 invalid_request`. Sessions are matched by issuer plus `sid` (or issuer plus subject, dated before `iat` + 1s), never by `sid` alone. SSO sessions are dated by the ID token's `iat` (`UserInfo.IssuedAt`), not by when the callback finished, so the subject cutoff compares provider times. `EndSSOSession` writes the `sso_logouts` fence and `EndSSOSubject` the `sso_subject_logouts` cutoff (by issuer and subject, so it covers a first login with no session yet; it never moves back) before deleting, and `InsertSession` checks both only after its insert; keep that order so a logout racing a login callback always wins. The route is public (the signature is its authority) and deliberately not rate limited: a 429 spends KyIdentity's five retries. It therefore must not cost an outbound fetch per request: the provider and verifier are cached per issuer and client ID, a failed discovery and every JWKS fetch are spaced by `oidcRefetchInterval` (`spacedTransport`), and `TestBackchannelLogoutFetchesNothingPerRequest` holds that. Because a failure is cached, the shared discovery runs on `context.WithoutCancel` bounded by `oidcDiscoveryTimeout`, never on the request's context: a caller hanging up must not be cached as a failing issuer (`TestCancelledDiscoveryIsNotCachedAsIssuerFailure`). Adding `sessions.sso_sid` deletes, in the same transaction and only then (`addColumn`'s `then`), every session with no local `users` row: pre-upgrade SSO sessions no logout can reach. It must never run on a later start (`TestUpgradeSignsOutSSOSessionsNoLogoutCanReach`).
- Console output is a log. `serve` never prints an admin password: a generated one is written to `<data-dir>/initial-admin-password` (0600, created exclusively before the account, reused on retry) and only its path is printed; startup fails if it cannot be written. `pair list` prints no codes (the store has only their hashes); `pair generate` prints a code once.
- Outbound issuer requests use `auth.httpClient`, whose dialer refuses link-local destinations at connect time (covering redirects and DNS rebinding).
- A capsule ID becomes a filename, so it is held to `capsuleIDPattern` and published temp-file → fsync → row insert → `capsule_deposited` appended → hard link (never rename: a link refuses an existing target, so a case-variant ID on a case-folding volume cannot overwrite another product's bytes). The database row is the mutual-exclusion primitive and a per-ID lock covers the whole publish, so a retry of an in-flight deposit waits for a whole one; a row whose file is missing outside that window is marked corrupt rather than treated as a successful deposit.
- Every API request body is bounded (`bodyLimit`): 1 MiB, or `capsule.MaxContainerBytes` for the deposit. Deposits are rate limited per token and capped at 4 in flight. Deposit reads and download writes renew a 5-minute no-progress deadline after positive byte counts, in chunks no larger than 32 KiB, with a fixed 24-hour maximum. Final download buffers flush before clearing the deadline; range downloads retain `http.ServeContent` semantics. Clear a deposit read deadline only after a complete body read; failed reads retain it through HTTP/1.1 response draining (`TestTimedOutIncompleteDepositClosesHTTP1Connection`).
- Every `/api/` write passes `http.NewCrossOriginProtection` in `ServeHTTP` (a `SameSite=Lax` cookie still travels from a sibling subdomain), except the routes in `notCookieAuthenticated`, which carry their own credential. `TestEveryCookieWriteRefusesCrossOrigin` walks `apiPolicy`.
- Login and claim limits charge an IPv6 client's whole /64 (`limitAddr`). The per-account login budget is keyed on account plus address and, when spent, answers the same 401 as a wrong password; failed claims also share one global budget per window. A failed login records at most 64 bytes of the claimed name.
- A capsule is never published, replicated or kept as a retention survivor on bad evidence: `InsertCapsule` refuses a retired key in its statement, publication syncs the capsules directory before 201 (a filesystem that answers EINVAL or "unsupported" is skipped), a retry of a corrupt row is `409`, replication re-hashes the file against the recorded digest first, and a corrupt row never displaces an intact one in a week or month bucket.
- KyRecovery never holds a restic password, never runs restic and never writes the restic directory. The scanner touches it only through `os.Root`, skips symlinks, and fails the whole scan rather than report an unreadable directory as empty; only a successful scan marks a repository missing.
- Backup admin writes (`/api/backups/expectations`, `repos/link`, `repos/ack-key`), the first key import, SSO settings and replication target saves and deletes are recorded in the ledger before they are made (`auditFirst`), and refused with 503 if the record fails.
- A local session is inserted only while the password hash it verified is still the user's (same statement), and a password change ends the user's other sessions in the same transaction.
- Purge re-verifies every week or month survivor that displaces another capsule (`retentionPlan`) before deleting anything; a survivor that fails is marked corrupt and the plan is redone.
- A deposit that cannot be recorded in the ledger is refused. The audit trail is most of a blind store's evidence that a deposit happened.
- Session cookies are `HttpOnly`, and `Secure` whenever the login arrived over TLS or `--cookie-secure=true` is set. Session tokens are never returned in a response body — `TestSessionTokenNeverAppearsInAResponseBody` checks the bodies, not just the handler that used to leak one. Changing a password ends every other session belonging to that user.
- SQLite transactions must be atomic and use WAL mode with foreign key constraints.
- Sensitive HTTP responses must enforce `Cache-Control: no-store` and standard security headers.
- Unauthenticated pairing claims are rate limited per source address and per code, and the claim's single-use and expiry guards live in the SQL `UPDATE`, not only in Go checks.
- The audit ledger records a resolved identity. `Server.actor` derives it from the session; a caller-supplied name goes in `details` under a `claimed_` key, never in `actor`.
- The dashboard escapes every value it interpolates into HTML — `esc` for markup, `escJs` for a value inside an inline handler's JS string — and every response carries a Content-Security-Policy. `/admin/ceremony` carries a stricter one with `wasm-unsafe-eval` and no inline script or style. `TestEmbeddedDashboardEscapesEveryInnerHTMLSink` reads the shipped asset and fails on a new unescaped sink.

# Ponytail, lazy senior dev mode

Use the smallest correct change.

1. Reuse what already exists.
2. Prefer stdlib and native platform APIs.
3. Add dependencies only when they remove meaningful code.
4. Fix shared root causes, not one caller.
5. If a shortcut has a limit, mark it with `ponytail:` and name the upgrade path.

Non-trivial logic must include one runnable check (unit test or minimal self-check).

# DOX framework

## Core Contract

- AGENTS.md files are binding contracts for their subtree.
- Read from root to nearest AGENTS.md before editing.
- The nearest AGENTS.md controls local details; parent docs keep global rules.

## Update After Editing

- Run a DOX pass for every meaningful change.
- Update nearest owning AGENTS.md when behavior, responsibilities, or verification changes.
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

## Installer setup

- `docs/INSTALLER_SETUP.md` owns common bundles, private live IPC, read-only checks,
  runtime inputs and remaining ceremony/composition gates.
- Exact managed administrator subjects, configuration, authority and native keyed
  audit/anchor commit in one SQLite transaction. Matching reruns do not write;
  revoked or missing retained authority is never repaired automatically.
- Managed OIDC requires verified issuer/subject bindings; no userinfo-only fallback,
  global-role grant or email promotion. Owned session bindings are checked live.
- Signed directory revisions/digests fence grant updates and session revocation in
  the same keyed audit transaction; capsules and paired products are retained.
- `KYRECOVERY_DATA_DIR` must match the serve data directory; setup runs as `kyrecovery`. `defaultDataDir` gives every subcommand the same default, and `docker-compose.yml` pins it while passing `.env` through as an `env_file` (never `${VAR:-}` entries, which would blank an override's `env_file`). `TestComposeForwardsSettingsFromDotEnv` and `TestComposePublishesOnLoopbackByDefault` hold the compose contract; the port defaults to `${KYRECOVERY_BIND:-127.0.0.1}`.
- `KYRECOVERY_TRUSTED_PROXIES` owns forwarding trust for limits, G11 and cookie TLS;
  default empty, `/0` refused. Explicit secure-cookie configuration still wins.
- Installer setup never conducts the custodian ceremony or imports a recovery key.

## Shared browser UI

- Theme pickers use the Ky catalog from ky-ui 0.21.1. Keystone and Damson replace Ocean and Ky. Retired preferences fall back to the system setting.
- `internal/server/static/ky-ui/` is generated from Busnes-app/ky-ui, pinned by `VERSION` file hashes. Change shared colors, navigation states and storage helpers upstream, then run its consumer sync with an explicit worktree map; do not hand-edit vendored files.
- Products own layout, routes, saved choice keys and named palettes. Busnes aliases consume shared tokens; mark primary navigation with `ky-nav-item` while preserving current-page semantics.
- `index.html` is sent with `Cache-Control: no-cache`. The vendored `update.js` is not loaded: the page names no hashed assets for it to compare.
- Verify vendored files with `node internal/server/static/ky-ui/check-vendor.mjs` from this document's directory. Builds/CI run that check.

## Child DOX Index

- `docs/AGENTS.md` — mdBook manual, chapter ownership and documentation checks.
- `docs/STRONG-CRYPTO.md`: supported process/edge profile, strong key/algorithm rules, migration and explicit SMB compatibility limits; preserve data/keys and all destination mappings.
- `tests/browser/AGENTS.md`: disposable real-server dashboard/ceremony tests, test-only tooling and local fixture boundaries.
- `docs/ASSURANCE-CASE.md`: threat model, trust boundaries and weakness → counter → code table; update it in the same change when a trust boundary, security requirement or a listed code path moves.
- `docs/VERIFYING-RELEASES.md`: how users verify a release image and rebuild its binary; update it when `release-image.yml`, the Dockerfile's `go build` or the image layout changes.
- `CONTRIBUTING.md`: contribution process, test policy and the coding standard with the CI step enforcing each.
- `docs/INSTALLER_SETUP.md`: installer setup and runtime security contracts; read before changing setup, identity grants, signed directory or forwarded-header handling.
- `zero_code_pairing_handoff_spec.md`: the wire contract for pairing and deposit that this server exposes (`/api/pairing/generate`, `/api/pairing/claim`, `/api/backup/deposit`). A change here is breaking for every paired product; update their copies in the same change set.
- `docs/superpowers/specs/2026-10-07-backup-status-restore-ui-design.md`: backup status (capsules, read-only restic repositories, `/healthz` for kyPulse) and guided restore; read before touching the Backups tab or `/api/backups/*`.

## Theme contract

- Web themes default to the Busnes.app cream/light and charcoal/dark palettes with orange accents, following the OS until a browser-local choice is saved. Preserve existing named themes and saved choices.
- The app frame is ky-ui's shell markup as written (`.ky-app`, `.ky-sidebar`, `.ky-brand`, `.ky-nav`, `.ky-sidebar-foot`, `.ky-content`, `.ky-mobile-head`, `.ky-content-foot`): the brand row has nothing under it, then eight destinations ending in Settings, with the user block and licence line at the bottom of the sidebar. KyRecovery is an admin console: Settings is a navigation item, not a footer button. Its page (`#tab-settings`) is a page head, ky-ui `.ky-settings-tabs` links, then the open section: Account (Change password and, for admins, Set up SSO) and Appearance. Each section has a hash, `#settings/account` and `#settings/appearance`; `routeHash` in `static/js/app.js` opens it on load, on `hashchange` and on Back/Forward, rewrites the bare `#account`/`#appearance` aliases, and other destinations push a hashless entry recording their tab. There is no Phones & apps section: KyRecovery has no app passwords or devices. The user block is name over role, then `.ky-user-actions` holding only the icon-only Sign out `.ky-icon-button` (`aria-label` and `title` "Sign out"); the phone header repeats it in `.ky-mobile-actions`. The stored-capsule count (`#system-status-pill`) sits in the Overview page head. At 720px and below the sidebar is ky-ui's phone header with an icon-only Sign out; the licence line closes the page. Every tab opens with a `ky-page-head` (one `h1`, a one-sentence lede, at most one `ky-page-action`); table sections stay flat on the page surface.
- Sign-in, user block, licence line, About dialog and page heads use ky-ui `shell.css` markup as written; product CSS stays off `ky-*` classes and only re-aliases `--ink` (the local surface name) to secondary text inside them. The About dialog embeds `LICENSE.txt` verbatim (`TestAboutDialogCarriesTheLicence`), and `/api/readiness` carries `version` for its pill. Sign-in keeps the first-run `initial-admin-password` hint as one `.ky-auth-help` line.
- `revealTab` in `static/js/app.js` scrolls only the navigation region to expose the active destination, including after Overview links and viewport changes. Keep both axes: desktop navigation can scroll vertically in short windows.
- Settings, Appearance holds KyCalendar's pair picker: six pair cards, each with Match system / Light / Dark (a ✓ before the selected one), as one native radio group; the sign-in screen offers the same choices as a select. The standalone ceremony page has the same wordmark and a Back to console link, and uses the existing saved/system theme without a compact dropdown. `static/js/theme.js` runs as a classic head script after generated `ky-ui/themes-browser.js` to apply saved choice before first paint; it builds the pair cards after `DOMContentLoaded`. Preserve `kyrecovery-theme` (`system`, `light`, `dark`, a pair ID or a half ID; removed IDs fall back to `system`) and browser-local storage. Local `--ink` names the surface; keep the Appearance text-variable override scoped to the picker.
- Buttons and inputs consume shared 40px control sizing and 8px radii. Native HTML dialogs contain keyboard focus, close on Escape, and return focus to their trigger (or the narrow-screen Settings section link). Dialog bodies scroll independently while titles and footer actions stay visible. `tests/browser/suite-ui.spec.mjs` covers navigation geometry, phone action sizing and dialog keyboard boundaries. Overview shows evidence rows for backup freshness, key and quorum, and independent copies, each with an explicit state (Current, Needs attention, Missing, Failing, Unavailable) and one next action; the key row leads until a current recovery key exists, and the most severe row (Missing/Failing, then Needs attention) gets the primary button. No row claims a verified restore.

- The phone ledger presents every event field as a flat labelled entry; the desktop keeps the table. Both renderers use the existing HTML escaper for ledger data. Retention keeps Save at its section heading and preserves the complete policy in native disclosure. Empty Restore controls stay hidden until a service is available.
- Overview facts (capsules stored, custodians of record, audit ledger append state) are one compact line under the evidence; phones stack them.
- Capsule detail rows offer Verify capsule only to operators and admins; it sends the protected POST, disables during work and reports failures in `#capsules-status`.
- Capsule rows (~44px) lead with service and deposit time (relative, full date in the tooltip), then size, status (Stored until the verify sweep says Verified or Corrupt) and a short ID with a copy button; Download is an icon link with an accessible name. Digest, payload hash, quorum and key open in a detail row. Row actions elsewhere appear on hover or focus.
- State pills are ky-ui `.ky-status` (`kyStatus` in `app.js`): danger for corrupt, missing, scan errors and failures; warning for stale, never, pending codes and other findings; success for ok, current, paired, active and verified; neutral for stored, pending first backups, revoked and settings such as Manual. Never style state with the accent or a button class.
- Backups' freshness history (`historyRow`) draws one row per service from the report's bounded `runs` (newest `backupstatus.HistoryRuns`). Bars are gaps per source against interval + 10%, the server's stale line. The caption and the row summary take freshness from the server's per-source states (`freshnessLine`): while any source is corrupt, missing, never or stale, every source is named worst first, so a fresher "Last" figure never sits beside a Stale pill. `scripts/test-overview.mjs` checks the tones, the bound, the caption and escaping. Retention controls live in a padded panel body, with three columns on desktop and stacked fields on mobile.

## Operator documentation

`INSTALL.md` is the root-owned standalone entry point. When installation prerequisites, bootstrap, persistence or verification change, update it together with `README.md` and the linked operator guides.


## README and topic guides

Keep `README.md` as the concise product overview and navigation. Detailed procedures live in `docs/CEREMONY.md`, `docs/DEPOSITS.md`, `docs/INTEGRITY-AND-AUDIT.md`, `docs/RETENTION.md`, `docs/RECOVERY-AND-SECURITY.md`, `docs/BACKUP-STATUS.md`, `docs/OPERATIONS.md`, `docs/VERIFYING-RELEASES.md`, `docs/ASSURANCE-CASE.md`. Update the owning topic guide and preserve README links when a procedure changes. Commands in these guides run from the repository root.

## Strong-key configuration

- `GODEBUG=fips140=on` selects the supported process TLS profile. Existing Compose `env_file` forwards it from protected .env; preserve the COMPOSE_FILE chain and other environment settings.
- Outbound TLS keeps Go's default hybrid post-quantum key exchange (`X25519MLKEM768`). `scripts/check-pqc-tls.sh` (wired into CI's `security` job) refuses `CurvePreferences` in non-test Go code and `tlsmlkem` overrides in non-test code, `go.mod`, workflows, Dockerfiles and Compose files, and runs `TestOutboundPQTLSHandshake` (`pqtls.RequireHybrid`) in both default and `GODEBUG=fips140=on` modes.
- The restic overlay pins a verified rest-server image with hybrid TLS defaults. `scripts/rest_server_tls_test.go` guards its digest/TLS options and tests default Go handshakes offline in both process modes through `check-pqc-tls.sh`. A pin change requires inspecting the binary's Go version and embedded defaults, updating `docs/STRONG-CRYPTO.md`, and running `scripts/verify-restic-overlay.sh` (Docker and Go) for real-image negotiation and existing backup/isolation checks; Go >= 1.24 alone is insufficient.
- Both shared account-relative and retained absolute-directory SFTP require `ssh.SupportedAlgorithms()`, strong host/client/CA keys and SHA-2 RSA user signatures. Preserve pins, paths, object names, transfer budgets and staging cleanup. The compatibility policy stays local until the offsite API represents those destination shapes.
- Every OIDC login requires a verified ID token; no userinfo-only fallback. The private bounded JWKS boundary matches the verifier's envelope/member parsing and refuses all RSA members below 2048 bits and redirects. `TestOIDCSigningKeyFloor` covers real signatures, case variants and retained caching in both process modes. Configured discovery/endpoints require direct HTTPS and no redirects; preserve connect-time destination restrictions and upstream claim/rotation checks.
- Under the process profile, target tests/transfers refuse SMB/NTLM and S3 signing secrets below 16 bytes before dialing. Retain records and local capsules and report failed syncs through existing audit/history paths. Normal mode keeps explicit SMB compatibility with the risks in SECURITY/STRONG-CRYPTO and the selection warning.
- Required verification includes the full ordinary `-race` suite, the full `GODEBUG=fips140=on` suite, Samba fixtures in `go-smb` (ordinary `-race` and `GODEBUG=fips140=on`), the existing fuzz counts, reproducible ceremony/WASM and Node checks, Docker/CLI checks, unchanged key/data smoke and existing restic overlay proof. Never weaken the server decrypt guard; no server code opens or re-seals product capsules.
