# Develop

This page answers: how do I build, test and check Koncierge?

Koncierge is a Go binary (Go 1.27.5) with a Svelte web interface in `web/`, built into `web/dist` and embedded in the binary. Commands run under Linux.

## Build

```bash
make build   # the binary, bin/koncierge, with the embedded interface
make web     # rebuild the interface (npm ci, then npm run build)
```

## Verify

```bash
make check   # gofmt, go vet, go test ./..., build: the short one
make verif   # everything: the one command whose green means "ready"
```

`make verif` runs one phase after the other, under `nice`: `gofmt`, `go vet`, the Go tests in long mode, the Go tests under the race
detector in short mode, the interface check, the build, the browser tests, then the timing measures. A red phase does not stop the next ones (except the build). The
output of each phase is in `bin/verif/<phase>.log`, and the end is a table with one exit code. It takes the machine for itself and lasts
more than 90 minutes: run nothing beside it.

## Slow machines

Scale tests have time thresholds calibrated on a quiet machine. `KONCIERGE_TEST_SLOW` stretches them (a number of 1 or more). Put it in
`local.mk`, ignored by git:

```make
KONCIERGE_TEST_SLOW = 3
```

It loosens time thresholds only, never an assertion on behaviour. The full suite of scale tests must run alone, in series.

## Skipped tests

None is skipped for want of a case. Some are skipped for the environment, with the reason in `go test -v`: short mode, race detector,
heavy passes behind a variable, a missing Docker image, a Kafka version, system conditions.

## Acceptance on a bench

The acceptance tests run on a Docker bench of 12 brokers (`bench/`), with a traffic generator given by `KAFKABEAT`:

```bash
make banc-up       # starts the bench: it slows the machine down
make recette       # plays the acceptance passes
make banc-stop
make recette-complete   # every real pass, one verdict (about 6 hours)
```

Images are never pulled by a test: a missing one fails the pass that needs it, by name. `bash recette/pass-all.sh --dry-run` lists what would
play. Dedicated passes exist for security, the ecosystem, approvals and masking, metrics agents, Elasticsearch export and full disk.

## Dependencies

Run `make vulncheck` (`govulncheck ./...`) after each upgrade of a dependency. `make clean` keeps `bin/release-*` and `bin/measures.tsv`.

See also: [requirements](2-install/requirements.md), [REST API](reference/rest-api.md), [limits](1-understand/limits.md).
