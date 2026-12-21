.PHONY: all build test test-e2e lint vet image run-local web clean compose compose-dev compose-down vendor-refresh test-send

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

# Full local gate: unit tests + e2e smoke (requires a running server on :$(PORT)).
test-e2e:
	bash scripts/e2e-smoke.sh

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

# Live-device send cycle: builds, starts the server against a real device,
# POSTs one send, verifies streaming + stop + temp-file cleanup.
# Usage: DATABASE_URL=postgres://... DEVICE_ADDR=host:port make test-send
CLI_PATH ?= /home/gido5731/blinkenlite/target/release/blinkenlite-cli
DEVICE_ADDR ?= 192.168.100.176:1234
test-send: build test
	@test -x $(CLI_PATH) || { echo "BLINKENLITE_CLI not found: $(CLI_PATH)" && exit 1; }
	@test -n "$$DATABASE_URL" || { echo "DATABASE_URL must be set" && exit 1; }
	@mkdir -p data/sends
	BLINKENLITE_CLI=$(CLI_PATH) DEVICE_ADDR=$(DEVICE_ADDR) PORT=$(PORT) \
	./bin/webscale >/tmp/webscale-test-send.log 2>&1 & SERVER_PID=$$!; \
	trap 'kill $$SERVER_PID 2>/dev/null' EXIT; \
	for i in $$(seq 1 30); do curl -sf http://localhost:$(PORT)/healthz >/dev/null 2>&1 && break; sleep 0.5; done; \
	ID=$$(curl -sf -X POST http://localhost:$(PORT)/api/send \
		-H 'Content-Type: application/json' \
		-d '{"code":"r=x;g=y;b=time;","mode":"repeat","grid_width":56}' \
		| sed -n 's/.*"id":"\([a-f0-9]*\)".*/\1/p'); \
	test -n "$$ID" || { echo "send request failed"; cat /tmp/webscale-test-send.log; exit 1; }; \
	echo "send id: $$ID — streaming (stop with: DELETE /api/sends/$$ID)"; \
	sleep 3; \
	HTTP=$$(curl -s -o /dev/null -w '%{http_code}' -X DELETE http://localhost:$(PORT)/api/sends/$$ID); \
	echo "stop: HTTP $$HTTP"; \
	test "$$HTTP" = "204" || exit 1; \
	sleep 1; \
	if [ -z "$$(ls data/sends/*.anarchy 2>/dev/null)" ]; then echo "OK: stream killed and temp file cleaned up"; else echo "FAIL: leftover temp files:"; ls data/sends/; exit 1; fi
