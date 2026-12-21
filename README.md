# blinkenlite-webscale

Web interface for controlling RP2350 LED strips driven by [blinkenlite](https://github.com/Mstrodl/blinkenlite) anarchy-language patterns. Designed for ~1000 LEDs on a serial device, but works with any blinkenlite-compatible endpoint.

## What it does

- **Pattern gallery** — curated presets you can browse and edit
- **Live preview** — WASM-based anarchy interpreter renders in-browser as you type
- **Loop modes** — repeat, scroll left/right, shimmy; applied identically to preview and device output via a single composite-program composer
- **Device send** — streams frames to a physical strip over TCP using the unmodified `blinkenlite-cli` binary (argv-only exec, uuid temp filenames, input validation, orphan sweeper)
- **Preset CRUD** — save/load patterns; approval-gated writes ready for future auth layer
- **LLM seam** — optional OpenAI-compatible code generation, disabled by default

## Architecture

```
┌─────────────┐     ┌──────────────┐     ┌─────────────────┐
│  Browser    │────▶│  Go server   │────▶│ blinkenlite-cli │──▶ LED device
│  (React +   │◀────│  (embeds     │◀────│  subprocess     │   (TCP :1234)
│   WASM      │ SSE │   frontend)  │ SSE │  (streaming)    │
└─────────────┘     └──────────────┘     └─────────────────┘
       │                    │
       │  PostgreSQL        │  Embedded migrations
       └────────────────────┘
```

- **Frontend**: Vite + React + TS, Monaco editor, verbatim anarchy tokenizer from `anarchy_web/www`, rAF-coalesced canvas render loop
- **Backend**: Go 1.22+, pgx/v5 (pure-Go Postgres), embedded SQL migrations, graceful degradation when DB unavailable
- **Sender**: hardened subprocess manager — argv-only, uuidv4 filenames, atomic writes, concurrency cap, orphan sweep
- **Composer**: maps flat LED index x∈[0,1032) → (ROW,COL) with saturating-cast floor division; probe-verified against vendored `anarchy_core`

## Quick start

### Prerequisites

- Go 1.22+
- Node.js 20+ with corepack (`corepack enable`)
- Rust nightly toolchain (`rustup default nightly`) — needed only for building the CLI/WASM from source
- PostgreSQL 15+ (or Docker/Podman)
- A blinkenlite-compatible LED device (or skip device send for local dev)

### Build & run

```bash
# 1. Clone dependencies (anarchy + blinkenlite snapshots pinned in vendor-snapshots/)
make vendor

# 2. Build frontend + embed into Go binary
make web

# 3. Build server
make build

# 4. Set environment
export DATABASE_URL="postgres://user:pass@localhost:5432/blinkenlite?sslmode=disable"
export DEVICE_ADDR="192.168.1.100:1234"
export CLI_PATH="./vendor-snapshots/blinkenlite/target/release/blinkenlite-cli"

# 5. Run
./bin/webscale
```

Open http://localhost:8080.

### Environment variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | HTTP listen port |
| `DATABASE_URL` | *(required)* | PostgreSQL connection string |
| `DEVICE_ADDR` | `192.168.1.100:1234` | Default LED device address |
| `CLI_PATH` | `blinkenlite-cli` | Path to blinkenlite-cli binary |
| `DATA_DIR` | `./data` | Temp file storage for sends |
| `SEND_CONCURRENCY` | `1` | Max simultaneous device streams |
| `SEND_MAX_DURATION` | `0` (unlimited) | Kill stream after N seconds |
| `ALTCHA_ENABLED` | `false` | Gate mutations with Altcha proof-of-work |
| `ALTCHA_PEPPER` | *(random)* | HMAC secret for Altcha payloads |
| `LLM_ENABLED` | `false` | Enable LLM prompt mode |
| `LLM_ENDPOINT` | *(empty)* | OpenAI-compatible chat completions URL |
| `LLM_API_KEY` | *(empty)* | Bearer token |
| `LLM_MODEL` | `gpt-4o-mini` | Model name |

### Development

```bash
make test          # unit tests (fast, no external deps)
make test-integration  # requires TEST_DB=1 + running Postgres
make lint          # go vet + golangci-lint if available
make fmt           # goimports + gofmt
```

## Security model

The sender enforces strict input hardening (§4.3 of docs/PLAN.md):

- **No shell execution**: commands built as argv arrays, never interpolated into strings
- **UUID-only filenames**: user-supplied names never touch the filesystem; crypto/rand UUIDv4 generated server-side
- **Atomic writes**: temp file → rename, so partial files are never visible to the CLI
- **Address validation**: regex + net.SplitHostPort; rejects slashes, quotes, semicolons, control chars
- **Code limits**: ≤64 KiB, no NUL bytes
- **Orphan sweeper**: startup removes leftover `.anarchy` files older than 1 hour
- **Concurrency cap**: configurable limit prevents interleaved animations on one device

Altcha gating is additive: set `ALTCHA_ENABLED=true` and provide a pepper; the middleware wraps mutating routes without changing handler logic.

## Containerization

Multi-stage Containerfile produces a minimal runtime image:

```bash
podman build -t blinkenlite-webscale .
podman run -d -p 8080:8080 \
  -e DATABASE_URL=postgres://... \
  -e DEVICE_ADDR=host:port \
  blinkenlite-webscale
```

Compose file includes PostgreSQL service with healthcheck:

```bash
podman-compose up
```

## Project layout

```
├── cmd/server/main.go       # entrypoint, config loading, dependency wiring
├── internal/
│   ├── api/                 # HTTP handlers (healthz, config, presets, send)
│   ├── config/              # env-based configuration struct
│   ├── db/                  # pgx pool, embedded migrations, preset CRUD
│   ├── llm/                 # Generator interface + OpenAI-compatible impl
│   ├── sender/              # hardened subprocess manager + composite composer
│   └── web/                 # embedded static FS (built by make web)
├── web/                     # Vite + React + TS source
│   ├── src/
│   │   ├── views/           # Gallery, Editor
│   │   ├── components/      # MonacoEditor
│   │   ├── anarchy-syntax.ts # Monarch tokenizer (verbatim port)
│   │   └── workerRef.ts     # wasm module loader + lifecycle
│   └── public/wasm/         # prebuilt anarchy_web.wasm
├── migrations/              # embedded SQL (0001_init, 0002_seed_presets)
├── vendor-snapshots/        # pinned anarchy + blinkenlite repos
├── docs/PLAN.md             # full design doc with verified facts
├── Makefile                 # build, test, lint, vendor targets
└── Containerfile            # multi-stage podman/docker build
```

## Testing

All tests are hermetic by default (no network, no DB). Integration gates:

- `TEST_DB=1` enables database integration tests
- `TEST_COMPOSER_CORE=1` + `COMPOSER_HARNESS=<path>` verifies composed programs against real `anarchy_core`
- `TEST_DEVICE=1` runs a live send against a configured device

Run everything safe-by-default first:

```bash
go test ./...
```

Then opt into heavier suites per your environment.

## Design documents

- `docs/PLAN.md` — architecture, verified facts, security spec, phased delivery checklist
- `docs/SECURITY.md` — threat model, mitigation matrix (planned)

## License

TBD — aligns with parent blinkenlite project.

---

*Built for the ritsec.cloud community. Device testing courtesy of gido5731.*