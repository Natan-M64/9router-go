### Cache diagnostics

- Anchor prefix-cache memo fallback keys to the first user message when requests lack a session ID, preventing parallel conversations from colliding.
- Recover front-of-history rewrites only when a unique prior fingerprint shares the longest retained message suffix and stable system/tools fields; leave ambiguous parallel conversations unassociated.
- Preserve detection of real cache-prefix changes within the same conversation.
- Verified with focused race-enabled chat tests.
