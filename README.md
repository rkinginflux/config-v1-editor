# Config Editor — InfluxDB Enterprise v1

Interactive configuration management UI for InfluxDB Enterprise v1 clusters running on Kubernetes.

## Features

- **Live config viewer** — reads ConfigMaps from the cluster in real-time
- **Inline editing** — click any setting to edit, with staged changes until applied
- **Search and filters** — instant filtering across 60+ settings, descriptions and env vars
- **Node-type tabs** — separate editors and schema catalogs for Meta and Data nodes
- **Apply + Restart** — writes the ConfigMap, then rolling-restarts the StatefulSet
- **Safety** — preflight validation, staged changes, discard individual or all, no direct writes
- **Modern UI** — React + TypeScript, responsive layout, dark theme, keyboard-friendly search
- **Reindex runbook** — live preflight, PVC/pod discovery, and generated per-node maintenance commands
- **Reindex execution** — typed-confirmation guarded job with live progress and automatic scale-up

## Architecture

```
Browser
    │
    ├─ /          → nginx serves the React production build (web/dist)
    ├─ /assets/*  → hashed static assets (long-lived cache)
    └─ /api/*     → Go API (port 7701, internal)
                        │
                        ├─ GET  /api/config/meta   → reads influxdb-enterprise-v1-meta ConfigMap
                        ├─ GET  /api/config/data   → reads influxdb-enterprise-v1-data ConfigMap
                        ├─ GET  /api/reindex/status → read-only reindex preflight and PVC/pod discovery
                        ├─ POST /api/reindex/run     → starts a confirmed reindex job
                        ├─ GET  /api/reindex/job      → reindex progress and logs
                        ├─ PUT  /api/config/*/update  → stages a change
                        ├─ POST /api/config/*/preflight → validates a change set
                        ├─ POST /api/config/*/apply   → writes ConfigMap
                        └─ POST /api/restart/*        → rolling-restart StatefulSet
```

The frontend keeps on-disk config, server-side pending changes and local drafts as
separate state. That means the 30-second refresh never discards an in-progress edit,
and each node type only receives schema entries valid for that node type.

## Development

```bash
# Frontend (Vite dev server with /api proxied to localhost:7701)
cd web
npm install
npm run dev          # http://localhost:5173
npm test             # unit tests for config/state logic
npm run build        # production build to web/dist
npm run typecheck    # TypeScript checks
```

Run the Go API locally (from the repo root) alongside the dev server:

```bash
cd backend
go run .
```

The Vite dev server proxies `/api` to `http://localhost:7701`.

## Access

After deploying, the service listens on port 1970 in the `config-v1` namespace.
Use a port-forward for local access:

```bash
kubectl -n config-v1 port-forward svc/config-v1 770:1970
# http://localhost:770/
```

When the pod's host port is reachable on the node, the UI is also available at
`http://<node-ip>:1970/`.

## Build and publish

```bash
docker build -t ghcr.io/rkinginflux/config-v1-editor:<tag> .
docker push ghcr.io/rkinginflux/config-v1-editor:<tag>
```

`deploy.yaml` currently references an immutable image digest. After publishing a
new image, update the `image:` field in the Deployment (or switch to the new tag)
so the cluster picks up the new UI. The manifest also expects the `ghcr-pull-secret`
image pull secret in the `config-v1` namespace.

## Deploy

```bash
kubectl apply -f deploy.yaml
```

Requires an existing InfluxDB Enterprise v1 cluster in the `v1-enterprise`
namespace. The manifest creates the `config-v1` namespace, service account, RBAC,
service and deployment.

## Files

| Path | Purpose |
|------|---------|
| `web/` | React + TypeScript + Vite frontend |
| `web/src/lib/config.ts` | Config parsing, schema scoping, draft/pending merge logic |
| `web/src/hooks/useConfigEditor.ts` | Reactive editor state and API workflow |
| `web/src/components/` | Sidebar, top bar, settings, modals, toasts |
| `web/src/styles/app.css` | Design tokens and component styles |
| `backend/main.go` | Go API — INI parser, K8s client, stage/apply/restart |
| `backend/settings_schema.json` | Setting catalog, types, defaults and validation metadata |
| `Dockerfile` | Multi-stage build (Go API + Vite build + nginx) |
| `deploy.yaml` | K8s manifest (namespace, SA, RBAC, service, deployment) |

## RBAC

The service account has read/write on these ConfigMaps in the `v1-enterprise` namespace:

- `influxdb-enterprise-v1-meta`
- `influxdb-enterprise-v1-data`

Read access to the `influxdb-license` secret, and patch access to the Meta and Data
StatefulSets. The Reindex view also needs pod create/delete, pod log read, and PVC
read access in `v1-enterprise`. Reindex execution is guarded by a typed `REINDEX`
confirmation and a single-run lock; maintenance pods never mount the host filesystem
or use a service account token. See `deploy.yaml` for the exact rules.