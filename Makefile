# Build-time tooling only; the runtime is the single Go binary (slo.md).
TEMPL ?= templ
BIN   ?= bin/market
# TAGS=headless builds the market without the admin panel (make build TAGS=headless)
TAGS  ?=

.PHONY: all generate design uisem css editor editor-check ui8kit ui8px build test run verify clean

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

build:
	CGO_ENABLED=0 go build -tags "$(TAGS)" -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/market

test:
	go test -tags "$(TAGS)" -race -count=1 -timeout 25m ./...

run: build           ## local run on 127.0.0.1:8090 with data in ./storage/app (APP_ENV=local)
	APP_ENV=local ./$(BIN) serve --host 127.0.0.1 --port 8090

verify:
	scripts/verify.sh

editor:              ## Solid EditorY island -> internal/web/static/editor/ (ADR-0031; needs bun)
	scripts/editor.sh

editor-check:        ## fail if committed editor assets are stale
	scripts/editor.sh --check

clean:
	rm -rf bin
