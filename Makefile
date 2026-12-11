# Build-time tooling only; the runtime is the single Go binary (slo.md).
TEMPL ?= templ
BIN   ?= bin/market
# TAGS=headless builds the market without the admin panel (make build TAGS=headless)
TAGS  ?=

.PHONY: help all generate design uisem css editor editor-check ui8kit ui8px build build-headless test test-headless lint vuln smoke smoke-headless rehearse dev run verify ci clean

help:                ## list the targets
	@grep -hE '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | sed -E 's/:.*## /\t/' | expand -t 18

all: generate css editor build test

generate:            ## templ -> *_templ.go (app screens and the installed kit, from the repo root)
	$(TEMPL) generate

SKINS ?= default godudy storeee

DESIGN ?= ../market-design

design:              ## ui/design templ set + ui/styles/generated/design.css from a local ui8kit/market-design checkout (ADR-0034; bun install there once)
	go run ./scripts/designgen -src $(DESIGN)
	$(TEMPL) generate -path ui/design

uisem:               ## semantic kit CSS (ADR-0029): ui/styles/generated/*, .ui8px/patterns.json from ui/kit/compose/compose.json
	go run ./scripts/uisem

css: uisem           ## Tailwind v4: one stylesheet per skin -> internal/web/static/skins/<skin>.css (needs npm ci once)
	for s in $(SKINS); do npx --no-install tailwindcss -i ui/styles/entries/$$s.css -o internal/web/static/skins/$$s.css --minify || exit 1; done
	go run ./scripts/fontver

ui8px:               ## ui8px 8+4 gate (0.5.0 @ 7e5eb9a, max 0) on the panel views; screens report only
	scripts/ui8px.sh --screens

ui8kit:              ## reinstall the pinned UI8Kit templ kit from the registry
	scripts/ui8kit.sh

build:               ## bin/market (with the admin panel; TAGS=headless for none)
	CGO_ENABLED=0 go build -tags "$(TAGS)" -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/market

build-headless:      ## bin/market-headless (no admin panel)
	$(MAKE) build TAGS=headless BIN=bin/market-headless

test:                ## go test -race (TAGS=headless for the headless build)
	go test -tags "$(TAGS)" -race -count=1 -timeout 25m ./...

test-headless:       ## go test of the headless build
	$(MAKE) test TAGS=headless

lint:                ## gofmt, go vet (both builds), go mod tidy -diff
	@bad="$$(gofmt -l $$(go list -f '{{.Dir}}' ./... | grep -v /internal/ui8kit) | grep -v '_templ.go' || true)"; \
	  [ -z "$$bad" ] || { echo "gofmt needed: $$bad"; exit 1; }
	go vet ./...
	go vet -tags headless ./...
	go mod tidy -diff

vuln:                ## govulncheck on both builds (the deployed binary must be clean)
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest -tags headless ./...

smoke: build         ## scripts/smoke.sh on bin/market (fresh SQLite, fake-gateway purchase, API)
	scripts/smoke.sh $(BIN)

smoke-headless: build-headless ## scripts/smoke.sh on bin/market-headless
	HEADLESS=1 SMOKE_PORT=18094 scripts/smoke.sh bin/market-headless

rehearse: build      ## PocketBase import rehearsal (builds the PocketBase binary from 1536e70)
	scripts/rehearse/build-pocketbase.sh /tmp/pb-market
	scripts/rehearse-import.sh /tmp/pb-market $(BIN)

dev: build           ## local run on 127.0.0.1:8090: demo data, fake gateway, mail to files, managed API (scripts/dev.sh)
	scripts/dev.sh $(BIN)

run: build           ## local run on 127.0.0.1:8090 with data in ./storage/app (APP_ENV=local)
	APP_ENV=local ./$(BIN) serve --host 127.0.0.1 --port 8090

verify:              ## the local gate = CI on Linux/SQLite: hygiene + vet + race tests, lint, vuln, both smokes
	scripts/verify.sh
	go test -tags headless -count=1 -timeout 25m ./...
	$(MAKE) lint vuln smoke smoke-headless

ci: verify           ## alias of verify (PostgreSQL and Windows jobs run only in CI)

editor:              ## Solid EditorY island -> internal/web/static/editor/ (ADR-0031; needs bun)
	scripts/editor.sh

editor-check:        ## fail if committed editor assets are stale
	scripts/editor.sh --check

clean:               ## remove bin/
	rm -rf bin
