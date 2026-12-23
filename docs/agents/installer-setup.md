## Installer setup

- `docs/INSTALLER_SETUP.md` owns common bundles, private live IPC, read-only checks,
  runtime inputs and remaining ceremony/composition gates.
- Exact managed administrator subjects, configuration, authority and native keyed
  audit/anchor commit in one SQLite transaction. Matching reruns do not write;
  revoked or missing retained authority is never repaired automatically.
- Managed OIDC requires verified issuer/subject bindings; no userinfo-only fallback,
  global-role grant or email promotion. Owned session bindings are checked live.
- Signed directory revisions/digests fence grant updates and session revocation in
  the same keyed audit transaction; capsules and paired products are retained. 422 means an event
  can never apply (`db.ErrDirectoryRefused`); any other failure is 503
  (`TestInstallerDirectoryAnswersTemporaryFailuresWith503`).
  So is this server's own setup, record (`db.ErrDirectoryState`) or credential missing or
  unreadable. Every 503 of the route goes through `directoryUnavailable`, which logs a fixed
  category, never the cause. The key is read once per request.
- `KYRECOVERY_DATA_DIR` must match the serve data directory; setup runs as `kyrecovery`. `defaultDataDir` gives every subcommand the same default, and `docker-compose.yml` pins it while passing `.env` through as an `env_file` (never `${VAR:-}` entries, which would blank an override's `env_file`). `TestComposeForwardsSettingsFromDotEnv` and `TestComposePublishesOnLoopbackByDefault` hold the compose contract; the port defaults to `${KYRECOVERY_BIND:-127.0.0.1}`.
- `KYRECOVERY_TRUSTED_PROXIES` owns forwarding trust for limits, G11 and cookie TLS;
  default empty, `/0` refused. Explicit secure-cookie configuration still wins.
- Installer setup never conducts the custodian ceremony or imports a recovery key.
