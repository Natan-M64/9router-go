### chore(sync): merge luqman-v1 upstream through `f2189094`
- Integrate five upstream refactor commits on top of `dae47c9c`: the Messages
  lane out of the chat handler (#1977), the Codex event converter (#1978), the
  token-limit resolver (#1979), and the rate limiter split into limit
  resolution, provider and IP scopes (#1980, #1981).
- `internal/middleware/ratelimit.go` conflicted with the split; the merge adopts
  upstream's new files and ports the fork's two per-IP fixes to `ratelimit_ip.go`
  (`"unknown"` sentinel skip) and the middleware call site (concurrency slot
  released by `defer`, including the key-admission refusal).
- Verified: `go build ./...`, `go test -count=1 ./...` (11,366 passing in 88
  packages), the integration suite, the middleware IP-limit tests and
  `actionlint`. `CHANGELOG.md` untouched.
