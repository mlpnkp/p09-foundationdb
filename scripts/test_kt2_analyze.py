#!/usr/bin/env python3
import importlib.util
import unittest
from pathlib import Path

MODULE_PATH = Path(__file__).with_name("kt2_analyze.py")
SPEC = importlib.util.spec_from_file_location("kt2_analyze", MODULE_PATH)
assert SPEC and SPEC.loader
kt2_analyze = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(kt2_analyze)


class AnalyzeTest(unittest.TestCase):
    def test_recovery_events_and_canaries(self):
        ns = kt2_analyze.NS
        kill = 40 * ns
        journal = []
        for window_start in (10, 20, 30, 40, 50, 60):
            count = 10 if window_start != 40 else 5
            for offset in range(count):
                journal.append(
                    {
                        "txn": f"{window_start}-{offset}",
                        "end_ns": (window_start + 0.1 + offset / count * 9) * ns,
                        "outcome": "committed",
                    }
                )
        journal.append({"txn": "tail", "end_ns": 71 * ns, "outcome": "aborted"})
        events = [
            {"event": "kill_confirmed", "time_ns": kill, "victim": "fdb4", "address": "10.0.0.4", "roles": "log storage"},
            {"event": "probe_write_committed", "time_ns": 45 * ns},
            {"event": "restart", "time_ns": 55 * ns},
            {"event": "fully_recovered_before_restart", "time_ns": 50 * ns},
            {"event": "fully_recovered_after_restart", "time_ns": 57 * ns},
            {"event": "canary_check", "time_ns": 58 * ns, "total": 100, "missing": 0},
        ]
        result, windows = kt2_analyze.analyze(journal, events)
        self.assertEqual(1, result["baseline_throughput_txn_s"])
        self.assertEqual(10, result["throughput_recovered_after_kill_s"])
        self.assertTrue(result["first_commit_before_restart"])
        self.assertEqual(5, result["probe_write_after_kill_s"])
        self.assertEqual(10, result["fully_recovered_before_restart_s"])
        self.assertEqual(2, result["fully_recovered_after_restart_s"])
        self.assertTrue(result["correctness_pass"])
        self.assertEqual(6, len(windows))

    def test_rejects_missing_baseline(self):
        events = [
            {"event": "kill_confirmed", "time_ns": 40_000_000_000},
            {"event": "restart", "time_ns": 50_000_000_000},
            {"event": "canary_check", "time_ns": 60_000_000_000, "total": 1, "missing": 0},
        ]
        with self.assertRaisesRegex(ValueError, "baseline"):
            kt2_analyze.analyze([{"outcome": "committed", "end_ns": 45_000_000_000}], events)


if __name__ == "__main__":
    unittest.main()
