### Upstream sync 28

- Integrate merged upstream changes through `d7c7e245`, while retaining the fork's OpenCode ACP hardening, catalog choices, changelog fragments and existing CI gates.
- Correct missing-column PostgreSQL imports and scope model health resets so an account-wide cooldown remains intact. Add PostgreSQL differential coverage and preserve other platforms' process identity checks while fixing Darwin PID lookup.
- RTK now returns commandless tool output byte-for-byte when no filter changes it, avoiding no-op JSON re-serialization; `changed` is true only after an actual content transformation.
- Capabilities gain a tri-state `ToolsDeclared`, so a row that declares `tools:false` (upstream's image-only models) keeps that verdict through the merge instead of inheriting the default's tool support.
- Upstream OpenCode ACP isolation remains a defense in depth, not an operating-system sandbox; avoid production routing to this provider until that risk is addressed.
