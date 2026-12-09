### Fixed

- Preserve `additionalProperties: false` on strict OpenAI and Codex tool schemas (`codex`, `openai`, `openai-*`, `openai-responses`) by skipping Gemini-only `SanitizeOpenAITools` cleanup in the fallback forwarding path.
