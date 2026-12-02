# open-bbcd

Core platform service for OpenBBC — backoffice UI, REST API, and the deployed agent runtime (AG-UI streaming over `/deployed/*`, MCP tool calls into your backend). See [`docs/PRODUCTION.md`](../docs/PRODUCTION.md) for the production integration path.

## Requirements

- Go 1.27+
- PostgreSQL 15+
- Docker Compose (for the bundled Postgres + service stack)
- goose CLI is only needed for authoring new migrations (`go install github.com/pressly/goose/v3/cmd/goose@latest`); at runtime the server embeds goose as a library and auto-applies migrations on startup.

## Quick Start

### 1. Start the stack (from the repo root)

The compose file lives at the repo root (not under `open-bbcd/`). It brings up Postgres and the open-bbcd service together:

```bash
cd /path/to/OpenBBC
docker compose up -d
```

### 2. Or run the service against your own Postgres

```bash
cd open-bbcd
cp .env.example .env
# Edit .env — DATABASE_URL is required
source .env
make run
```

Migrations are applied automatically when the server starts, so there is no separate migrate step in the happy path. Use `open-bbcd migrate` (below) if you want to apply them without booting the HTTP server.

## Binary subcommands

The `open-bbcd` binary dispatches on its first positional argument (`cmd/open-bbcd/main.go`):

| Command | Description |
|---------|-------------|
| `open-bbcd` / `open-bbcd serve` | Start the HTTP server. Loads config, connects to Postgres, applies pending migrations, then listens on `$SERVER_HOST:$SERVER_PORT`. |
| `open-bbcd migrate` | Apply pending migrations and exit. Requires `DATABASE_URL`. |
| `open-bbcd healthcheck` | Probe `http://127.0.0.1:$SERVER_PORT/health` and exit `0` on 2xx, `1` otherwise. Reads only `SERVER_PORT` — a broken `DATABASE_URL` will not fail the probe. Used by the container `HEALTHCHECK`. |
| `open-bbcd seed validate [--no-env] <path>` | Load and validate a seed file or directory without touching the database. With `--no-env`, skip `${VAR}` interpolation and print the required variable names (use this in CI). Exit `1` on an invalid file, `2` on misuse. |
| `open-bbcd seed apply <path>` | Apply a seed file or directory to the database in `DATABASE_URL` (env vars must be set), print one line per action and exit. |

Unknown subcommands exit `2`.

Seeding is also available at boot: set `SEED_PATH` (below) and the server imports the seed after migrations and before it starts serving; any seed error aborts boot. Leaving `SEED_PATH` unset disables seeding and unlocks previously seeded backends.

## Make targets

| Target | Description |
|--------|-------------|
| `make build` | Build the binary to `bin/open-bbcd`. |
| `make run` | Run the service (`go run ./cmd/open-bbcd`). |
| `make test` | Unit + integration tests with `-race`. |
| `make test-integration` | Same as `make test` but serialized with `-p 1` (packages share the DB). Used by CI. |
| `make migrate-up` | Apply pending migrations via the goose CLI (needs `$DATABASE_URL`). |
| `make migrate-down` | Roll back the most recent migration. |
| `make migrate-status` | Show migration state. |
| `make migrate-create name=<name>` | Scaffold a new `NNN_<name>.sql` migration under `migrations/`. |

## API endpoints (overview)

The mux mixes server-rendered htmx UI with a JSON REST API. Fixed paths take precedence over `/agents/{id}`-style routes. This is a representative overview — see `internal/handler/api.go` for the full list.

### Server-rendered UI (htmx)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/` | Redirects to `/agents/ui`. |
| GET | `/agents/ui` | Agent chain list (or version history when `?agent=<name>`). |
| GET | `/agents/new`, `/agents/new/step/{n}` | Wizard shell + per-step htmx fragments. |
| GET | `/agents/{agent_id}/configure/*` | Agent-level configuration screens. |
| GET | `/agent_versions/{version_id}/configure/*` | Version-level configuration screens. |

### Wizard

| Method | Path | Description |
|--------|------|-------------|
| POST | `/agents/wizard` | Submit wizard form + discovery zip; creates agent + initial version, stores the zip, redirects to `/agent_versions/{id}/configure`. |

### Evals

