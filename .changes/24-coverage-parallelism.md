### ci: cap coverage package parallelism for the timing test
- The coverage job now runs `go test -p 2` instead of the default package
  parallelism. `TestPatchScalesLinearly` measures wall-clock cost with
  `testing.Benchmark`; on a contended runner that measurement belongs to the
  neighbouring test binary, not the patcher. It failed once at ratio > 8 while
  passing locally even under `-coverpkg`.
- No assertion is relaxed and the test still runs in every job; the coverage job
  stays under the race-detector critical path.
