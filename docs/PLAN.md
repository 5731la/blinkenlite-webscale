# blinkenlite-webscale — Plan v2

## Goal

A web interface for controlling ~1000 WS2812 LEDs on RP2350 hardware running
anarchy-language programs. Users pick patterns from a gallery, edit/upload raw
anarchy code with a live WebAssembly preview, save presets (Altcha-gated), and
send programs to the device over TCP. LLM mode is defined but disabled behind
a flag. Server in Go, database in PostgreSQL, containerized for podman/docker.

---

## 1. Verified facts (probed, not assumed)

| Fact | Evidence |
|------|----------|
| Device speaks TCP :1234, reads 3096-byte RGB frames (3 × 1032 px), ACKs 1 byte per frame | `blinkenlite-firmware/src/main.rs:100-130`; live test at 192.168.100.176:1234 accepted 200 frames @ ~30 Hz, all ACKed `0x00` |
| `blinkenlite-cli send <DEVICE> single <FILE>` works with arbitrary paths (no cwd trickery needed) | Live run exit 0 against device; source `blinkenlite-cli/src/main.rs:83-114` takes `PathBuf` arg |
| The *other* repo's `anarchy_cli` hardcodes `./input.anarchy` and is NOT the right tool | `anarchy/anarchy_cli/src/main.rs:11` |
| `anarchy_core` requires **nightly** (`#![feature(try_trait_v2)]`) | stable `cargo check` fails E0554. Host rustup default is now **nightly** (set per user request; rustc 1.103.0-nightly), so plain `cargo build` works in both repos |
| `wasm-pack build` of `anarchy_web` produces a 256 KiB wasm pkg from clean checkout under the nightly default | clean clone + `wasm-pack build --release --target web` → `pkg/anarchy_web_bg.wasm` 256K |
| Anarchy semantics: runtime vars `x, y, time, random`; writers `r, g, b`; fns `sin cos tan asin acos atan abs sqrt log len`; `repeat(i until N)`; user functions; tuples/indexing; comments `//`; no IO/syscalls | `anarchy_core/src/anarchy.pest` + `lib.rs:436-727` |
| Existing wasm preview renders a 100×100 image via `parse(code)` + `execute(image, w, h, time, random)`; LED strip maps x→pixel index (CLI does exactly this: `anarchy.rs:48-51`) | `anarchy_web/src/lib.rs:176-243`, `blinkenlite-cli/src/anarchy.rs:48-51` |
| Postgres 15–18 clusters installed locally (all down); can start one for dev | `pg_lsclusters` |
| Device test socket returns no visual feedback but accepts/ACKs frames | user statement + live test |

### Consequences that shape the design

1. **Preview runs entirely in-browser** (WASM). The server never executes
   user code for rendering — no sandboxing problem for previews.
2. **Device sends reuse `blinkenlite-cli` as an unmodified subprocess.** The
   server writes uploaded code to a temp `.anarchy` file and spawns
   `blinkenlite-cli send <addr> single <tmpfile>`. Zero changes to blinkenlite.
