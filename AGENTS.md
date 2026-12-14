# KyRecovery Server

KyRecovery Server is the self-hosted **blind store** for the Ky Suite (KySignOn, KyPassword, KyBookmarks, KyNotes, KyPost) and the busnes.app ecosystem. Products seal their own `.kycap` containers with `ky-primitives/capsule` and deposit the ciphertext here. The server holds no recovery private key, no Shamir share and no plaintext, and no code path in it decrypts a capsule.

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

- Keep this root file under 16 KB; put new detail in the child doc that owns it.

- Run a DOX pass for every meaningful change.
- Update nearest owning AGENTS.md when behavior, responsibilities, or verification changes.
## Verification

- See [`docs/agents/verification.md`](docs/agents/verification.md) for the repository checks and release gates.

## Child DOX Index

- `docs/agents/capabilities.md` — service responsibilities and key workflows; read before changing server behavior.
- `docs/agents/package-index.md` — package ownership; read before editing server code.
- `docs/agents/security-invariants.md` — security requirements; read before editing server code.
- `docs/agents/verification.md` — CI, release and local verification; read before changing checks or release workflows.
- `docs/agents/installer-setup.md` — installer configuration; read before changing installer integration.
- `docs/agents/browser-ui.md` — shared browser UI; read before editing dashboard assets.
- `docs/agents/theme-contract.md` — dashboard theme rules; read before changing browser UI.
- `docs/agents/operator-documentation.md` — operator documentation requirements; read before editing docs.
- `docs/agents/readme-and-topic-guides.md` — README and topic guide rules; read before editing docs.
- `docs/agents/strong-key-configuration.md` — strong-key configuration; read before changing cryptographic configuration.

- `docs/AGENTS.md` — mdBook manual, chapter ownership and documentation checks.
- `docs/STRONG-CRYPTO.md`: supported process/edge profile, strong key/algorithm rules, migration and explicit SMB compatibility limits; preserve data/keys and all destination mappings.
- `tests/browser/AGENTS.md`: disposable real-server dashboard/ceremony tests, test-only tooling and local fixture boundaries.
- `docs/ASSURANCE-CASE.md`: threat model, trust boundaries and weakness → counter → code table; update it in the same change when a trust boundary, security requirement or a listed code path moves.
- `docs/VERIFYING-RELEASES.md`: how users verify a release image and rebuild its binary; update it when `release-image.yml`, the Dockerfile's `go build` or the image layout changes.
- `CONTRIBUTING.md`: contribution process, test policy and the coding standard with the CI step enforcing each.
- `docs/INSTALLER_SETUP.md`: installer setup and runtime security contracts; read before changing setup, identity grants, signed directory or forwarded-header handling.
- `zero_code_pairing_handoff_spec.md`: the wire contract for pairing and deposit that this server exposes (`/api/pairing/generate`, `/api/pairing/claim`, `/api/backup/deposit`). A change here is breaking for every paired product; update their copies in the same change set.
- `docs/superpowers/specs/2026-10-07-backup-status-restore-ui-design.md`: backup status (capsules, read-only restic repositories, `/healthz` for kyPulse) and guided restore; read before touching the Backups tab or `/api/backups/*`.
