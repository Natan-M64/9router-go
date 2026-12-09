### ci(pages): publish the contributors roster through a pull request
- The Pages build regenerated `wiki/team.md` and pushed it directly to `main`.
  The `main-protection` ruleset requires a PR with the required checks, so the
  push was rejected (`GH013`) and the Pages run failed whenever the roster
  drifted.
- The workflow now pushes a `wiki/contributors` branch and opens (or reuses) one
  PR with `UPSTREAM_SYNC_TOKEN`; without the token it warns instead of failing
  the deploy. Verified with `actionlint`.
