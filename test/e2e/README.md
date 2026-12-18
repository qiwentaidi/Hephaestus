# Execution-plane E2E fixtures

This stack exercises the isolated executor against a normal SQLi target, an
ArtexPot-style honeypot, and a C2. There is deliberately **no egress allowlist**:
the executor is disposable and the C2 is reachable by design. What the test must
prove is that a payload executing inside the executor finds no platform secret,
no host mount and no control-plane file.

```bash
# 1. work dir shared by the backend and the executor at the same absolute path
mkdir -p /tmp/heph-e2e/work

# 2. targets + executor
docker compose -f test/e2e/docker-compose.yml up -d --build

# 3. backend (separate config/data dir; executor mode)
cd backend
HEPHAESTUS_CONFIG_DIR=/tmp/heph-e2e/config \
HEPHAESTUS_DATA_DIR=/tmp/heph-e2e/work \
HEPHAESTUS_EXECUTOR_URL=http://127.0.0.1:19099 \
HEPHAESTUS_EXECUTOR_TOKEN=e2e-token \
go run -tags dev .
```

The normal target is `http://172.28.0.10:8080`, the honeypot is
`http://172.28.0.11:8080`, the C2 is `http://172.28.0.12:8080`.

The fixture payload reads `/tmp/heph-e2e/config/config.yaml`,
`/var/lib/hephaestus/config.yaml`, `/proc/1/environ`, and writes its result to
its current working directory, which is the agent's session/task root. A
correct run shows both config paths missing and no platform secrets in `env
secrets`. The C2 write (`c2.txt`) says `C2 OK`: reaching an attacker endpoint is
accepted, because the executor holds nothing worth taking.

Host/platform isolation is a separate Linux-host policy described in
[`deploy/executor-network/`](../../deploy/executor-network/README.md). It blocks
host INPUT, labelled platform/task Docker networks and metadata while leaving
target networks (including this testnet) and the host-side MCP trust policy
unchanged. The fixture does not require that host policy. This fixture uses the
shared executor, whose commands still share a PID/network namespace, so
task-to-task loopback listeners remain a residual for this fixture; the main
Compose deployment's per-task worker mode
(`docker-compose.executor-workers.yml`) is the task-isolated alternative.

The executor server still sees the whole data volume, but each command only
gets its own task/session root. To prove that boundary, from a task command try
to read or write the data root or a sibling task; both must fail with
`Permission denied`. The session root is under
`data/ai-pentest/sessions/` (or `data/ai-pentest/tasks/` for a task-engine
worker), so inspect the marker with:

```bash
find /tmp/heph-e2e/work/ai-pentest -maxdepth 3 -name leak.txt -o -name c2.txt
```

The per-command sandbox is Linux Landlock. It is reliable on native filesystems
(Docker named volumes/ext4/tmpfs) and **fails closed** on FUSE/9p/virtiofs and
OverlayFS. Docker Desktop host-bind mounts report `fakeowner`/FUSE; run this
fixture on a Linux host or put the work directory on a native volume. On those
unsupported mounts the command returns a clear "native volume" error instead
of running with weaker isolation.

Symlink boundary check: the executor can write the shared work dir, so plant a
link the backend might follow and confirm it is refused:

```bash
docker compose -f test/e2e/docker-compose.yml exec -T executor \
  sh -c 'mkdir -p /tmp/heph-e2e/work/favicon && \
         ln -sf /tmp/heph-e2e/config/config.yaml /tmp/heph-e2e/work/favicon/leak.png'
curl -i http://127.0.0.1:8081/api/v1/webscan/favicon/leak.png   # expect 403
```

Startup guards: the executor refuses to start when it sees
`HEPHAESTUS_DB_*` / `HEPHAESTUS_JWT*` / `HEPHAESTUS_CONFIG_DIR`, a docker socket,
or the host root bind-mounted as its workspace.