3. **Toolchain**: nightly is the rustup default on this host, so local builds
   need no `+nightly` flags. Container stages still pin nightly explicitly for
   reproducibility (the base image won't inherit the host default).

---

## 2. Architecture

```mermaid
graph LR
  subgraph Browser
    UI[SPA: gallery / editor / presets]
    WASM[anarchy_web.wasm worker]
    CANVAS[Canvas preview 100x100]
    ALTCHA_W[altcha widget]
  end
  subgraph Container
    GO[Go HTTP server]
    DB[(PostgreSQL)]
    CLI[blinkenlite-cli subprocess]
  end
  DEV[RP2350 device :1234]
  LLM[OpenAI-compatible endpoint<br/>stubbed]

  UI -->|REST JSON| GO
  UI -->|POST…JSON| ALTCHA_W
  UI --- WASM
  WASM --> CANVAS
  GO --> DB
  GO -->|exec| CLI
  CLI -->|TCP frames+ACK| DEV
  GO -.->|future| LLM
```

### Decisions (user-confirmed)

| Decision | Choice |
|----------|--------|
| Execution model | Wrap `blinkenlite-cli` subprocess for device sends; in-browser WASM for preview |
| Device delivery | "Send to device" button → server-side TCP to configurable address |
| Database | **PostgreSQL** (per user instruction, supersedes earlier SQLite idea) |
| Altcha | Gates mutating actions only (save preset, upload/run-on-device, LLM). Browse/read open. Easy to put behind auth later. |
| LLM | Interface defined, `LLM_ENABLED=false` default → 501 + message. Stub seam for future OpenAI endpoint. |

---

## 3. Repository layout

```
blinkenlite-webscale/
├── cmd/server/main.go            # flags/env, wiring, graceful shutdown
├── internal/
│   ├── config/config.go          # env-driven config struct
│   ├── api/
│   │   ├── router.go             # chi mux, middleware chain
│   │   ├── presets.go            # CRUD handlers
│   │   ├── send.go               # device-send handler (subprocess)
│   │   ├── llm.go                # stub/real LLM handler
│   │   └── altcha.go             # challenge generation + verification middleware
│   ├── db/db.go                  # pgx pool, migrations (embedded SQL)
│   ├── llm/client.go             # interface + disabled impl + OpenAI-compat impl
│   └── sender/sender.go          # spawn blinkenlite-cli, lifecycle, timeout
├── web/                          # frontend source (Vite build → embed)
│   ├── src/{main.tsx, components/, styles/}
│   └── public/wasm/             # anarchy_web pkg copied at build time
├── migrations/                   # 0001_init.sql ...
├── deploy/
│   ├── Containerfile             # multi-stage podman/docker compatible
│   ├── compose.yml               # app + postgres
│   └── compose.dev.yml           # local dev override
├── Makefile                      # build/test/lint/image targets
├── go.mod / go.sum
└── README.md
```

Everything lives under `/home/gido5731/blinkenlite-webscale` (empty git repo
already initialized with remote). No modifications to `/home/gido5731/anarchy`
or `/home/gido5731/blinkenlite`.

---

## 4. Backend (Go)

### 4.1 API surface

| Method | Path | Altcha | Description |
|--------|------|--------|-------------|
| GET | `/healthz` | – | liveness |
| GET | `/api/presets` | – | list `{slug,name,tags,mode,grid_width}` |
| GET | `/api/presets/{slug}` | – | full preset incl. code + mode/grid metadata |
| POST | `/api/presets` | ✓ | save preset `{name,code,tags,mode?,grid_width?}` |
| PUT | `/api/presets/{slug}` | ✓ | update preset |
| DELETE | `/api/presets/{slug}` | ✓ | delete preset |
| POST | `/api/send` | ✓ | `{code,mode?,grid_width?,composed?,device?}` → compose if needed, exec CLI stream, SSE progress; Stop via `DELETE /api/sends/{id}` |
| GET | `/api/sends` | – | list active sends `{id,device,started_at}` |
| DELETE | `/api/sends/{id}` | – | stop an active send (kills subprocess) |
| POST | `/api/llm` | ✓ | `{prompt}` → 503 when disabled; else proxy to configured endpoint |
| GET | `/api/config` | – | public client config: altcha enabled, default device addr, llm enabled, grid defaults |
| GET | `/api/altcha-challenge` | – | issue signed challenge payload |

Design notes:
- Router: `chi` (idiomatic, small). Middleware: request-id, logging, recovery,
  Altcha gate as a wrapper on mutating routes.
- All JSON; errors as `{"error": {"message": ..., "details": [...]}}`.
- Rate limits: global middleware (token bucket per IP) so uploads/sends can't
  be spam-flooded even before Altcha exists.

### 4.2 Preset storage (PostgreSQL)

```sql
CREATE TABLE presets (
  id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  slug       TEXT UNIQUE NOT NULL,          -- url-safe, used in URLs
  name       TEXT NOT NULL,
  code       TEXT NOT NULL,
  tags       TEXT NOT NULL DEFAULT '',      -- comma-separated, simple for v1
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

- Driver: `jackc/pgx/v5` (pure Go, no cgo → trivial cross-compile/container).
- Migrations: embedded `migrations/*.sql` applied at startup in order, tracked
  in `schema_migrations` table. Idempotent, no external tool needed.
- Approval hook for later: presets table gains `approved BOOLEAN DEFAULT true`
  plus a `pending` queue view; the Altcha gate already funnels every write
  through one place (`api.presets.create/update/delete`), so adding an approval
  column + admin endpoint touches only that file. Documented in README.

### 4.3 Device send (`internal/sender`)

Contract verified live (§1): `send <DEVICE> single <FILE>` streams an
**infinite** frame sequence (one 3096-byte RGB frame per ~33 ms, one ACK byte
per frame) until the client disconnects or errors. There is no "play once and
finish" mode for `.anarchy` files — sending means *start a stream* and *stop
it later*. Stop = kill the subprocess (socket closes; device drains its ring
buffer and returns to listener state).

Implementation:

1. Code validation: browser-side wasm parse gives instant feedback; server does
   not re-implement the parser. The CLI reports parse failures on stderr; relay
   those messages. Optionally pre-validate headlessly via the same wasm
   `parse()` if a fast-fail path is wanted later.
2. Write code to `$DATA_DIR/sends/<uuid>.anarchy` (uuid filename only; size
   cap 64 KiB).
3. Spawn `blinkenlite-cli send <addr> single <path>` via `exec.CommandContext`.
   No default timeout: infinite animation is the normal case. Optional
   `SEND_MAX_DURATION` kills the stream after N seconds. Kill child on client
   disconnect or explicit stop request.
4. Relay stdout/stderr lines to the client via SSE on the same request
   (`text/event-stream`), including exit status.
5. Device address: from request body if provided, else `DEVICE_ADDR` env
   default. Format-validated as `host:port` before exec; `exec.Command` array
   args only — no shell, no injection surface.

Concurrency: cap simultaneous device sends (config, default 1) — interleaving
two animations on one device would be garbage. Requests beyond the cap get 429
with Retry-After.

**Send security hardening (no shell escapes, enforced naming):**
- Exec is `exec.Command` with an argument array — never a shell, never string
  interpolation into a command line. No user value ever reaches a shell context.
- Device address: parsed with `net.SplitHostPort`; must be a literal IP or a
  hostname matching `^[A-Za-z0-9.\-_:]+$` with port 1–65535. Reject else 400.
  Passed as a single argv element.
- Filename enforcement: the server NEVER uses a client-supplied filename for
  the animation file. Server generates `<uuid>.anarchy` (crypto/rand UUIDv4)
  under `$DATA_DIR/sends/`; path = fixed dir + generated name only. Client
  `name` fields are display-only metadata in the DB, never touch the filesystem.
- Content sanitization: code rejected if >64 KiB or containing NUL bytes;
  otherwise opaque data written atomically (`write → rename`) so a partial file
  is never visible to the CLI. File mode 0600, dir 0700. Deleted after the
  stream ends (success/error/stop); startup sweeper removes orphans >1h old.
- SSRF note (documented, accepted for LAN use): an Altcha-passing client can
  direct sends at any `host:port`. Mitigations: optional `SEND_ALLOWED_CIDRS`
  whitelist env (default none), per-IP rate limiting, no redirects followed.
- Child hygiene: bounded stdout/stderr relay buffers; child killed on parent
  exit (process group); CPU bounded by the single-stream concurrency cap.

### 4.4 Loop modes & coordinate model (requirement #1, core design)

The user wants patterns selectable **and** loopable in user-selectable ways:
repeat-in-place, scroll-left, scroll-right, shimmy back-and-forth. This cannot
be delegated to the CLI (no transform concept; it evaluates the file's program
forever) nor by post-processing frames in Go (would require reimplementing the
interpreter). The design satisfying both the capability and "wrap, don't
reinvent":

**Composite programs.** A *pattern* is an anarchy program authored in 2D space
(vars `x ∈ [0,W)`, `y ∈ [0,H)`; writes `r,g,b`). The site composes it with a
generated **wrapper prologue** into a standalone anarchy program whose free
variable is the flat LED index `x ∈ [0, 1032)` — lowercase, because `x` is the
one runtime identifier the CLI registers and sets per pixel
(`blinkenlite-cli/src/anarchy.rs:38-54`; there is no `X` in the language). The
prologue computes the mode transform and **overwrites `x`/`y` in place**, so
the pattern body below reads mapped coordinates unchanged:

```
// generated prologue per selected mode (all via existing ops):
ROW  = (x / W) & 1023;      // floor(x/W): there is no floor(), but the `&`
                            // operator casts f32→u32 (Rust truncation),
                            // yielding the integer part
COL  = x - ROW * W;         // x mod W
OFF  = (time * speed) % W;                  // scroll offset (fractional OK:
                                            // smooth sub-pixel scrolling)
SHIM = abs(((time * speed) % (W * 2)) - W); // triangle wave 0..W
x = <mode expression in ROW/COL/OFF/SHIM>;  // shadow the runtime vars…
y = ROW;                                    // …so the pattern sees mapped coords
// pattern statements then run against x, y, time, random, writing r,g,b
```

Notes: mask 1023 covers quotients up to 1031 (max useful W ≈ 1031); composition
validates `1 ≤ W ≤ 1024`. All intermediates stay non-negative by construction
(bitwise ops cast through u32; negatives would wrap — the mode table guarantees
non-negative operands).

Mode table (all expressible with existing language ops — `/ % ** sqrt abs sin
cos`, integer comparison; verified against `anarchy.pest` + evaluator):

| Mode | X′ | Y′ | Effect |
|------|----|----|--------|
| Repeat-in-place | `COL` | `ROW` | static x/y mapping; animates only via pattern's own `time` use |
| Scroll left | `(COL + OFF) % W` | `ROW` | pattern slides right→left across strip |
| Scroll right | `(COL + W - OFF) % W` | `ROW` | opposite direction |
| Shimmy | `COL ± SHIM` clamped | `ROW` | oscillating horizontal jitter |

`W` is a user-settable parameter (default 56; 1032/56 ≈ 18.4 rows — the
fractional last row repeats, documented and harmless). `H = ceil(1032/W)`.

**Why this works everywhere:**
- The composed program is valid anarchy parsed by the *same* `anarchy_core`
  the CLI uses. Sending = spawn the CLI on the composed file. No new runtime,
  no interpreter port.
- Preview parity is exact: the browser runs the *same composed program* through
  the same wasm module; the preview canvas maps LED index → `x=x%W, y=x/W`,
  i.e. the 2D authoring view of the identical computation the device sees.
  Preview ≡ device output by construction, so "scroll left" means the same
  thing in both.
- Composition is text assembly of the user's top-level statement block into the
  wrapper template (~50 lines of Go templating; v1 wraps the whole block
  verbatim, no AST surgery).

**API shape:** `POST /api/send {code, mode, gridWidth, device?}` where `code`
may be a raw pattern or an already-composed program (`composed=true` skips
wrapping). Presets store `{pattern_code, mode, grid_width}` separately so users
can re-mode a saved pattern without editing code.
### 4.5 LLM seam

```go
type Generator interface {
    Generate(ctx context.Context, prompt string) (code string, err error)
}
// disabledGen returns ErrLLMDisabled; always returned when LLM_ENABLED=false
// openAIGen posts chat/completions to LLM_ENDPOINT with LLM_API_KEY, system
// prompt containing anarchy grammar summary + examples, max_tokens cap.
```

Response when disabled: `503 {"error":{"message":"LLM mode is not configured"}}`.
When enabled: response includes generated code + a note that it's unreviewed;
the client must still "Run" it like any other user code (same guards apply).
Safety notes documented in README: prompt-length caps, output size caps, no
tool use, generated code treated exactly like uploaded code (same temp-file
send path, same resource limits).

### 4.6 Altcha

Server side: `github.com/altcha-org/altcha-lib-go` — generate payload at
`GET /api/altcha-challenge`, verify posted payload in middleware for each
mutating route. Config: `ALTCHA_ENABLED` (default false → pass-through),
`ALTCHA_PEPPER`, `ALTCHA_MAX_TIME`, difficulty knob.

Client side: `@altcha-org/core` + widget on forms. When `ALTCHA_ENABLED=false`
server ignores payloads entirely; the frontend simply doesn't render the widget
(config served via `GET /api/config`).

Auth-readiness: Altcha gating is isolated in one middleware; swapping to
session/JWT auth later = replace middleware + add login routes. Preset
approval (admin review) is a pure additive change (§4.2).

### 4.7 Config (env)

| Env | Default | Purpose |
|-----|---------|---------|
| `PORT` | `8080` | listen port |
| `DATABASE_URL` | `postgres://blinken:blinken@localhost:5432/blinkenlite?sslmode=disable` | pgx DSN |
| `DATA_DIR` | `./data` | temp send files |
| `BLINKENLITE_CLI` | `blinkenlite-cli` | CLI binary path |
| `DEVICE_ADDR` | *(empty)* | default device address for send |
| `SEND_MAX_DURATION` | `0` (unlimited) | optional cap; kills the stream after N seconds (programs are infinite by design — default is run-until-stopped, where stop = kill subprocess) |
| `MAX_CONCURRENT_SENDS` | `1` | device send concurrency cap |
| `ALTCHA_ENABLED` | `false` | gate mutations |
| `ALTCHA_PEPPER` | *(random per boot if empty)* | HMAC secret |
| `LLM_ENABLED` | `false` | enable LLM endpoint |
| `LLM_ENDPOINT` / `LLM_API_KEY` / `LLM_MODEL` | *(empty)* | OpenAI-compatible settings |

---

## 5. Frontend

### 5.1 Stack & structure

- **Vite + React + TypeScript** (matches existing anarchy www app's mental
  model; team familiarity beats novelty here). Built at image build time,
  output embedded into the Go binary via `embed.FS`.
- **Monaco editor** with the existing anarchy tokenizer (port `syntax.ts`
  verbatim from `anarchy_web/www/` — it's plain TS, no React coupling).
- **WASM loader**: `wasm-pack` output imported in a Worker; identical protocol
  to the existing `worker.ts` (parse → execute loop → draw messages), adapted
  to post frames to a `<canvas>` instead of SharedArrayBuffer plumbing.
  Preview canvas 100×100 scaled up via CSS; label explains it shows x/y space,
  real strip is 1032 px in a line.

### 5.2 Views

1. **Gallery** (home): grid of preset cards (name, tags, animated thumbnail
   rendered once by loading each preset into a tiny offscreen wasm instance —
   cheap, first-frame-only; fall back to static placeholder if slow). Click →
   editor with code loaded.
2. **Editor**: split pane — Monaco left, live canvas right. Toolbar: Run
   (re-parse + restart loop), Save Preset (Altcha form), Send to Device
   (modal: device addr prefilled from `/api/config`, Altcha, SSE progress
   readout), Copy Link (encodes code in `#code=` base64 fragment for sharing
   without server round-trip). Parse/runtime errors shown inline with the
   same error-location decoration logic as the existing App.tsx.
3. **LLM tab** (hidden when `LLM_ENABLED=false`): prompt box → generated code
   loads into editor as *unsaved draft*; explicit "Run" required.

### 5.3 Pattern picker & loop-mode UI (requirement #1)

The gallery IS the pattern picker: curated seed presets in
`migrations/0002_seed_presets.sql` (rainbow cycle, plasma, scanlines, sparkle,
gradient wash, the sphere-raytracer from `input.anarchy`, etc.), each stored
as `{pattern_code, mode, grid_width}` per §4.4 so any saved pattern can be
re-moded without editing code.

Editor toolbar gains a **Loop Mode** selector (Repeat / Scroll Left / Scroll
Right / Shimmy) plus a grid-width input. Selecting a mode re-composes the
current pattern client-side using the same wrapper template the server uses
(single source of truth: the template lives in one TS module, mirrored by the
Go composer; a contract test in CI asserts both produce identical output for
the same inputs). The preview canvas renders the composed program, so what the
user sees while toggling modes is exactly what the device will play.

Send flow: user picks pattern + mode → clicks Send → modal shows device
address (prefilled from `/api/config`), Altcha challenge if enabled → server
composes (if not already composed client-side and sent with `composed=true`),
spawns CLI, streams SSE progress. Stop button kills the stream.

---

## 6. Containerization

### 6.1 Containerfile (multi-stage, docker/podman compatible)

```dockerfile
# stage 1: wasm pkg (anarchy_core needs nightly; pinned inside image for repro)
FROM docker.io/library/rust:latest-bookworm AS wasm
RUN rustup default nightly && cargo install wasm-pack --locked
COPY anarchy-src/ /src/anarchy          # vendored snapshot of the anarchy repo
WORKDIR /src/anarchy/anarchy_web
RUN wasm-pack build --release --target web

# stage 2: blinkenlite-cli (also nightly-dependent via anarchy_core git dep)
FROM docker.io/library/rust:latest-bookworm AS cli
RUN rustup default nightly
COPY blinkenlite-src/ /src/blinkenlite  # vendored snapshot of blinkenlite repo
WORKDIR /src/blinkenlite
RUN cargo build --release -p blinkenlite-cli \
    && cp target/release/blinkenlite-cli /usr/local/bin/

# stage 3: frontend build
FROM docker.io/library/node:22-alpine AS fe
WORKDIR /build
COPY web/package.json web/pnpm-lock.yaml ./
RUN corepack enable && pnpm install --frozen-lockfile
COPY web/ .
COPY --from=wasm /src/anarchy/anarchy_web/pkg ./public/wasm
RUN pnpm run build

# stage 4: runtime
FROM docker.io/library/golang:1.27-alpine AS build
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /bin/webscale ./cmd/server

FROM docker.io/alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /bin/webscale /bin/webscale
COPY --from=cli /usr/local/bin/blinkenlite-cli /usr/local/bin/blinkenlite-cli
COPY --from=fe /build/dist /app/web/dist
ENV PORT=8080 DATA_DIR=/data
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/bin/webscale"]
```

Key points:
- **Vendoring strategy**: stages 1–2 copy snapshots of the two upstream repos
  (checked into `vendor-snapshots/` in this repo, pinned by commit SHA in
  README + a refresh script). This makes builds reproducible offline and
  avoids depending on github.com reachability mid-build. Upstream code is
  never modified; the snapshot is a pure copy (verified: CLI builds identically
  from a fresh clone).
- Alternative (documented in README): skip stages 1–2 and pull prebuilt
  `blinkenlite-cli` from the upstream GitHub Actions artifact + a checked-in
  wasm pkg. Slower iteration vs smaller image tradeoff; default is vendored.
- Alpine runtime needs no Rust/cgo (CGO_ENABLED=0; pgx is pure Go).
- Podman: `podman-compose up` works out of the box; add
  `--security-opt label=disable` hint in README for SELinux hosts.

### 6.2 Compose

```yaml
# deploy/compose.yml
services:
  db:
    image: docker.io/library/postgres:16-alpine
    environment:
      POSTGRES_USER: blinken
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:-blinken}
      POSTGRES_DB: blinkenlite
    volumes: [dbdata:/var/lib/postgresql/data]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U blinken"]
      interval: 5s
      retries: 10
  web:
    build: ..
    ports: ["8080:8080"]
    environment:
      DATABASE_URL: postgres://blinken:${POSTGRES_PASSWORD:-blinken}@db:5432/blinkenlite?sslmode=disable
      DEVICE_ADDR: ${DEVICE_ADDR:-}
      BLINKENLITE_CLI: /usr/local/bin/blinkenlite-cli
      ALTCHA_ENABLED: ${ALTCHA_ENABLED:-false}
    depends_on:
      db: {condition: service_healthy}
    volumes: [webdata:/data]
volumes: {dbdata:, webdata:}
```

Dev override (`compose.dev.yml`) points `DATABASE_URL` at a host postgres
(local clusters 15–18 exist, currently down; `pg_ctlcluster 18 main start`
works) for fast iteration without rebuilding.

---

## 7. Testing strategy

| Layer | What | Tool |
|-------|------|------|
| Unit | slug generation, preset validation, temp-file lifecycle, config parsing | `go test` |
| Integration | full CRUD against ephemeral postgres (`testcontainers-go` or dockerized pg in Makefile), send-handler with a fake TCP device server asserting frame length 3096 + ACK semantics, Altcha accept/reject matrix | `httptest` + real deps |
| Contract | the fake device server speaks exact firmware protocol (read 3096 B, write 1 B) — same as verified live above | custom, ~40 lines |
| E2E smoke | headless browser: load gallery → click preset → canvas draws non-zero pixels → save-preset flow (Altcha off) → send modal opens | Playwright |
| Hardware HIL | manual checklist against 192.168.100.176:1234 (socket reachable now; visual feedback unavailable per user, so success = exit 0 + ACK stream observed in server logs) | script |

Verification commands (run after every meaningful change, seconds-scale):
`make test` (unit+integration), `make lint`, `make e2e` (only when frontend
changes), `make image && make run-local` (full container smoke).

---

## 8. Phases

| # | Deliverable | Acceptance |
|---|-------------|------------|
| 1 | Repo skeleton: go module, config, healthz, embedded static serving, Makefile | `go build` + `curl /healthz` green |
| 2 | Postgres layer: migrations, preset CRUD, seed presets | integration tests pass against ephemeral pg |
| 3 | Frontend skeleton: Vite+React, gallery loads presets, Monaco + tokenizer ported | page renders, editor editable |
| 4 | WASM preview: pkg built, worker loop, canvas draw, error decoration | preset code animates in browser; parse errors show squiggle + message |
| 5 | **Composite program composer** (§4.4): wrapper template, mode math, TS↔Go contract test, client+server composition paths | composed programs parse via anarchy_core wasm for all 4 modes × sample patterns; TS/Go outputs byte-identical |
| 6 | Device send: subprocess sender with stop control, SSE progress, concurrency cap, temp-file hygiene | fake-device contract test passes (3096-B frames + ACK); live stream to 192.168.100.176:1234 runs until stopped, kill works cleanly |
| 7 | Loop-mode UI: selector, grid-width input, re-compose on toggle, preview parity | toggling modes visibly changes preview direction; sent stream matches preview computation |
| 8 | Altcha gating: middleware + widget + config endpoint | mutating endpoints 4xx without valid payload when enabled; transparent when disabled |
| 9 | LLM stub + safety docs | 503 when disabled; interface ready for endpoint drop-in |
| 10 | Containerization: Containerfile, compose, vendored snapshots, README | `podman compose up` → full E2E green inside container |
| 11 | Polish: rate limiting, structured logs, error pages, deployment docs | checklist §11 all ✓ |

Sequencing constraints: phase 4 depends on 3; phase 5 depends on 4 (needs wasm
parse path); phase 7 depends on 5+6; phase 10's build stages depend on 1's
vendoring decision. Everything else parallelizable.

---

## 10. Risks & mitigations

| Risk | Mitigation |
|------|------------|
| Nightly-Rust dependency breaks on toolchain updates | Pin nightly date in vendor snapshots + lockfiles; CI builds the image weekly to catch drift early |
| Infinite/long-running user code hangs a device stream | streams are infinite by design — explicit Stop button kills the subprocess; optional `SEND_MAX_DURATION`; server tracks orphaned children on shutdown |
| Preview ≠ device output (coordinate drift) | single composed-program path: both preview and device run the *same* generated program (§4.4); contract test pins TS/Go template equality |
| WASM memory exhaustion from pathological code (huge tuples via repeat) | Existing CLI/wasm have no guard; mitigate client-side: abort worker after N ms per frame + max code size; document that browser preview is best-effort while device output is authoritative |
| Postgres schema drift between dev containers | embedded migrations, single source of truth, `make db-reset` target |
| Altcha lib version churn | pin exact version; gate isolated in one middleware (swappable) |
| Concurrent sends corrupt device state | `MAX_CONCURRENT_SENDS=1` + mutex around send handler; queued requests get 429 with Retry-After |
| Snapshot drift vs upstream repos | refresh script prints diff vs pinned SHA; README documents the procedure; builds fail loudly if snapshot missing |

---

## 11. Definition of done (MVP)

- [ ] `git clone && make image && podman compose up` → site serves on :8080
- [ ] Gallery lists seeded presets; clicking one animates in the WASM canvas
- [ ] Editor accepts arbitrary anarchy code; parse/runtime errors decorated
- [ ] Save preset (with Altcha enabled) requires valid PoW payload
- [ ] Send security: uuid-only filenames, argv-only exec (no shell), device-addr
      validation, orphan-file sweeper — unit-tested incl. malicious inputs
      (`../../etc/passwd`, `; rm -rf /`, IPv6 edge cases)
- [ ] Send to device reaches 192.168.100.176:1234, streams frames continuously, Stop kills it cleanly
- [ ] Loop-mode selector changes preview AND device output consistently (scroll left/right differ, shimmy oscillates, repeat is static)
- [ ] `/api/llm` returns 503 with clear message; enabling `LLM_ENABLED` + endpoint switches it to real generation path (interface tested via fake)
- [ ] `make test`, `make lint`, E2E smoke all green in-container
- [ ] README: architecture, env vars, dev loop, deployment, security notes, snapshot-refresh procedure
- [ ] No files modified under `/home/gido5731/anarchy` or `/home/gido5731/blinkenlite`