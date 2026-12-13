### CI

- Run the dashboard E2E suite as four concurrent shards inside the existing `Dashboard E2E` job. `E2E_PORT_OFFSET` gives each shard its own port band, applied to both gateway and fake-upstream ports in `web/e2e/harness.ts`, because several files declare the same port and `bun test` only runs them serially within one run. The check name is unchanged, so the branch ruleset is untouched. Measured locally: 256s serial to 68s for the four shards, with the same 181 tests across 71 files.
