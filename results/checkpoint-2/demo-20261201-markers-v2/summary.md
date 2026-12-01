# Checkpoint 2 fault-run result

- Victim: `fdb3` at `10.89.10.13:4500`; roles: `coordinator log resolver storage`.
- Restart: 16.064 s after SIGKILL.
- First committed load transaction observed in the journal: 4095.079 ms after confirmed SIGKILL; before restart: `true`.
- Independent probe write: 7.936 s after confirmed SIGKILL; before restart: `true`.
- `fully_recovered` before restart: not observed; after restart: 7.818 s after restart.
- Baseline median: 1985.6 txn/s; 90% threshold: 1787.0 txn/s.
- Throughput recovery window starts: 30 s after SIGKILL; confirmed after the second full window at 50 s; qualifying windows: 2074.6, 2232.9 txn/s.
- Acknowledged canaries after recovery: 100/100 present; correctness pass: `true`.

| Window | Relative interval, s | Committed | Throughput, txn/s |
|---|---:|---:|---:|
| baseline | -30..-20 | 19568 | 1956.8 |
| baseline | -20..-10 | 19856 | 1985.6 |
| baseline | -10..0 | 22442 | 2244.2 |
| after_kill | 0..10 | 12462 | 1246.2 |
| after_kill | 10..20 | 18260 | 1826.0 |
| after_kill | 20..30 | 15704 | 1570.4 |
| after_kill | 30..40 | 20746 | 2074.6 |
| after_kill | 40..50 | 22329 | 2232.9 |
| after_kill | 50..60 | 22503 | 2250.3 |
