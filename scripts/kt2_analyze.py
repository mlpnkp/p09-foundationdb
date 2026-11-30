#!/usr/bin/env python3
"""Analyze the checkpoint-2 fault run from the load journal and event log."""

from __future__ import annotations

import argparse
import csv
import json
import statistics
from pathlib import Path

NS = 1_000_000_000


def read_jsonl(path: Path) -> list[dict]:
    rows: list[dict] = []
    with path.open(encoding="utf-8") as source:
        for number, line in enumerate(source, 1):
            if not line.strip():
                continue
            try:
                rows.append(json.loads(line))
            except json.JSONDecodeError as error:
                raise ValueError(f"{path}:{number}: invalid JSON: {error}") from error
    return rows


def event_by_name(events: list[dict], name: str) -> dict:
    matches = [event for event in events if event.get("event") == name]
    if not matches:
        raise ValueError(f"event {name!r} is missing")
    return matches[0]


def optional_event(events: list[dict], name: str) -> dict | None:
    return next((event for event in events if event.get("event") == name), None)


def committed_in_window(commits: list[int], start_ns: int, end_ns: int) -> int:
    return sum(start_ns <= timestamp < end_ns for timestamp in commits)


def analyze(journal: list[dict], events: list[dict], window_seconds: int = 10) -> tuple[dict, list[dict]]:
    if window_seconds <= 0:
        raise ValueError("window must be positive")
    kill = optional_event(events, "kill_confirmed") or event_by_name(events, "kill")
    restart = event_by_name(events, "restart")
    canary = event_by_name(events, "canary_check")
    kill_ns = int(kill["time_ns"])
    restart_ns = int(restart["time_ns"])
    window_ns = window_seconds * NS

    commits = sorted(
        int(row["end_ns"])
        for row in journal
        if row.get("outcome") == "committed" and int(row.get("end_ns", 0)) > 0
    )
    if not commits:
        raise ValueError("journal contains no committed transactions")

    pre_windows: list[dict] = []
    for index in range(-3, 0):
        start_ns = kill_ns + index * window_ns
        end_ns = start_ns + window_ns
        count = committed_in_window(commits, start_ns, end_ns)
        pre_windows.append(
            {
                "kind": "baseline",
                "start_s": index * window_seconds,
                "end_s": (index + 1) * window_seconds,
                "committed": count,
                "throughput": count / window_seconds,
            }
        )
    baseline_rates = [window["throughput"] for window in pre_windows]
    if min(baseline_rates) <= 0:
        raise ValueError("three complete non-empty baseline windows are required before kill")
    baseline = statistics.median(baseline_rates)
    threshold = 0.9 * baseline

    last_ns = max(int(row.get("end_ns", 0)) for row in journal)
    post_windows: list[dict] = []
    index = 0
    while kill_ns + (index + 1) * window_ns <= last_ns:
        start_ns = kill_ns + index * window_ns
        end_ns = start_ns + window_ns
        count = committed_in_window(commits, start_ns, end_ns)
        post_windows.append(
            {
                "kind": "after_kill",
                "start_s": index * window_seconds,
                "end_s": (index + 1) * window_seconds,
                "committed": count,
                "throughput": count / window_seconds,
            }
        )
        index += 1

    recovered_at_s = None
    recovery_pair = None
    for index in range(len(post_windows) - 1):
        first, second = post_windows[index : index + 2]
        if first["throughput"] >= threshold and second["throughput"] >= threshold:
            recovered_at_s = first["start_s"]
            recovery_pair = [first["throughput"], second["throughput"]]
            break

    first_commit_ns = min((timestamp for timestamp in commits if timestamp >= kill_ns), default=None)
    probe = optional_event(events, "probe_write_committed")
    fully_before = optional_event(events, "fully_recovered_before_restart")
    fully_after = optional_event(events, "fully_recovered_after_restart") or optional_event(events, "fully_recovered")
    fully_before_ns = int(fully_before["time_ns"]) if fully_before else None
    fully_after_ns = int(fully_after["time_ns"]) if fully_after else None

    result = {
        "journal_attempts": len(journal),
        "logical_commits": len(commits),
        "victim": kill.get("victim"),
        "victim_address": kill.get("address"),
        "victim_roles": kill.get("roles"),
        "kill_time_ns": kill_ns,
        "restart_time_ns": restart_ns,
        "restart_after_kill_s": round((restart_ns - kill_ns) / NS, 3),
        "first_commit_after_kill_s": (
            round((first_commit_ns - kill_ns) / NS, 3) if first_commit_ns is not None else None
        ),
        "first_commit_after_kill_ms": (
            round((first_commit_ns - kill_ns) / 1_000_000, 3) if first_commit_ns is not None else None
        ),
        "first_commit_before_restart": bool(first_commit_ns is not None and first_commit_ns < restart_ns),
        "probe_write_after_kill_s": (
            round((int(probe["time_ns"]) - kill_ns) / NS, 3) if probe is not None else None
        ),
        "probe_write_before_restart": bool(probe is not None and int(probe["time_ns"]) < restart_ns),
        "fully_recovered_before_restart_s": (
            round((fully_before_ns - kill_ns) / NS, 3) if fully_before_ns is not None else None
        ),
        "fully_recovered_after_restart_s": (
            round((fully_after_ns - restart_ns) / NS, 3) if fully_after_ns is not None else None
        ),
        "baseline_window_s": window_seconds,
        "baseline_throughput_txn_s": round(baseline, 3),
        "recovery_threshold_txn_s": round(threshold, 3),
        "throughput_recovered_after_kill_s": recovered_at_s,
        "throughput_recovery_confirmed_after_kill_s": (
            recovered_at_s + 2 * window_seconds if recovered_at_s is not None else None
        ),
        "recovery_pair_txn_s": recovery_pair,
        "canary_total": int(canary.get("total", 0)),
        "canary_missing": int(canary.get("missing", -1)),
        "correctness_pass": int(canary.get("missing", -1)) == 0,
    }
    return result, pre_windows + post_windows


