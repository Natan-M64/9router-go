### Harden OpenCode ACP file access

- The ACP worker's confined agent now denies `read` universally instead of
  by path. A path rule is matched against the name the caller supplies, so a
  symlink alias reached a credential file anyway — reproduced against
  opencode 2.5.1, where the selective rule blocked the direct name and let
  the same file through a symlink. A universal deny removes the tool from
  dispatch, so no resource name can reach it.
- The merged configuration now also reaches the CLI through
  `OPENCODE_CONFIG_CONTENT`, which loads above global and project
  configuration. A project-level `opencode.json` that tries to re-enable
  `read` therefore cannot restore it.
- The turn now also disables the CLI features that reach state outside it:
  session full-text search (it reads the shared session database, other
  clients' prompts included, and has no permission check of its own),
  machines, home memory and the project overlay. They are disabled in the
  highest-priority configuration document, so a project config cannot
  re-enable them.
- Only the gateway's own keys travel through the environment variable, so a
  large operator configuration cannot exceed the process environment's
  per-variable limit. Project configuration discovery is disabled for the
  turn, because the CLI merges MCP servers across documents instead of
  letting a higher-priority document remove one.
- Verified with the real CLI under a loopback-only sandbox: the synthetic
  marker stays out of the provider for the direct path, the symlink alias and
  the project-override case, while the declared MCP tool still executes.
