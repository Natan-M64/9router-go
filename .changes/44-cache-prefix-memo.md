### Cache diagnostics

- Anchor prefix-cache memo fallback keys to the first user message when requests lack a session ID, preventing parallel conversations from colliding.
- Preserve detection of real cache-prefix changes within the same conversation.
- Verified with focused race-enabled chat tests.
