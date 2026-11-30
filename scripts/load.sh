#!/usr/bin/env bash
# Runs the load generator against the local cluster and prints the summary.
# The journal goes to results/runs/<name>.jsonl.
# Usage: scripts/load.sh <name> [loadgen flags...]
#   scripts/load.sh hot1000 -hot 1000 -duration 60s
set -euo pipefail

name="$1"; shift
root="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$root/results/runs"
subnet_prefix="${FDB_SUBNET_PREFIX:-10.89.9}"
cluster_file="p09:p09@${subnet_prefix}.11:4500,${subnet_prefix}.12:4500,${subnet_prefix}.13:4500"
network="${COMPOSE_PROJECT_NAME:-p09-fdb}_fdbnet"

docker run --rm --network "$network" \
  -v "$root/results/runs:/runs" \
  --entrypoint sh p09-loadgen -c '
    mkdir -p /etc/foundationdb && echo "$0" > /etc/foundationdb/fdb.cluster
    name="$1"; shift
    loadgen -out "/runs/$name.jsonl" "$@" && summary "/runs/$name.jsonl"
  ' "$cluster_file" "$name" "$@"
