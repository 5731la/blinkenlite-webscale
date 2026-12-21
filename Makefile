.PHONY: all build test lint vet image run-local web clean

GO      ?= go
PORT    ?= 8080

all: build

build:
	$(GO) build -o bin/webscale ./cmd/server

test:
	$(GO) test ./... -count=1

vet:
	$(GO) vet ./...

lint: vet
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run || echo "(golangci-lint not installed; vet passed)"

# frontend build (requires node/pnpm; outputs into internal/web/dist)
web:
	cd web && pnpm install --frozen-lockfile && pnpm run build
	rm -rf internal/web/dist && cp -r web/dist internal/web/dist

image:
	podman build -t blinkenlite-webscale:latest -f deploy/Containerfile .

run-local: image
	podman run --rm -p $(PORT):8080 \
		-e DATABASE_URL=$$DATABASE_URL \
		blinkenlite-webscale:latest

clean:
	rm -rf bin internal/web/dist