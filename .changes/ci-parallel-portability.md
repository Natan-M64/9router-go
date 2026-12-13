### CI

- Run the whole-module portability sweep per target in parallel. The target matrix comes from `CROSS_TARGETS`, and an aggregate check fails unless every target succeeds. Release artifact builds remain unchanged.
