### docs(sitegen): describe automation accounts without claiming an API type
- The "Not listed" sentence claimed the GitHub API types every excluded account
  as `Bot`. That is true for `github-actions[bot]`, not for `ImgBotApp`, which is
  a GitHub App user account typed `User` and is excluded by the generator's
  automation list. The sentence now describes them as automation accounts and
  drops the inaccurate claim.
