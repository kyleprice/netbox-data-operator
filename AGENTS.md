# Agent guide: netbox-data-operator

This document helps coding agents work effectively in this repository. For end-user documentation, see [README.md](README.md).

## What this project is

**netbox-data-operator** is a Go service (not a kubebuilder CRD operator) that runs in Kubernetes and periodically syncs **physical node** metadata to **NetBox**. It:

- Ensures one NetBox **virtualization cluster** exists per Kubernetes cluster
- Looks up **existing** NetBox DCIM devices using configurable node labels/annotations
- Sets `device.cluster` when a unique match is found

It does **not** create devices, VMs, sites, or racks. Missing or ambiguous NetBox matches produce **warnings only**—no writes.

## Mental model

```
Kubernetes Nodes (labeled)  →  lookup filters  →  NetBox /api/dcim/devices/
                                                      ↓ (exactly 1 match)
                                              PATCH device.cluster
```

NetBox cluster name resolution order: **`cluster.nameOverride`** → **`cluster.nameFromNodeLabel`** (same value on every node) → **`kube-system` UID** (`k8s-<first-8-chars>`).

## Repository layout

| Path | Purpose |
|------|---------|
| `cmd/netbox-sync/` | Binary entrypoint: flags, health server, sync ticker |
| `internal/config/` | YAML config load + validation (mirrors Helm values shape) |
| `internal/k8s/` | Cluster name resolution, node listing by label selector |
| `internal/netbox/` | REST client: clusters, device lookup, PATCH cluster |
| `internal/sync/` | Orchestration: `RunOnce`, per-node logic, lookup helpers |
| `internal/health/` | `/healthz`, `/readyz` HTTP handlers |
| `charts/netbox-data-operator/` | Helm chart (Deployment, RBAC, ConfigMap, Secret) |
| `test/integration/` | Docker Compose (NetBox + k8s) + E2E tests (`//go:build integration`) |
| `test/integration/docker-compose.k8s.yml` | k0s **controller** container (worker joined by test harness) |
| `.github/workflows/ci.yml` | Unit tests + integration job (`CI=true` requires Docker) |

**Module:** `github.com/kyleprice/netbox-data-operator`  
**Go version:** 1.23

## Sync cycle (`internal/sync`)

Each `RunOnce` does the following in order:

1. **`k8s.ResolveClusterName`** — `nameOverride`, shared node label, or `kube-system` UID; `expectedUID` validation
2. **`netbox.EnsureCluster`** — GET by name; POST if missing (needs `cluster.type` in config)
3. **`k8s.ListNodes`** — only if `nodeTypes.physical.enabled` (virtual path logs “not implemented” and skips)
4. For each node:
   - **`ExtractLookupValues`** — map labels/annotations → NetBox query param names
   - **`BuildDeviceFilters`** — `match: all` (AND) or `any` (OR / union of single-field queries)
   - **`LookupDevices`** — 0 → warn skip; >1 → warn skip; 1 → **`SetDeviceCluster`** if needed

Business rules live in `internal/sync/sync.go`. Prefer extending behavior there rather than in `main`.

## NetBox API usage

| Operation | Endpoint | Notes |
|-----------|----------|-------|
| Find cluster | `GET /api/virtualization/clusters/?name=` | Paginated via `listAll` in client |
| Create cluster | `POST /api/virtualization/clusters/` | `type` is cluster type **name** string |
| Find device | `GET /api/dcim/devices/?<filters>` | Filters from `deviceLookup.fields[].netboxFilter` |
| Associate | `PATCH /api/dcim/devices/{id}/` | Body: `{"cluster": <id>}` |

Client: plain `net/http` in `internal/netbox/client.go`. Token: `Authorization: Token <token>`.

**Prerequisite:** NetBox cluster **type** must exist before first sync (Helm `cluster.type` or seeded in integration tests).

## Configuration

Runtime config is YAML at `/etc/netbox-sync/config.yaml` (Helm renders this into a ConfigMap).

Important fields:

```yaml
netbox:
  url: ...
  tokenEnv: NETBOX_TOKEN   # token from env at runtime
cluster:
  nameOverride: ""         # optional; highest priority
  nameFromNodeLabel: ""    # optional label key; all nodes must share the same value
  type: Kubernetes         # required for cluster create
deviceLookup:
  match: all               # all | any
  fields:
    - source: label        # label | annotation
      key: netbox-sync/serial
      netboxFilter: serial
      required: true
nodeTypes:
  physical:
    enabled: true
    labelSelector: netbox-sync/role=physical
  virtual:
    enabled: false         # v2; currently no-op beyond log line
```