| Method | Path | Description |
|--------|------|-------------|
| POST | `/agent_versions/{version_id}/evals` | Create eval for a version. |
| GET | `/evals`, `/evals/{id}` | List / get eval. |
| GET | `/evals/{id}/export.yaml` | Export eval as YAML input (includes attached MCP backends' tools under `mcp_backends`; 502 `mcp_discovery_failed` if one cannot be listed). |
| POST | `/evals/{id}/start`, `/evals/{id}/result`, `/evals/{id}/fail`, `/evals/{id}/upload-result` | Lifecycle transitions. |

### Training sessions

| Method | Path | Description |
|--------|------|-------------|
| POST | `/training-sessions` | Create session (usually from the eval detail Train button, `PENDING`). |
| GET | `/training-sessions`, `/training-sessions/{id}` | List / get session (HTML). |
| GET | `/training-sessions/{id}/json`, `/training-sessions/{id}/report.json` | Session + report as JSON. |
| POST | `/training-sessions/{id}/start`, `/training-sessions/{id}/complete`, `/training-sessions/{id}/fail` | Lifecycle transitions. |

### MCP backends

| Method | Path | Description |
|--------|------|-------------|
| POST | `/mcp` | Create MCP backend. |
| GET | `/mcp`, `/mcp/{id}` | List / get. |
| POST | `/mcp/{id}` | Update. |
| POST | `/mcp/{id}/delete` | Delete. |

### Datasets

| Method | Path | Description |
|--------|------|-------------|
| POST | `/datasets` | Create draft dataset. |
| GET | `/datasets`, `/datasets/{id}` | List / get. |
| POST | `/datasets/{id}/close-draft` | Close draft (dataset becomes immutable). |

### Deployed runtime

| Method | Path | Description |
|--------|------|-------------|
| POST | `/deployed/{agent_id}/sessions` | Start a runtime session against a deployed agent. |
| GET | `/deployed/{agent_id}/sessions` | List sessions. |
| POST | `/deployed/{agent_id}/sessions/{id}/turn` | Send a turn to a session (plus related session subroutes). |

### Chat artifacts (feature-gated on `ARTIFACT_STORE_*` env config)

Only registered when at least one `ARTIFACT_STORE_<ID>_*` env-var group is
configured at boot. See `.env.example` for the full env-var reference and
the `docs/superpowers/specs/2026-09-28-chat-artifacts-design.md` spec in
the docs repo for the wire contract.

| Method | Path | Description |
|--------|------|-------------|
| POST | `/agent_versions/{v}/chat/{s}/artifacts` | Upload one file (multipart with `file` field). Returns `{store_id, uri, mime, size_bytes, sha256, filename}` — note: the turn endpoint ignores `artifact_ref` input blocks, so uploads cannot currently be attached to a turn. Errors: 400 malformed / 404 session / 409 locked / 413 oversize / 502 upstream store. |
| GET | `/agent_versions/{v}/chat/{s}/artifacts/{path}` | Session-scoped retrieval. `{path}` is `<store_id>/<uri>` joined with `/`. Delivery mode is adapter-dependent — `s3_compatible` and `azure_blob` return `302` with a presigned / SAS URL; other adapters may proxy bytes. Proxied bytes carry `X-Content-Type-Options: nosniff`; only images and PDF (the native-render set) keep their MIME and are served `Content-Disposition: inline`, everything else is served as `application/octet-stream` with `Content-Disposition: attachment`. |

### Health

| Method | Path | Description |
|--------|------|-------------|
| GET | `/health` | Liveness probe. |

### JSON list endpoints (for cron / batch discovery)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/evals.json?status=PENDING&limit=100` | Machine-readable eval list. Optional `status` (PENDING/IN_PROGRESS/DONE/FAILED) and `limit` (1–500, default 100). |
| GET | `/training-sessions.json?status=PENDING&limit=100` | Same shape, for training sessions. |

## Batch / cron scripts

Two shell scripts drain PENDING work in bulk, backed by the JSON list endpoints above. Both are `flock`-protected (overlapping cron invocations exit 0 silently), serial, and continue-on-error.

| Script | Drains |
|--------|--------|
| `scripts/process_pending_evals.sh` | All PENDING evals via `scripts/run_eval.sh` per id. |
| `scripts/process_pending_trainings.sh` | All PENDING training sessions via `scripts/train_from_session.sh --yes` per id. |

Suggested crontab (see `docs/PRODUCTION.md`):

```
*/10 * * * *  OPENBBCD_URL=http://localhost:8080 /path/to/repo/scripts/process_pending_evals.sh
*/15 * * * *  OPENBBCD_URL=http://localhost:8080 /path/to/repo/scripts/process_pending_trainings.sh
```

## Configuration

Config is env-driven (`internal/config/config.go`, `caarlos0/env` + `joho/godotenv`). `.env` is auto-loaded from the working directory if present.

| Variable | Default | Required | Description |
|----------|---------|----------|-------------|
| `DATABASE_URL` | — | Yes | PostgreSQL connection URL. |
| `SERVER_HOST` | `0.0.0.0` | No | Server bind host. |
| `SERVER_PORT` | `8080` | No | Server bind port. Also read by `open-bbcd healthcheck`. |
| `SEED_PATH` | — | No | Seed file or directory (`openbbc-seed-v1` YAML) imported at boot, after migrations. Backend secrets are `${VAR}` placeholders resolved from the environment; a missing variable fails boot. Unset → no seeding, and seeded backends become editable again. |
| `LOG_LEVEL` | `info` | No | `debug`, `info`, `warn` or `error`; anything else fails boot. At `debug`, every LLM call logs an `llm call` line naming its adapter (`anthropic` or `bifrost:<provider>`), model, stop reason, tokens and duration. |
| `DISCOVERY_STORAGE_DIR` | `./data/discovery` | No | Local disk root for discovery zip blobs. In the compose file this is set to `/data/discovery` and backed by a named volume. |
| `DISCOVERY_MAX_UPLOAD_MB` | `50` | No | Max discovery zip size accepted by the wizard. |
| `OPENBBC_LLM_ADAPTER` | `anthropic` | No | LLM adapter: `anthropic` (direct Anthropic API) or `bifrost` (embedded Bifrost SDK, multi-provider). Any other value fails boot. |
| `ANTHROPIC_API_KEY` | — | No | Key for the `anthropic` adapter, and for provider `anthropic` on `bifrost`. Missing → LLM-backed endpoints fail at first call; other routes work. |
| `OPENBBC_DEFAULT_MODEL` | `claude-sonnet-4-6` (anthropic only) | On `bifrost` | `anthropic`: bare Anthropic model id. `bifrost`: `<provider>/<model>` (split on the first `/`), provider one of `anthropic, cerebras, cohere, deepseek, gemini, groq, mistral, openai, openrouter, xai`, e.g. `openai/gpt-4o`, `openrouter/meta-llama/llama-3.1-70b`. Unset, malformed or another provider fails boot. |
| `<PROVIDER>_API_KEY` | — | No | `bifrost` only: key for the selected provider (`OPENAI_API_KEY`, `GEMINI_API_KEY`, `XAI_API_KEY`, …). Only the selected provider's key is read. Missing → LLM-backed endpoints fail at first call. |
| `<PROVIDER>_BASE_URL` | — | No | `bifrost` only, providers `openai`, `anthropic`, `cohere`, `mistral`: endpoint override (e.g. a corporate proxy). Must be `https`; plain `http` only to a loopback host. Set for another provider, or invalid → boot fails. |
| `OPENBBC_MAX_TOKENS` | `4096` | No | Per-response cap. |
| `OPENBBC_LLM_REQUEST_EXTRAS` | — | No | JSON array of `{match, headers?, body?}` rules adding extra headers / top-level body fields to LLM requests for models matching the glob (first match wins; shared with aikdm). See [`docs/PRODUCTION.md` §7.2](../docs/PRODUCTION.md). Invalid → boot fails. Header values may be secret. |
| `OPENBBC_LLM_REQUEST_TIMEOUT_SECONDS` | bifrost: `300`; anthropic: none | No | Positive integer. On `anthropic` applied only when set, bounding a whole streaming turn. Invalid → boot fails. |
| `OPENBBC_LLM_STREAM_IDLE_TIMEOUT_SECONDS` | `120` | No | `bifrost` only, 1–3600: longest gap between stream chunks. Invalid → boot fails. |
| `OPENBBC_LLM_ALLOW_PRIVATE_NETWORK` | `false` | No | `bifrost` only, `true`/`false`: allow the provider endpoint to resolve to an RFC 1918 address (otherwise every call fails with status 502). See [`docs/PRODUCTION.md` §7.4](../docs/PRODUCTION.md). Invalid → boot fails. |
| `OPENBBC_CHAT_TRANSPORT` | `agui` | No | Chat transport selector. |
| `OPENBBC_MAX_TOOL_ROUNDS` | `10` | No | Per-turn tool-call loop bound. |
| `AGENT_TOOL_MAX_DEPTH` | `3` | No | Max sub-agent nesting depth (root = 0); integer >= 1. |
| `AGENT_TOOL_MAX_PARALLEL` | `4` | No | Max concurrent `agent` tool calls per assistant step per session node; integer >= 1. |
| `OPENBBC_CLIENT_CONTEXT_MAX_BYTES` | `65536` | No | Max size of one turn's `client_context`, measured on its canonical JSON text; integer >= 1. |
| `OPENBBC_EVAL_MCP_DISCOVERY_TIMEOUT` | `15s` | No | Per-backend bound on MCP `tools/list` when `GET /evals/{id}/export.yaml` lists an attached MCP backend's tools; Go duration > 0. |
