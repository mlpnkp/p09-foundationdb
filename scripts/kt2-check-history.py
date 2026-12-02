#!/usr/bin/env python3
"""Check serializability and final state for the project's read-modify-write workload."""

import argparse
from collections import Counter, defaultdict, deque
import gzip
import json
from pathlib import Path


def records(path):
    opener = gzip.open if path.suffix == ".gz" else open
    with opener(path, "rt", encoding="utf-8") as stream:
        for line in stream:
            yield json.loads(line)


def check(journal, final=None, resolution=None):
    problems = Counter()
    examples = {}

    def report(kind, *details):
        problems[kind] += 1
        examples.setdefault(kind, details)

    resolution = resolution or {}
    applied = set(resolution.get("unknown_applied", []))
    rejected = set(resolution.get("unknown_not_applied", []))
    resolved = applied | rejected
    acknowledged = set()
    unknown = set()
    unresolved = set()
    seen = set()
    previous = defaultdict(dict)
    for row in journal:
        attempt = f"{row['txn']}/{row['attempt']}"
        if attempt in seen:
            raise ValueError(f"duplicate attempt {attempt}")
        seen.add(attempt)
        outcome = row["outcome"]
        if outcome == "unknown":
            unknown.add(attempt)
            if attempt not in resolved:
                unresolved.add(attempt)
            if attempt not in applied:
                continue
        elif outcome == "committed":
            acknowledged.add(attempt)
        elif outcome in {"conflict", "aborted"}:
            continue
        else:
            raise ValueError(f"unsupported outcome {outcome!r}")

        reads = {record["k"]: record.get("v") for record in row["reads"]}
        writes = {record["k"]: record["v"] for record in row["writes"]}
        if (len(reads) != len(row["reads"]) or len(writes) != len(row["writes"])
                or not writes or reads.keys() != writes.keys()
                or any(value != attempt for value in writes.values())):
            raise ValueError(f"attempt {attempt} does not match the workload format")
        for key, value in reads.items():
            previous[key][attempt] = value

    if applied & rejected or resolved - unknown:
        raise ValueError("resolution does not match unknown attempts in the journal")

    # Each write must immediately follow the version it read on that key.
    # With one successor per version, these edges enforce every key's order.
    outgoing = defaultdict(list)
    indegree = dict.fromkeys(acknowledged | applied, 0)
    for key, versions in previous.items():
        successor = {}
        for writer, predecessor in versions.items():
            if predecessor in successor:
                report("lost_update", key, predecessor, successor[predecessor], writer)
            successor[predecessor] = writer
            if predecessor is None:
                continue
            if predecessor not in versions:
                if not unresolved:
                    report("unexplained_read", key, writer, predecessor)
                continue
            outgoing[predecessor].append(writer)
            indegree[writer] += 1

    ready = deque(writer for writer, count in indegree.items() if count == 0)
    ordered = 0
    while ready:
        ordered += 1
        for writer in outgoing.get(ready.popleft(), ()):
            indegree[writer] -= 1
            if indegree[writer] == 0:
                ready.append(writer)
    if ordered != len(indegree):
        blocked = min(writer for writer, count in indegree.items() if count)
        report("dependency_cycle", {"blocked_attempt": blocked})

    missing = None
    if final is not None and not unresolved:
        missing = 0
        for key in sorted(previous.keys() | final.keys()):
            versions = previous.get(key, {})
            value = final.get(key)
            visited = set()
            while value is not None and value in versions and value not in visited:
                visited.add(value)
                value = versions[value]
            if value is not None:
                report("invalid_final_chain", key, value)
            for writer in versions.keys() - visited:
                if writer in acknowledged:
                    missing += 1
                report("write_outside_final_chain", key)

    return {
        "serializability": (
            "fail" if any(problems[kind] for kind in
                          ("lost_update", "unexplained_read", "dependency_cycle"))
            else "inconclusive" if unresolved else "pass"
        ),
        "final_state": (
            "not_checked" if final is None else "inconclusive" if missing is None
            else "fail" if problems["invalid_final_chain"] or problems["write_outside_final_chain"]
            else "pass"
        ),
        "acknowledged_attempts": len(acknowledged),
        "unknown_applied": len(applied),
        "unknown_not_applied": len(rejected),
        "unknown_unresolved": len(unresolved),
        "keys_written": len(previous),
        "acknowledged_key_writes_outside_final_chains": missing,
        "violations": dict(problems),
        "examples": examples,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("journal", type=Path)
    parser.add_argument("--final", type=Path)
    parser.add_argument("--resolution", type=Path)
    args = parser.parse_args()
    final = None
    if args.final is not None:
        final = {}
        for record in records(args.final):
            if record["type"] == "key":
                if record["k"] in final:
                    parser.error(f"duplicate final key {record['k']}")
                final[record["k"]] = record.get("v")
    resolution = None
    if args.resolution is not None:
        resolution = json.loads(args.resolution.read_text(encoding="utf-8"))
        if resolution.get("consistent") is not True:
            parser.error("resolution must be consistent")
        if resolution.get("conclusive") is not True:
            parser.error("resolution must be conclusive")
    try:
        result = check(records(args.journal), final, resolution)
    except ValueError as error:
        parser.error(str(error))
    print(json.dumps(result, indent=2, sort_keys=True))
    verdicts = {result["serializability"], result["final_state"]}
    if "fail" in verdicts:
        return 1
    return 2 if "inconclusive" in verdicts else 0


if __name__ == "__main__":
    raise SystemExit(main())
