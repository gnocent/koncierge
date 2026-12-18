# Build and checks, meant for Linux or WSL. The web interface is built by
# `make web` into web/dist, which the Go binary embeds.

# local.mk, ignored by git, holds the settings of one machine (KONCIERGE_TEST_SLOW, see below).
-include local.mk

GO ?= go
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# The binary, moved by web/e2e/serve.sh so that parallel runs of the browser tests do not share it.
BIN ?= bin/koncierge
LDFLAGS = -s -w -X koncierge/internal/buildinfo.Version=$(VERSION)

# The factor by which a slower machine stretches the time thresholds of the scale tests (a number of 1 or more,
# read by the tests of Go only: no browser test needs it, measured in v19). The repository keeps 1, the threshold of a quiet
# machine; the factor of a machine is set in its local.mk (`KONCIERGE_TEST_SLOW = 3` on the development VM, an Epyc
# 7352) or on the command line (`make verif KONCIERGE_TEST_SLOW=1`).
KONCIERGE_TEST_SLOW ?= 1
export KONCIERGE_TEST_SLOW

.PHONY: check verif fmt vet test race build web web-check recette banc-up banc-stop tidy clean catalogue vulncheck

check: fmt vet test build

# The single verification command: fmt, vet, the long Go tests (without -race), the Go tests under -race in
# short mode, npm run check, the build, Playwright; one table of phases, one exit code (more than 90 minutes).
# Every phase is journaled in bin/verif/. It takes the machine for itself: run nothing beside it.
verif:
	nice -n 15 bash scripts/verif.sh

fmt:
	@out="$$(gofmt -l cmd internal recette 2>/dev/null)"; if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	$(GO) vet ./...
	$(GO) vet -tags bench ./recette/...

test:
	$(GO) test -count=1 ./...

# The race detector over everything, long tests included (slow; `make verif` runs it in short mode).
race:
	$(GO) test -count=1 -race ./...

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/koncierge

web:
	cd web && npm ci --ignore-scripts && npm run build

web-check:
	cd web && npm ci --ignore-scripts && npm run check

recette:
	$(GO) test -tags bench -count=1 -timeout 60m -v ./recette/...

# Every real pass of the list, one verdict (recette/pass-all.sh; about 6 h 15 measured, images already here). Options: make recette-complete ARGS="--dry-run".
.PHONY: recette-complete
recette-complete:
	bash recette/pass-all.sh $(ARGS)

# The catalogue of the screens (web/e2e/catalogue-v28.spec.ts): every screen at four widths in both themes, the pages whole, in
# captures/catalogue/ (out of git) with constats.json. It builds the front first (the binary embeds web/dist: restore it after, `git checkout
# web/dist && git clean -fd web/dist`, unless the build is wanted). Options: KONCIERGE_CATALOGUE_ONLY=<pattern on the names>,
# KONCIERGE_CATALOGUE_WORKERS=<n> (4 by default: the tests only read), KONCIERGE_E2E_PORT_BASE=<port> beside another run.
KONCIERGE_CATALOGUE_WORKERS ?= 4
catalogue:
	cd web && nice -n 5 npm run build
	cd web && KONCIERGE_CATALOGUE=1 nice -n 5 npx playwright test e2e/catalogue-v28.spec.ts --workers=$(KONCIERGE_CATALOGUE_WORKERS)

# The Docker bench is heavy on a workstation: up for an acceptance run, stopped after.
banc-up:
	bash bench/up.sh

banc-stop:
	-pkill -f "[k]c-harness"
	docker compose -f bench/compose.yaml stop

tidy:
	$(GO) mod tidy

clean:
	find bin -mindepth 1 -maxdepth 1 ! -name 'release-*' ! -name measures.tsv -exec rm -rf {} + 2>/dev/null || true

vulncheck:
	govulncheck ./...