Helm values in `charts/netbox-data-operator/values.yaml` must stay aligned with `internal/config` struct tags when adding options—update **both** and the ConfigMap template.

## Kubernetes deployment

- **Workload:** single-replica `Deployment` (no leader election in v1)
- **RBAC:** `nodes` get/list/watch; `namespaces` get (for `kube-system`)
- **Flags:** `-config`, `-once` (single cycle, used by E2E), `-kubeconfig` (empty = in-cluster)
- **Health:** listens on `server.listenAddr` (default `:8080`)

## Testing conventions

| Command | What runs |
|---------|-----------|
| `make test` / `go test ./...` | Unit tests only (no Docker) |
| `make test-integration` | `//go:build integration` tests in `test/integration/` |

Integration tests:

- Start NetBox via `test/integration/docker-compose.yml` (NetBox v4.2.4). **Requires `SECRET_KEY` ≥ 50 chars**; healthcheck hits `/login/` not `/api/status/`.
- Start Kubernetes via **separate Docker containers**: controller (`docker-compose.k8s.yml`) + worker (`docker run` with join token on network `netbox-sync-k8s`)
- Shared cluster bootstrap in `k8s_cluster_test.go` (`sync.Once`, torn down in `TestMain`)
- Seed NetBox DCIM objects, label the **worker** node, run `netbox-sync -once` from the host using a host-reachable kubeconfig
- Skip if Docker unavailable **unless** `CI=true` (then fail)
- Progress logs go to **stderr** via `stepLogger` in `log_test.go`; failures dump `docker ps` and container logs
- Helper code must live in `*_test.go` files (`package integration_test`), not plain `.go` files

When adding sync behavior, add **unit tests** in `internal/sync` with fake K8s (`fake.NewSimpleClientset`) and a `NetBoxAPI` fake. Add **integration** coverage only for full-path E2E behavior.

## Common agent tasks

### Add a new config option

1. Field on struct in `internal/config/config.go` + validation if required
2. Helm `values.yaml` + `templates/configmap.yaml`
3. README table (user-facing)
4. Unit test in `internal/config/config_test.go`

### Change sync logic

1. Edit `internal/sync/sync.go` (and `lookup.go` if filter-building changes)
2. Extend `NetBoxAPI` interface only if new NetBox calls are needed
3. Update `sync_test.go` fakes and cases
4. Do not create NetBox devices in v1 unless product scope explicitly changes

### Add NetBox API call

1. Method on `internal/netbox/client.go` or domain file (`clusters.go`, `devices.go`)
2. `httptest` coverage in `internal/netbox/client_test.go`
3. Wire through `sync.NetBoxAPI` if sync uses it

### Virtual node support (v2, not implemented)

- Config stub exists: `nodeTypes.virtual`
- `VirtualNodesEnabled` in `internal/sync/node_filter.go`
- v2 should target `/api/virtualization/virtual-machines/` with same lookup/warn policy—do not half-implement in the physical path

## Out of scope (do not implement without explicit request)

- Creating or updating NetBox devices/VMs (except `device.cluster`)
- kubebuilder CRDs, webhooks, or reconciliation controllers
- Multi-replica HA / leader election
- Prometheus metrics (planned in design doc but not in codebase yet)

## Build and CI

```bash
make build              # bin/netbox-sync
make test               # unit
make test-integration   # Docker required
make docker-build       # IMAGE=netbox-data-operator:latest
```

CI (`.github/workflows/ci.yml`): separate `unit` and `integration` jobs on Ubuntu.

## Design constraints to preserve

1. **Fail safe on ambiguity** — never PATCH when lookup returns 0 or >1 devices
2. **Idempotent cluster ensure** — create-if-missing only; do not mutate existing cluster metadata in v1
3. **Stable cluster naming** — UID-based default must remain stable across restarts
4. **Minimal dependencies** — prefer stdlib + client-go; avoid pulling in a full NetBox SDK unless justified
5. **Helm is the install path** — keep chart and `internal/config` in sync

## Related files for debugging

| Symptom | Check |
|---------|-------|
| Cluster not created | `cluster.type` exists in NetBox; `EnsureCluster` errors in logs |
| Devices not associated | Node labels vs `deviceLookup`; device serial/filter in NetBox |
| Wrong cluster name | `kube-system` UID vs `cluster.nameOverride` |
| RBAC errors | `charts/.../clusterrole.yaml` |
| Integration skip locally | Docker daemon; set `CI=true` to force failure when debugging CI |

## Commit / PR expectations

- Keep changes focused; match existing package boundaries
- Run `go test ./...` before finishing
- Do not edit plan files in `.cursor/plans/` unless asked
- Do not commit secrets (tokens, kubeconfigs)