def write_markdown(path: Path, result: dict, windows: list[dict]) -> None:
    pair = result["recovery_pair_txn_s"]
    pair_text = "not reached" if pair is None else f"{pair[0]:.1f}, {pair[1]:.1f} txn/s"
    first_commit_ms = result["first_commit_after_kill_ms"]
    first_commit_text = "not observed" if first_commit_ms is None else f"{first_commit_ms:.3f} ms"
    probe_s = result["probe_write_after_kill_s"]
    probe_text = "not observed" if probe_s is None else f"{probe_s:.3f} s"
    fully_before = result["fully_recovered_before_restart_s"]
    fully_before_text = "not observed" if fully_before is None else f"{fully_before:.3f} s after SIGKILL"
    fully_after = result["fully_recovered_after_restart_s"]
    fully_after_text = "not observed" if fully_after is None else f"{fully_after:.3f} s after restart"
    lines = [
        "# Checkpoint 2 fault-run result",
        "",
        f"- Victim: `{result['victim']}` at `{result['victim_address']}`; roles: `{result['victim_roles']}`.",
        f"- Restart: {result['restart_after_kill_s']:.3f} s after SIGKILL.",
        f"- First committed load transaction observed in the journal: {first_commit_text} "
        f"after confirmed SIGKILL; "
        f"before restart: `{str(result['first_commit_before_restart']).lower()}`.",
        f"- Independent probe write: {probe_text} after confirmed SIGKILL; "
        f"before restart: `{str(result['probe_write_before_restart']).lower()}`.",
        f"- `fully_recovered` before restart: {fully_before_text}; "
        f"after restart: {fully_after_text}.",
        f"- Baseline median: {result['baseline_throughput_txn_s']:.1f} txn/s; "
        f"90% threshold: {result['recovery_threshold_txn_s']:.1f} txn/s.",
        f"- Throughput recovery window starts: {result['throughput_recovered_after_kill_s']} s after SIGKILL; "
        f"confirmed after the second full window at {result['throughput_recovery_confirmed_after_kill_s']} s; "
        f"qualifying windows: {pair_text}.",
        f"- Acknowledged canaries after recovery: "
        f"{result['canary_total'] - result['canary_missing']}/{result['canary_total']} present; "
        f"correctness pass: `{str(result['correctness_pass']).lower()}`.",
        "",
        "| Window | Relative interval, s | Committed | Throughput, txn/s |",
        "|---|---:|---:|---:|",
    ]
    for window in windows:
        lines.append(
            f"| {window['kind']} | {window['start_s']}..{window['end_s']} | "
            f"{window['committed']} | {window['throughput']:.1f} |"
        )
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("journal", type=Path)
    parser.add_argument("events", type=Path)
    parser.add_argument("--out-dir", type=Path, required=True)
    parser.add_argument("--window", type=int, default=10)
    args = parser.parse_args()

    args.out_dir.mkdir(parents=True, exist_ok=True)
    result, windows = analyze(read_jsonl(args.journal), read_jsonl(args.events), args.window)
    (args.out_dir / "analysis.json").write_text(
        json.dumps(result, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
    )
    with (args.out_dir / "recovery-windows.csv").open("w", newline="", encoding="utf-8") as target:
        writer = csv.DictWriter(target, fieldnames=["kind", "start_s", "end_s", "committed", "throughput"], lineterminator="\n")
        writer.writeheader()
        writer.writerows(windows)
    write_markdown(args.out_dir / "summary.md", result, windows)
    print((args.out_dir / "summary.md").read_text(encoding="utf-8"), end="")


if __name__ == "__main__":
    main()
