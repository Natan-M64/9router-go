### chore(sync): merge luqman-v1 upstream through `6ccaeb60`
- Integrate 229 upstream commits (821 files) from fork base `b892b8fb`: the
  dashboard API client and views split into domain modules, the media handler and
  provider error-classification splits, the coverage build fix (#1767), AutoClaw
  credits, the tunnel watchdog, session-timeout honouring, and the removal of the
  OpenWrt package/LuCI/opkg feed (#1776).
- The fork follows upstream on OpenWrt: `openwrt/`, `tools/ipkbuild`, the opkg
  feed and VM workflows are removed. The fork had no changes of its own there.
- Fork features were ported onto upstream's new files rather than reverted:
  the Antigravity auto-disable inside the generalised account-ban branch, the
  `BaseURL == ClaudeMessagesURL` condition, cache anchoring for every Anthropic
  body, the prompt-cache-break telemetry as typed row fields, billing
  classification in `applyUsageStatsTotals`, the DeepSeek wire-name mapping in
  `transform_reasoning.go`, the `targetId` connection reorder, and the jailbreak
  `InUse`/`RunManual` passes.
- Coverage returns to a dedicated job with `-coverpkg=./...` (upstream #1767);
  the shard-profile merge cannot coexist with that flag. The suite stays sharded
  for wall time.
- Verified: `go build ./...`, `go vet ./...`, `go test -count=1 ./...` (11,366
  passing in 88 packages), `bun test src scripts` (1,195), `bun run build` and
  the svelte-check ratchet (0 errors). `CHANGELOG.md` untouched; `VERSION`
  follows upstream at `1.9.18-exp.11`.
