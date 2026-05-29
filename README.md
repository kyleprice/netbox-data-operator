# netbox-data-operator

A Kubernetes service that periodically associates **pre-existing** NetBox devices with a NetBox cluster representing your Kubernetes cluster. It does **not** create or modify devices that are missing from NetBox.

## How it works

1. Derives a NetBox cluster name from (in order): `cluster.nameOverride`, a shared label on every node (`cluster.nameFromNodeLabel`), or the `kube-system` namespace UID (`k8s-<first-8-chars>`).
2. Ensures a NetBox virtualization cluster exists (creates it if missing).
3. Lists Kubernetes nodes matching your physical node label selector.
4. Looks up each node in NetBox using configurable label/annotation → API filter mappings.
5. If exactly one device is found, sets `device.cluster` to the Kubernetes cluster. Otherwise logs a warning and makes no changes.

## Helm install

```bash
helm install netbox-sync ./charts/netbox-data-operator \
  --namespace netbox-sync --create-namespace \
  --set netbox.url=https://netbox.example.com \
  --set netbox.token="$NETBOX_TOKEN" \
  --set cluster.type=Kubernetes \
  --set nodeTypes.physical.labelSelector='netbox-sync/role=physical' \
  --set 'deviceLookup.fields[0].source=label' \
  --set 'deviceLookup.fields[0].key=netbox-sync/serial' \
  --set 'deviceLookup.fields[0].netboxFilter=serial' \
  --set 'deviceLookup.fields[0].required=true'
```

### Key values

| Value | Description |
|-------|-------------|
| `netbox.url` | NetBox base URL |
| `netbox.token` / `netbox.existingSecret` | API token |
| `sync.interval` | Sync period (default `5m`) |
| `cluster.nameOverride` | Fixed NetBox cluster name (highest priority) |
| `cluster.nameFromNodeLabel` | Label key whose value becomes the cluster name when present on every node |
| `cluster.type` | NetBox cluster type **name** (must exist) |
| `deviceLookup` | Label/annotation to NetBox filter mappings |
| `nodeTypes.physical.labelSelector` | Which nodes to sync |

## Labeling nodes

Example labels for physical nodes:

```bash
kubectl label node node-1 netbox-sync/role=physical
kubectl label node node-1 netbox-sync/serial=SN12345
```

The serial label value must match an existing device in NetBox.

## Cluster naming

Resolution order:

1. **`cluster.nameOverride`** — explicit fixed name
2. **`cluster.nameFromNodeLabel`** — label value shared by every node (e.g. `netbox-sync/cluster=prod-us-east-1`)
3. **UID default** — `k8s-` plus the first 8 characters of the `kube-system` namespace UID (stable for the life of the cluster)

If the label key is configured but any node is missing it or values disagree, the service logs a warning and uses the UID default.

Example:

```bash
kubectl label node --all netbox-sync/cluster=prod-us-east-1 --overwrite
```

## Local development

```bash
make build
make test
```

## Integration tests

Integration tests start NetBox (Docker Compose) and a **multi-container** k0s cluster (controller and worker in separate Docker containers on a shared network), seed NetBox, label the worker node, run one sync cycle, and assert the device is associated with a cluster.

**NetBox compose notes:** `SECRET_KEY` must be at least 50 characters for `netboxcommunity/netbox:v4.2.4`. The healthcheck uses `/login/` (not `/api/status/`, which requires a token). First startup (migrations) typically takes 1–2 minutes.

**Requirements:** Docker, Docker Compose v2, sufficient disk/RAM for NetBox and k0s.

```bash
make test-integration
```

Progress is printed to **stderr** during bootstrap (container start, health waits, node Ready). Failures automatically dump `docker ps` and recent container logs. Use `INTEGRATION_VERBOSE=1` to also print successful command output.

Manual NetBox smoke test:

```bash
docker compose -f test/integration/docker-compose.yml -p netbox-sync-integration up -d --wait
curl -H 'Authorization: Token integration-test-token' http://127.0.0.1:8000/api/status/
docker compose -f test/integration/docker-compose.yml -p netbox-sync-integration down -v
```

Environment variables:

| Variable | Default | Purpose |
|----------|---------|---------|
| `K0S_IMAGE` | `docker.io/k0sproject/k0s:v1.32.4-k0s.0` | k0s image for controller and worker containers |
| `NETBOX_SYNC_BIN` | (built automatically) | Path to sync binary |
| `INTEGRATION_VERBOSE` | `0` | Print all docker/command output during tests |

## Configuration file

When running outside Helm, mount a YAML file at `/etc/netbox-sync/config.yaml` or pass `-config`:

```yaml
netbox:
  url: https://netbox.example.com
  tokenEnv: NETBOX_TOKEN
sync:
  interval: 5m
cluster:
  type: Kubernetes
deviceLookup:
  match: all
  fields:
    - source: label
      key: netbox-sync/serial
      netboxFilter: serial
      required: true
nodeTypes:
  physical:
    enabled: true
    labelSelector: netbox-sync/role=physical
  virtual:
    enabled: false
```

Run once (useful for tests):

```bash
NETBOX_TOKEN=... ./bin/netbox-sync -config config.yaml -kubeconfig ~/.kube/config -once
```

## Out of scope (v1)

- Creating NetBox devices or VMs
- Virtual node sync (`nodeTypes.virtual.enabled` is ignored beyond a log message)
- Updating device fields other than cluster association
