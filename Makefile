.PHONY: all build test lint vet image run-local web clean compose compose-dev compose-down vendor-refresh

GO      ?= go
PORT    ?= 8080

all: build

build:
	$(GO) build -o bin/webscale ./cmd/server

test:
	$(GO) test ./... -count=1

# Integration tests (requires a live database; no services are started here).
# Usage: TEST_DB=1 DATABASE_URL=postgres://user:pass@host/db make test-integration
test-integration:
	@test -n "$$TEST_DB" || (echo "TEST_DB=1 required to run integration tests" && exit 1)
	@test -n "$$DATABASE_URL" || (echo "DATABASE_URL must be set" && exit 1)
	$(GO) test -tags integration -count=1 ./internal/db/

vet:
	$(GO) vet ./...

lint: vet
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run || echo "(golangci-lint not installed; vet passed)"

# frontend build (requires node/pnpm; outputs into internal/web/dist).
# Uses corepack-pinned pnpm@8 per repo convention; if the toolchain is
# unavailable it leaves the committed placeholder embed untouched.
web:
	@{ command -v pnpm >/dev/null 2>&1 || COREPACK_ENABLE_DOWNLOAD_PROMPT=0 corepack pnpm --version >/dev/null 2>&1; } \
		|| { echo "pnpm not available; leaving placeholder internal/web/dist in place"; exit 1; }
	cd web && COREPACK_ENABLE_DOWNLOAD_PROMPT=0 corepack pnpm install --frozen-lockfile && corepack pnpm run build
	@test -s web/dist/index.html || { echo "ERROR: web build produced no dist/index.html; keeping placeholder"; exit 1; }
	rm -rf internal/web/dist && cp -r web/dist internal/web/dist
	@test -s internal/web/dist/index.html || { echo "ERROR: embedded dist lost its index.html"; exit 1; }

image:
	podman build -t blinkenlite-webscale:latest -f deploy/Containerfile .

run-local: image
	podman run --rm -p $(PORT):8080 \
		-e DATABASE_URL=$$DATABASE_URL \
		blinkenlite-webscale:latest

clean:
	rm -rf bin internal/web/dist
compose: image
	podman-compose -f deploy/compose.yml up -d
	@echo "Site serving on http://localhost:$(PORT)"

compose-dev: image
	podman-compose -f deploy/compose.yml -f deploy/compose.dev.yml up -d
	@echo "Dev site serving on http://localhost:$(PORT) (host PG)"

compose-down:
	podman-compose -f deploy/compose.yml down
	podman-compose -f deploy/compose.yml -f deploy/compose.dev.yml down

vendor-refresh:
	bash scripts/refresh-vendor-snapshots.sh
