### ci(sync): refresh one sync PR and allow opt-in auto-merge
- An open `sync/upstream-automation/*` PR is now refreshed in place: the workflow
  rebuilds the merge commit on the current base and force-pushes that branch,
  so a moving upstream produces one reviewable PR instead of a new draft per
  tick. Manual `sync/*` PRs are never rewritten and still suppress publication.
- `upstream-sync-automerge.yml` enables `--auto` merge for an automation PR once
  CI on its exact head passes, gated on `UPSTREAM_SYNC_AUTO_MERGE=true`. Drafts
  and moved heads are skipped; a blocked merge warns instead of failing.
- Auto-merge is off by default and still requires every branch rule (all
  required checks on the head, resolved threads).
- Verified with `actionlint`, `shellcheck`, and a classification test of the
  `gh pr list` output against automation, manual and unrelated branches.
