# Executor host network policy

The web executor must keep normal authorized-testing access:

- TCP/UDP/ICMP and raw sockets to target networks and the internet;
- target C2/HTTP callbacks and Docker-hosted target networks that are not
  labelled as platform/task networks.

It must not reach:

- the Docker host (including published backend/API/updater services);
- platform/control-plane services (backend API, embedded or external DB,
  updater, Docker API);
- other task-worker networks; cloud metadata endpoints.

The executor keeps only `CAP_NET_RAW` (no `NET_ADMIN`/`SYS_ADMIN`). Host and
platform isolation is therefore installed on the Linux Docker host by
[`apply.sh`](apply.sh), after the Compose network exists. This is a host-side
policy; it does not add a privileged container or a proxy, and it does not
touch the host-side MCP trust policy.

## Prerequisites

- Linux Docker host (Docker Desktop on macOS/Windows does not expose the host
  firewall in this form).
- `docker compose -f docker-compose.yml -f docker-compose.executor.yml up -d`
  has created the executor bridge named `heph-exec-net`.
- The platform network in `docker-compose.yml` carries
  `com.hephaestus.platform=true`. Future independent task-worker networks must
  carry `com.hephaestus.task=true`; target Docker networks must not carry either
  label.
- Existing networks must be recreated after changing those labels. Recreate the
  executor network as well after changing its bridge name or ICC option.
- The executor bridge has `com.docker.network.bridge.enable_icc=false`, so
  containers on that bridge (future separate workers) cannot talk to each other.

## Apply

```bash
sudo deploy/executor-network/apply.sh
```

The script is idempotent. It installs two `iptables`/`ip6tables` chains:

- `HEPH-EXEC-INPUT`: drops all executor-bridge traffic addressed to the host;
- `HEPH-EXEC-FWD`: (via `DOCKER-USER`) drops traffic from the executor bridge to
  Docker subnets labelled `com.hephaestus.platform=true` or
  `com.hephaestus.task=true`, cloud metadata endpoints, and optional CIDRs in
  `HEPHAESTUS_EXECUTOR_BLOCKED_CIDRS`.

External/LAN target traffic is forwarded normally, preserving raw/TCP/UDP/ICMP
testing. No target allowlist or HTTP proxy is introduced.

If the platform uses an external PostgreSQL or other platform service outside
the labelled Docker networks, add its CIDR(s):

```bash
sudo HEPHAESTUS_EXECUTOR_BLOCKED_CIDRS="10.20.30.40/32,192.168.50.10/32" \
  deploy/executor-network/apply.sh
```

The policy is not persistent across a host reboot. Re-run it after boot and
after recreating the executor network; for production, wire it into the host
network/Compose startup unit.

## Cleanup

```bash
sudo deploy/executor-network/apply.sh --cleanup
```

## Verify

From the host:

```bash
sudo iptables -S HEPH-EXEC-INPUT
sudo iptables -S HEPH-EXEC-FWD
```

From inside the executor, authorized targets must still work (including
`nmap -sS` and UDP/ICMP), while these must fail:

```bash
# host backend/API (published port is bound on the host)
gateway="$(ip route | awk '/^default/ {print $3; exit}')"
curl --max-time 3 "http://${gateway}:18181/healthz"

# cloud metadata
curl --max-time 3 http://169.254.169.254/latest/meta-data/
```

Do not use `docker exec` into the executor as a verification of the command
sandbox; use a task command for the per-task filesystem checks. The host
firewall applies to both the executor service process and its command children
because they share the bridge.

## Remaining boundary

The shared executor fallback still uses one network namespace for all commands:
task A can reach a listener that task B binds on the container's loopback, even
with this host policy. The per-task worker deployment
(`docker-compose.executor-workers.yml`) creates one worker per task/session
scope on this same bridge; the bridge has ICC disabled, so workers cannot reach
each other's loopback or container IP, and each worker has its own PID/network
namespace. The host policy covers all workers because they share the same
bridge. This policy still intentionally does not add `NET_ADMIN`/`SYS_ADMIN` to
the executor/worker. Host, platform networks and separately labelled
task-worker networks are covered.
