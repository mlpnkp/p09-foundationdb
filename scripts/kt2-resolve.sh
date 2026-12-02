#!/usr/bin/env bash
# Role A part of the checkpoint-2 scenario: after scripts/kt2-run.sh <name>,
# resolves `unknown` attempts by their markers, checks resolve on a copy of the
# final state without one marker and cross-checks markers with retry reads.
# Usage: scripts/kt2-resolve.sh <name>
set -euo pipefail

name="$1"
root="$(cd "$(dirname "$0")/.." && pwd)"
out="$root/results/checkpoint-2/$name"
[[ -f "$out/journal.jsonl" && -f "$out/final.jsonl" ]] || {
  echo "no journal.jsonl and final.jsonl in $out: run scripts/kt2-run.sh $name, see load.log for a failed final read" >&2
  exit 2
}

resolve() {
  docker run --rm -v "$out:/run" --entrypoint resolve p09-loadgen -journal /run/journal.jsonl "$@"
}

echo "[1/3] Resolve unknown attempts and check markers"
resolve -final /run/final.jsonl -out /run/resolution.json | tee "$out/resolution.txt"

echo "[2/3] Tampered copy: drop the marker of one committed attempt, resolve must fail"
victim="$(python3 -c '
import json, sys
for line in open(sys.argv[1], encoding="utf-8"):
    row = json.loads(line)
    if row["outcome"] == "committed":
        print(row["txn"] + "/" + str(row["attempt"]))
        break
' "$out/journal.jsonl")"
grep -v -F "\"m\":\"$victim\"" "$out/final.jsonl" >"$out/final-tampered.jsonl"
if resolve -final /run/final-tampered.jsonl -out /run/tamper-resolution.json >"$out/tamper-check.txt" 2>&1; then
  echo "tampered final state passed: marker check is broken" >&2
  exit 1
fi
python3 -c '
import json, sys
lost = json.load(open(sys.argv[1], encoding="utf-8"))["committed_without_marker"]
if lost != [sys.argv[2]]:
    sys.exit(f"tampered copy reported {lost}, want [{sys.argv[2]}]")
' "$out/tamper-resolution.json" "$victim"
echo "removed marker $victim: resolve reported exactly it as committed without marker" | tee -a "$out/tamper-check.txt"
rm "$out/final-tampered.jsonl" "$out/tamper-resolution.json"

echo "[3/3] Cross-check unknown attempts against their retries"
python3 "$root/scripts/kt2_unknown.py" "$out" | tee "$out/unknown-retries.txt"

gzip -9 -n -c "$out/final.jsonl" >"$out/final.jsonl.gz"
(cd "$out" && find . -maxdepth 1 -type f ! -name SHA256SUMS ! -name run.log | sed 's|^\./||' | sort | xargs shasum -a 256 >SHA256SUMS)
echo "Artifacts: $out"
