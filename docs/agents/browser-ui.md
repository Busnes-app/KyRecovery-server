## Shared browser UI

- Theme pickers use the Ky catalog from ky-ui 0.21.1. Keystone and Damson replace Ocean and Ky. Retired preferences fall back to the system setting.
- `internal/server/static/ky-ui/` is generated from Busnes-app/ky-ui, pinned by `VERSION` file hashes. Change shared colors, navigation states and storage helpers upstream, then run its consumer sync with an explicit worktree map; do not hand-edit vendored files.
- Products own layout, routes, saved choice keys and named palettes. Busnes aliases consume shared tokens; mark primary navigation with `ky-nav-item` while preserving current-page semantics.
- `index.html` is sent with `Cache-Control: no-cache`. The vendored `update.js` is not loaded: the page names no hashed assets for it to compare.
<!-- Source wording retained for the line-preservation proof; the active instruction below uses the repository-root working directory.
- Verify vendored files with `node internal/server/static/ky-ui/check-vendor.mjs` from this document's directory. Builds/CI run that check.
-->
- Verify vendored files with `node internal/server/static/ky-ui/check-vendor.mjs` from the repository root. Builds/CI run that check.
