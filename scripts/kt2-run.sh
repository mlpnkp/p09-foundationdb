#!/usr/bin/env bash
# One end-to-end checkpoint-2 scenario: sustained load, a role-aware SIGKILL,
# delayed restart, recovery measurements, and a canary durability check.
set -euo pipefail

name="${1:-kt2-fault}"
duration="${DURATION:-110s}"
kill_after="${KILL_AFTER:-40}"
restart_after="${RESTART_AFTER:-15}"
hot="${HOT_KEYS:-1000}"
seed="${SEED:-2}"
canaries="${CANARIES:-100}"

root="$(cd "$(dirname "$0")/.." && pwd)"
compose="$root/scripts/compose.sh"
out="$root/results/checkpoint-2/$name"
events="$out/events.jsonl"

# Do not touch another checkout's fixed-name Compose project or its network.
export COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-p09-fdb-kt2}"
export FDB_SUBNET_PREFIX="${FDB_SUBNET_PREFIX:-10.89.10}"

if [[ -e "$out" ]]; then
  echo "result directory already exists: $out" >&2
  exit 2
fi
mkdir -p "$out" "$root/results/runs"

emit_event() {
  python3 - "$events" "$@" <<'PY'
import json, sys, time
path, name, *pairs = sys.argv[1:]
event = {"event": name, "time_ns": time.time_ns()}
for pair in pairs:
    key, value = pair.split("=", 1)
    try:
        event[key] = json.loads(value)
    except json.JSONDecodeError:
        event[key] = value
with open(path, "a", encoding="utf-8") as target:
    target.write(json.dumps(event, ensure_ascii=False) + "\n")
PY
}

