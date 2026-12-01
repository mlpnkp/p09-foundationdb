"""Cross-checks marker resolution of `unknown` attempts against the journal.

For every resolved `unknown` attempt the next attempt of the same logical
transaction is found and its reads are compared with the attempt's own value.
A contradiction is a retry that read the value of an attempt the marker calls
not applied: that value can only exist if the attempt was applied. A retry of an
applied attempt that did not read its value is not a contradiction, because other
transactions may overwrite the keys in between; it is reported as "no evidence".
Times are relative to the confirmed SIGKILL from events.jsonl.

Usage: python3 scripts/kt2_unknown.py <run dir>
"""

import collections
import json
import sys
from pathlib import Path


def main(run: Path) -> int:
    rows = [json.loads(line) for line in open(run / "journal.jsonl", encoding="utf-8")]
    resolution = json.load(open(run / "resolution.json", encoding="utf-8"))
    events = {e["event"]: e["time_ns"] for e in map(json.loads, open(run / "events.jsonl", encoding="utf-8"))}
    kill, restart = events["kill_confirmed"], events["restart"]
    attempts = collections.defaultdict(dict)
    for row in rows:
        attempts[row["txn"]][row["attempt"]] = row

    print(f"restart at {(restart - kill) / 1e9:.2f} s after SIGKILL")
    print("attempt | error | marker | end after SIGKILL, s | retry outcome | retry read own value")
    contradictions = 0
    no_evidence = 0
    for applied, refs in ((True, resolution["unknown_applied"]), (False, resolution["unknown_not_applied"])):
        for ref in refs:
            txn, number = ref.rsplit("/", 1)
            first = attempts[txn][int(number)]
            retry = attempts[txn].get(int(number) + 1)
            seen = sum(1 for o in retry["reads"] if o.get("v") == ref) if retry else 0
            total = len(retry["reads"]) if retry else 0
            if seen > 0 and not applied:
                contradictions += 1
            if seen == 0 and applied:
                no_evidence += 1
            print(f"{ref} | {first['error']} | {'applied' if applied else 'not applied'} | "
                  f"{(first['end_ns'] - kill) / 1e9:.2f} | {retry['outcome'] if retry else '-'} | {seen}/{total}")
    print(f"unknown {len(resolution['unknown_applied']) + len(resolution['unknown_not_applied'])}, "
          f"retry read the value of a not applied attempt (contradiction): {contradictions}, "
          f"applied attempt not seen by its retry (no evidence): {no_evidence}")
    return 1 if contradictions else 0


if __name__ == "__main__":
    sys.exit(main(Path(sys.argv[1])))
