### CI

- Run the whole-module portability sweep per target in parallel, in its own job, instead of serially after `make cross`. The matrix reads `CROSS_TARGETS` from the Makefile through a new `print-cross-targets` target, and an aggregate `Portability sweep` check fails unless every target passes. Release artifact builds and their assertions are unchanged.