load_pid=""
victim=""
victim_running=1
cleanup() {
  status=$?
  trap - EXIT INT TERM
  if [[ -n "$load_pid" ]] && kill -0 "$load_pid" 2>/dev/null; then
    kill "$load_pid" 2>/dev/null || true
    wait "$load_pid" 2>/dev/null || true
  fi
  if [[ -n "$victim" && "$victim_running" -eq 0 ]]; then
    (cd "$root/cluster" && "$compose" up -d "$victim") >/dev/null 2>&1 || true
  fi
  "$root/scripts/cluster-down.sh" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT INT TERM

exec > >(tee "$out/run.log") 2>&1
echo "KT2 scenario: $name"
echo "Configuration: duration=$duration kill_after=${kill_after}s restart_after=${restart_after}s hot=$hot seed=$seed canaries=$canaries"

python3 - "$out/config.json" "$name" "$duration" "$kill_after" "$restart_after" "$hot" "$seed" "$canaries" <<'PY'
import json, platform, sys
path, name, duration, kill_after, restart_after, hot, seed, canaries = sys.argv[1:]
config = {
    "name": name,
    "foundationdb": "8.0.0",
    "cluster": "5 processes / 5 zones / double ssd / 3 coordinators",
    "load": {"duration": duration, "clients": 8, "keys_per_txn": 4, "hot_keys": int(hot), "seed": int(seed)},
    "fault": {"kill_after_s": int(kill_after), "restart_after_s": int(restart_after), "signal": "SIGKILL", "role": "log"},
    "canaries": int(canaries),
    "host": {"system": platform.system(), "machine": platform.machine()},
}
with open(path, "w", encoding="utf-8") as target:
    json.dump(config, target, ensure_ascii=False, indent=2)
    target.write("\n")
PY

echo "[1/7] Build load image and start a clean cluster"
make -C "$root" image >/dev/null
"$root/scripts/cluster-down.sh" >/dev/null 2>&1 || true
"$root/scripts/cluster-up.sh" >"$out/preflight-status.txt"
"$root/scripts/roles.sh" >"$out/roles-before-load.txt"
emit_event preflight "status=fully_recovered"

echo "[2/7] Write $canaries acknowledged canaries"
canary_cmd="writemode on;"
for i in $(seq 1 "$canaries"); do canary_cmd+=" set kt2/canary/$i v$i;"; done
(cd "$root/cluster" && "$compose" exec -T fdb1 fdbcli --timeout 15 --exec "$canary_cmd") >/dev/null
emit_event canaries_written "total=$canaries"

echo "[3/7] Start load for $duration"
"$root/scripts/load.sh" "$name" -hot "$hot" -duration "$duration" -seed "$seed" >"$out/load.log" 2>&1 &
load_pid=$!
emit_event load_started "pid=$load_pid"
sleep "$kill_after"

echo "[4/7] Resolve current log role and inject SIGKILL"
roles="$($root/scripts/roles.sh)"
printf '%s\n' "$roles" >"$out/roles-at-kill.txt"
role_line=""
address=""
for service in fdb2 fdb3 fdb4 fdb5 fdb1; do
  ip="$(cd "$root/cluster" && "$compose" exec -T "$service" hostname -i | tr -d '\r' | awk '{print $1}')"
  line="$(printf '%s\n' "$roles" | awk -v target="$ip:4500" '$1 == target {print; exit}')"
  if [[ " $line " =~ [[:space:]]log[[:space:]] ]]; then
    victim="$service"
    address="$ip:4500"
    role_line="$(printf '%s\n' "$line" | cut -d' ' -f3-)"
    break
  fi
done
if [[ -z "$victim" ]]; then
  echo "no current log process found" >&2
  exit 1
fi
emit_event kill_requested "victim=$victim" "address=$address" "roles=$role_line"
(cd "$root/cluster" && "$compose" kill -s KILL "$victim") >/dev/null
victim_running=0
emit_event kill_confirmed "victim=$victim" "address=$address" "roles=$role_line"
echo "Killed $victim ($address), roles: $role_line"

cli_service=fdb1
[[ "$victim" == "fdb1" ]] && cli_service=fdb2
write_deadline=$((SECONDS + restart_after))
probe_committed=0
fully_before_restart=0
while ((SECONDS < write_deadline)); do
  if [[ "$probe_committed" -eq 0 ]] && (cd "$root/cluster" && "$compose" exec -T "$cli_service" fdbcli --timeout 1 --exec \
      'writemode on; set kt2/after-kill 1') 2>/dev/null | grep -q 'Committed'; then
    emit_event probe_write_committed
    probe_committed=1
    echo "Probe write committed before restart"
  fi
  if [[ "$fully_before_restart" -eq 0 ]]; then
    status_json="$(cd "$root/cluster" && "$compose" exec -T "$cli_service" fdbcli --exec 'status json' --timeout 2 2>/dev/null || true)"
    if printf '%s' "$status_json" | python3 -c 'import json,sys; s=json.load(sys.stdin); raise SystemExit(0 if s["cluster"].get("recovery_state",{}).get("name")=="fully_recovered" else 1)' 2>/dev/null; then
      emit_event fully_recovered_before_restart
      fully_before_restart=1
      echo "Cluster reached fully_recovered before restart"
    fi
  fi
  sleep 0.5
done

echo "[5/7] Restart $victim after ${restart_after}s"
emit_event restart "victim=$victim"
(cd "$root/cluster" && "$compose" up -d "$victim") >/dev/null
victim_running=1

fully=0
for _ in $(seq 1 60); do
  status_json="$(cd "$root/cluster" && "$compose" exec -T "$cli_service" fdbcli --exec 'status json' --timeout 5 2>/dev/null || true)"
  if printf '%s' "$status_json" | python3 -c 'import json,sys; s=json.load(sys.stdin); raise SystemExit(0 if s["cluster"].get("recovery_state",{}).get("name")=="fully_recovered" else 1)' 2>/dev/null; then
    emit_event fully_recovered_after_restart
    fully=1
    echo "Cluster returned to fully_recovered"
    break
  fi
  sleep 1
done
if [[ "$fully" -ne 1 ]]; then
  echo "cluster did not return to fully_recovered in 60 seconds" >&2
  exit 1
fi

echo "[6/7] Verify acknowledged canaries and wait for load"
missing=0
for i in $(seq 1 "$canaries"); do
  if ! (cd "$root/cluster" && "$compose" exec -T "$cli_service" fdbcli --timeout 5 --exec "get kt2/canary/$i") | grep -q "is \`v$i'"; then
    missing=$((missing + 1))
  fi
done
emit_event canary_check "total=$canaries" "missing=$missing"
echo "Canaries present: $((canaries - missing))/$canaries"
if [[ "$missing" -ne 0 ]]; then
  echo "acknowledged canaries were lost" >&2
  exit 1
fi

wait "$load_pid"
load_pid=""
cp "$root/results/runs/$name.jsonl" "$out/journal.jsonl"
if [[ -f "$root/results/runs/$name.final.jsonl" ]]; then
  cp "$root/results/runs/$name.final.jsonl" "$out/final.jsonl"
fi
"$root/scripts/roles.sh" >"$out/roles-after-recovery.txt"

echo "[7/7] Analyze recovery windows"
python3 "$root/scripts/kt2_analyze.py" "$out/journal.jsonl" "$events" --out-dir "$out"
python3 - "$out/journal.jsonl" "$events" "$out/journal-sample.jsonl" <<'PY'
import json, sys
journal_path, events_path, output_path = sys.argv[1:]
events = [json.loads(line) for line in open(events_path, encoding="utf-8")]
kill = next(e["time_ns"] for e in events if e["event"] == "kill_confirmed")
rows = [json.loads(line) for line in open(journal_path, encoding="utf-8")]
rows = sorted(rows, key=lambda row: abs(int(row.get("end_ns", 0)) - kill))[:100]
rows.sort(key=lambda row: int(row.get("end_ns", 0)))
with open(output_path, "w", encoding="utf-8") as target:
    for row in rows:
        target.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")
PY
gzip -9 -c "$out/journal.jsonl" >"$out/journal.jsonl.gz"
(cd "$out" && shasum -a 256 \
  journal.jsonl journal.jsonl.gz events.jsonl analysis.json journal-sample.jsonl \
  recovery-windows.csv summary.md config.json >SHA256SUMS)
echo "Artifacts: $out"
