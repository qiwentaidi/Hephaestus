#!/usr/bin/env bash
# Host-side network policy for the web executor.
#
# The executor keeps normal target access. This policy removes the host,
# platform services (backend/DB/updater/Docker API), cloud metadata and other
# task-worker Docker networks from its reach. It is deliberately host-side:
# the executor itself keeps no NET_ADMIN/SYS_ADMIN capability.
set -euo pipefail

BRIDGE="${HEPHAESTUS_EXECUTOR_BRIDGE:-heph-exec-net}"
# Linux interface names are limited to 15 bytes; Docker reports a long name as
# "numerical result out of range" while creating the network.
if [[ ${#BRIDGE} -gt 15 ]]; then
  echo "executor bridge name must be at most 15 characters: $BRIDGE" >&2
  exit 1
fi
INPUT_CHAIN="HEPH-EXEC-INPUT"
FORWARD_CHAIN="HEPH-EXEC-FWD"

if [[ "${1:-}" == "--cleanup" ]]; then
  cleanup=1
else
  cleanup=0
fi

if [[ "$(id -u)" -ne 0 ]]; then
  echo "run as root (the policy is installed on the Docker host, not inside the executor)" >&2
  exit 1
fi
command -v iptables >/dev/null || { echo "iptables is required" >&2; exit 1; }
command -v docker >/dev/null || { echo "docker is required" >&2; exit 1; }

ipt() { iptables -w 5 "$@"; }
ip6t() { ip6tables -w 5 "$@"; }

remove_jumps() {
  local tool="$1" table="$2" chain="$3"
  while "$tool" -w 5 -C "$table" -j "$chain" >/dev/null 2>&1; do
    "$tool" -w 5 -D "$table" -j "$chain"
  done
}

cleanup_policy() {
  remove_jumps iptables INPUT "$INPUT_CHAIN"
  remove_jumps iptables DOCKER-USER "$FORWARD_CHAIN"
  ipt -N "$INPUT_CHAIN" >/dev/null 2>&1 || true
  ipt -N "$FORWARD_CHAIN" >/dev/null 2>&1 || true
  ipt -F "$INPUT_CHAIN" >/dev/null 2>&1 || true
  ipt -F "$FORWARD_CHAIN" >/dev/null 2>&1 || true
  ipt -X "$INPUT_CHAIN" >/dev/null 2>&1 || true
  ipt -X "$FORWARD_CHAIN" >/dev/null 2>&1 || true
  if command -v ip6tables >/dev/null; then
    remove_jumps ip6tables INPUT "$INPUT_CHAIN"
    remove_jumps ip6tables DOCKER-USER "$FORWARD_CHAIN"
    ip6t -N "$INPUT_CHAIN" >/dev/null 2>&1 || true
    ip6t -N "$FORWARD_CHAIN" >/dev/null 2>&1 || true
    ip6t -F "$INPUT_CHAIN" >/dev/null 2>&1 || true
    ip6t -F "$FORWARD_CHAIN" >/dev/null 2>&1 || true
    ip6t -X "$INPUT_CHAIN" >/dev/null 2>&1 || true
    ip6t -X "$FORWARD_CHAIN" >/dev/null 2>&1 || true
  fi
  echo "removed executor network policy for $BRIDGE"
}

if [[ "$cleanup" == "1" ]]; then
  cleanup_policy
  exit 0
fi

ip link show dev "$BRIDGE" >/dev/null 2>&1 || {
  echo "bridge $BRIDGE not found; start the executor compose first (network label com.hephaestus.executor)" >&2
  exit 1
}
ipt -S DOCKER-USER >/dev/null 2>&1 || {
  echo "DOCKER-USER chain not found; Docker must manage iptables on this host" >&2
  exit 1
}

declare -A executor_ids=()
while read -r id; do
  [[ -n "$id" ]] && executor_ids["$id"]=1
done < <(docker network ls -q --filter label=com.hephaestus.executor=true 2>/dev/null || true)

declare -A seen4=() seen6=()
v4_subnets=()
v6_subnets=()

add_subnet() {
  local subnet="${1//[[:space:]]/}"
  [[ -z "$subnet" || "$subnet" == "<nil>" || "$subnet" == "0.0.0.0/0" || "$subnet" == "::/0" ]] && return
  if [[ "$subnet" == *:* ]]; then
    [[ -n "${seen6[$subnet]:-}" ]] && return
    seen6["$subnet"]=1
    v6_subnets+=("$subnet")
  else
    [[ -n "${seen4[$subnet]:-}" ]] && return
    seen4["$subnet"]=1
    v4_subnets+=("$subnet")
  fi
}

collect_label() {
  local label="$1" id subnet
  while read -r id; do
    [[ -z "$id" ]] && continue
    if [[ -n "${executor_ids[$id]:-}" ]]; then
      continue
    fi
    while read -r subnet; do
      add_subnet "$subnet"
    done < <(docker network inspect "$id" --format '{{range .IPAM.Config}}{{println .Subnet}}{{end}}' 2>/dev/null || true)
  done < <(docker network ls -q --filter "label=$label" 2>/dev/null || true)
}

# Platform and future task-worker networks are labelled; target networks are
# deliberately not labelled, so ordinary Docker-hosted targets stay reachable.
collect_label com.hephaestus.platform=true
collect_label com.hephaestus.task=true

if [[ -n "${HEPHAESTUS_EXECUTOR_BLOCKED_CIDRS:-}" ]]; then
  IFS=', ' read -r -a extra_cidrs <<< "${HEPHAESTUS_EXECUTOR_BLOCKED_CIDRS}"
  for subnet in "${extra_cidrs[@]}"; do
    add_subnet "$subnet"
  done
fi

# Cloud instance metadata and platform credential endpoints.
for subnet in 169.254.169.254/32 169.254.170.2/32 169.254.0.23/32 100.100.100.200/32; do
  add_subnet "$subnet"
done
for subnet in fd00:ec2::254/128; do
  add_subnet "$subnet"
done

# Host-local traffic from the executor bridge is never allowed. External
# targets reach the host via FORWARD, not INPUT, and therefore remain reachable.
ipt -N "$INPUT_CHAIN" >/dev/null 2>&1 || true
ipt -F "$INPUT_CHAIN"
ipt -A "$INPUT_CHAIN" -i "$BRIDGE" -j DROP
remove_jumps iptables INPUT "$INPUT_CHAIN"
ipt -I INPUT 1 -j "$INPUT_CHAIN"

ipt -N "$FORWARD_CHAIN" >/dev/null 2>&1 || true
ipt -F "$FORWARD_CHAIN"
for subnet in "${v4_subnets[@]}"; do
  ipt -A "$FORWARD_CHAIN" -i "$BRIDGE" -d "$subnet" -j DROP
done
remove_jumps iptables DOCKER-USER "$FORWARD_CHAIN"
ipt -I DOCKER-USER 1 -j "$FORWARD_CHAIN"

if command -v ip6tables >/dev/null 2>&1; then
  ip6t -N "$INPUT_CHAIN" >/dev/null 2>&1 || true
  ip6t -F "$INPUT_CHAIN"
  ip6t -A "$INPUT_CHAIN" -i "$BRIDGE" -j DROP
  remove_jumps ip6tables INPUT "$INPUT_CHAIN"
  ip6t -I INPUT 1 -j "$INPUT_CHAIN"

  if ip6t -S DOCKER-USER >/dev/null 2>&1; then
    ip6t -N "$FORWARD_CHAIN" >/dev/null 2>&1 || true
    ip6t -F "$FORWARD_CHAIN"
    for subnet in "${v6_subnets[@]}"; do
      ip6t -A "$FORWARD_CHAIN" -i "$BRIDGE" -d "$subnet" -j DROP
    done
    remove_jumps ip6tables DOCKER-USER "$FORWARD_CHAIN"
    ip6t -I DOCKER-USER 1 -j "$FORWARD_CHAIN"
  fi
fi

echo "installed executor network policy for $BRIDGE"
echo "  host INPUT blocked; platform/task Docker subnets: ${#v4_subnets[@]} IPv4, ${#v6_subnets[@]} IPv6; metadata blocked"
echo "  target/internet traffic remains allowed; untrusted target networks should not carry com.hephaestus.platform/task labels"
