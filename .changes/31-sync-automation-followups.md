### ci(sync): close superseded drafts, filter automation accounts, enable auto-merge
- The sync workflow now comments on and closes an automation draft whose base is
  behind `main` when the fresh preview conflicts. Before this, such a draft
  blocked every later publish through the dedupe rule (draft #25 sat for three
  days); a draft based on current `main` is still left for review. The preview
  now emits `base` before its guards, which is what lets that rule tell the two
  apart — a `needs_review` run previously emitted no `base` at all.
- `tools/sitegen` treats known automation accounts as non-people even when the
  GitHub API does not type them `Bot` — `ImgBotApp` was listed in the people
  grid. The lookup is case-insensitive; covered by `TestIsAutomation`.
- `UPSTREAM_SYNC_AUTO_MERGE` is enabled, so a sync PR whose checks pass on the
  exact head and whose threads are resolved merges itself.
