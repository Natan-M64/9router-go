### Record upstream sync 27 and the published image

- `docs/STATUS.md` now states sync 27 as shipped (`ff7e227c`), the GHCR tags
  published for it (`latest`/`main`/`sha-ff7e227`, amd64 + arm64) and the
  container boot check against `/api/version`.
- `README.md` no longer says the image waits for a first release: it documents
  that a manual dispatch from `main` publishes too, and how `latest` moves.
- Records the residual ACP confinement risk and the unanswered upstream
  request for a private security channel.