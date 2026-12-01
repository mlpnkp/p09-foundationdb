#!/usr/bin/env bash
# Role A part of the checkpoint-2 scenario: after scripts/kt2-run.sh <name>,
# stores the final state read by loadgen, resolves `unknown` attempts by their
# markers and checks the marker mechanism on the run and on a tampered copy.
# Usage: scripts/kt2-resolve.sh <name>
set -euo pipefail

name="$1"
root="$(cd "$(dirname "$0")/.." && pwd)"
out="$root/results/checkpoint-2/$name"
final="$root/results/runs/$name.final.jsonl"
[[ -f "$out/journal.jsonl" && -f "$final" ]] || { echo "run $name first: scripts/kt2-run.sh $name" >&2; exit 2; }

cp "$final" "$out/final.jsonl"
resolve() {
  docker run --rm -v "$out:/run" --entrypoint resolve p09-loadgen -journal /run/journal.jsonl "$@"
}

echo "[1/3] Resolve unknown attempts and check markers"
resolve -final /run/final.jsonl -out /run/resolution.json | tee "$out/resolution.txt"

echo "[2/3] Tampered copy: drop the marker of one committed attempt, resolve must fail"
victim="$(python3 -I - "$out/journal.jsonl" <<'PY'
import json, sys
for line in open(sys.argv[1], encoding="utf-8"):
    row = json.loads(line)
    if row["outcome"] == "committed":
        print(f'{row["txn"]}/{row["attempt"]}')
        break
PY
)"
grep -v "\"m\":\"$victim\"" "$out/final.jsonl" >"$out/final-tampered.jsonl"
if resolve -final /run/final-tampered.jsonl >"$out/tamper-check.txt" 2>&1; then
  echo "tampered final state passed: marker check is broken" >&2
  exit 1
fi
grep -q "committed without marker 1," "$out/tamper-check.txt"
echo "removed marker $victim: resolve failed as expected" | tee -a "$out/tamper-check.txt"
rm "$out/final-tampered.jsonl"

echo "[3/3] Cross-check unknown attempts against their retries"
python3 -I "$root/scripts/kt2_unknown.py" "$out" | tee "$out/unknown-retries.txt"

gzip -9 -n -c "$out/final.jsonl" >"$out/final.jsonl.gz"
added="final.jsonl final.jsonl.gz resolution.json tamper-check.txt unknown-retries.txt"
(cd "$out" && { grep -v -E "  ($(echo $added | tr ' ' '|' | sed 's/\./\\./g'))\$" SHA256SUMS || true; shasum -a 256 $added; } >SHA256SUMS.new && mv SHA256SUMS.new SHA256SUMS)
echo "Artifacts: $out/resolution.json, $out/tamper-check.txt, $out/final.jsonl.gz"
