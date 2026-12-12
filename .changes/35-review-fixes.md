### Fix dashboard, media and ACP issues from the sync review

- `tools/sitegen`: `imageSize` no longer panics on a RIFF/WEBP header
  truncated before the deepest branch's offset; the WebP branch checks the
  header length before indexing it.
- `internal/acp/opencode`: a turn that ends with no answer text and no tool
  call now returns `ErrStall` instead of reporting an empty success, so the
  router can fail over. Banner detection matches the start of the text as a
  whole word, so an answer that discusses rate limits is no longer
  misclassified as a refusal.
- `internal/handlers/chat`: the proxy-pool walk tolerates a request without a
  context instead of panicking in the settings read. A live catalogue's own
  limits now outrank the catalog-by-prefix fallback, matching the documented
  precedence.
- `internal/handlers/media`: `handleHFImage` returns a typed status error
  instead of writing the failure response itself, so a failing HuggingFace
  combo member lets its siblings run while the single-model path still
  answers with the lane's own status.
- Dashboard: saving the provider section order folds the visible reorder back
  into the saved order, so a filter or a later page no longer drops off-page
  providers. The model probe reports the gateway's `testedAt`, so the stale
  chip compares two server clocks instead of the browser's.
