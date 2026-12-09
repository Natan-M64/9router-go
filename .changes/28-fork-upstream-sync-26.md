### chore(sync): merge luqman-v1 upstream through `093e17a0`
- Integrate 140 upstream commits (613 files) from fork base `a5ac8549`. The
  automation draft #25 was based on an older base and had stopped on conflicts;
  it was closed and replaced by this sync.
- Conflict decisions: `CHANGELOG.md` kept at the fork; `release.yml` took
  upstream, which adopted the same `!cancelled()` dispatch fix and generalised it;
  the plan-badge e2e kept the fork's dynamic expiry date over upstream's literal;
  `db/connections.go` took upstream plus the fork-only atomic
  `UpdateProviderConnectionProjectID`; the jailbreak keyword master switch
  (handlers, routes in both tables, and the Svelte card) and the quota cache
  seeding were re-ported onto upstream's split files.
- Fixed the AutoClaw usage test for the new `fetchProviderUsage` signature.
- Verified: `go build`, `go vet`, `go test -count=1 ./...` (11,329 passing in 88
  packages), the integration suite, `bun test src scripts` (1,215), the svelte
  ratchet (0 errors), the plan-badge/codex-order e2e and `actionlint`.
- Restored the 25 `.changes` fragments the upstream release fold deleted, so the
  entries stay visible in `GET /api/changelog` even though the fork keeps its own
  `CHANGELOG.md`.
- Security: `RunWebFetch` (model-issued web tool) now applies the same preflight
  as `HandleWebFetch` — http(s) only and no private/link-local target — with a
  negative test covering loopback, the metadata IP and `file://`. Without it a
  prompt-injected model could reach the gateway itself while
  `ALLOW_PRIVATE_NETWORKING` is on.
