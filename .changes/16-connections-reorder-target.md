### fix(dashboard): the provider page's priority chevrons now move the row you clicked

- The provider page renders a tab-filtered list (`tabConnections`) while
  `swapPriority` indexed `providerConnections`, the unfiltered pool. With one
  row in the error tab above four active rows, clicking "down" on the first
  visible row reordered the hidden row and the visible order never moved;
  clicking twice restored it, so the pool looked frozen. The click now sends the
  visible neighbour's id and the server relocates the row into that slot
  (`SwapProviderConnections`), which is a swap when the two are adjacent.
  `direction` alone still works for callers that do not filter.
- `isLast` now compares against `tabConnections.length`, so the last visible row
  no longer offers a move that would cross into a hidden tab.
- The endpoint is accepted by the production router but was missing from
  `RegisterRoutes`, the table the dashboard tests mount, so it had no test at
  all. Both paths are registered there and pinned by a test that fails `404`
  without them.
- The response no longer carries the pool rows: they are hydrated with the
  stored upstream credentials, and both dashboard callers refresh through
  `GET /api/connections`. A `targetId` outside the provider pool is now a `400`
  rather than a `500` from the transaction.

Verified with `go test ./internal/db/ ./internal/handlers/dashboard/`,
`go build ./...`, the dashboard build, the svelte-check ratchet, and
`web/e2e/antigravityReorder.test.ts`, which drives the built binary in Chromium
with a hidden error-tab row and fails on the base client.
