# argus-frontend

The Argus web dashboard: a Svelte 5 + TypeScript SPA (Vite, Bun, ECharts) embedded
into a thin Go process that proxies the collector API.

The browser talks only to the collector's `/v1/api`: it reads state, and the only
writes are creating and deleting uptime targets. All facts — statuses, outages,
p95, uptime, container state — are computed by the collector and rendered here.

## Development

Requirements: Bun 1.5+ for the UI, Go 1.27+ for the shell.

```bash
cd ui
bun install
bun run dev          # Vite on :5173, proxies /v1 to http://127.0.0.1:8099
```

`ARGUS_BACKEND_URL` overrides the proxy target. The Go shell is not needed while
working on the UI.

To run the production shell locally, build the UI first and start `web`:

```bash
cd ui && bun run build
cd ..
cp config.example.yaml config.yaml
echo 'ARGUS_BACKEND_URL=http://localhost:8099' > .env
go run ./cmd/web      # serves the built UI and proxies /v1/api on :8088
```

In Docker, `ui/` is built in a Bun stage and `go:embed` puts `ui/dist` into the
binary; the final image contains only the Go binary.

## Tests

```bash
cd ui && bun test            # pure logic: attention rows, summaries, chart gaps, formatting
cd ui && bun run check       # svelte-check (TypeScript + Svelte)
cd .. && go test ./...       # config, proxy allowlist, SPA fallback, healthz
```

The tests need neither Postgres nor a running collector.

## Structure

```
cmd/web/main.go                 flags, logger, signals, graceful shutdown
internal/
├── app/                        App: server lifecycle + version
├── config/config.go            YAML + ${ENV} + .env
└── server/server.go            embedded UI, /v1/api proxy allowlist, /healthz
ui/                             Svelte 5 SPA
├── embed.go                    //go:embed dist
├── public/                     fonts (Inter, JetBrains Mono), mascot GIFs, logo
├── src/
│   ├── App.svelte              shell, routes, new-target modal
│   ├── app.css                 design tokens (dark default + light) and components
│   ├── lib/
│   │   ├── api.ts              typed /v1/api client
│   │   ├── store.svelte.ts     connection, SSE, polling fallback, notices, tab title
│   │   ├── router.svelte.ts    history router and query helpers
│   │   ├── resource.svelte.ts  abortable request resource keeping last good data
│   │   ├── logic/              pure functions + bun tests (attention, summaries, charts)
│   │   └── theme.ts            chart palette for dark/light
│   ├── components/             top bar, host tiles, notices, chart, modal
│   └── pages/                  Overview, Containers, Container, Uptime, Alerts, History, Settings
└── package.json
```

## Routes

The Go shell serves built assets and forwards every SPA route to `index.html`:

| Route | Page |
|---|---|
| `/` | Overview — status, needs attention, 24h strip, host, uptime, containers, charts, recent alerts |
| `/containers` | container list with search, filters and sorting in the URL |
| `/containers/{name}` | one container: what happened, 24h strip, outages, events, details |
| `/uptime`, `/uptime/{name}` | targets list and target detail (checks, latency, outages) |
| `/alerts` | alert journal with source / severity / range filters in the URL |
| `/history` | Checks, Host, Log matches, Outages tabs with a shared range |
| `/settings` | browser preferences, read-only collector thresholds, connection state |

Proxy allowlist (`argus-frontend/internal/server/server.go`): SPA GET routes plus
`POST /v1/api/targets` and `DELETE /v1/api/targets/{id}`. Everything else,
including `DELETE` of probes/events/log-matches and `POST /v1/api/alerts`,
answers `404` and never reaches the collector. `/v1/api/stream` is proxied
without a response timeout so SSE stays open.

`GET /healthz` answers `200 ok` only while the collector answers.
