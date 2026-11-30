# Checkpoint 2 fault-run result

- Victim: `fdb2` at `10.89.10.12:4500`; roles: `coordinator log resolver storage`.
- Restart: 15.603 s after SIGKILL.
- First committed load transaction observed in the journal: 4150.440 ms after confirmed SIGKILL; before restart: `true`.
- Independent probe write: 7.623 s after confirmed SIGKILL; before restart: `true`.
- `fully_recovered` before restart: not observed; after restart: 9.386 s after restart.
- Baseline median: 1943.7 txn/s; 90% threshold: 1749.3 txn/s.
- Throughput recovery window starts: 30 s after SIGKILL; confirmed after the second full window at 50 s; qualifying windows: 2241.5, 2492.3 txn/s.
- Acknowledged canaries after recovery: 100/100 present; correctness pass: `true`.

| Window | Relative interval, s | Committed | Throughput, txn/s |
|---|---:|---:|---:|
| baseline | -30..-20 | 18654 | 1865.4 |
| baseline | -20..-10 | 19437 | 1943.7 |
| baseline | -10..0 | 22393 | 2239.3 |
| after_kill | 0..10 | 12876 | 1287.6 |
| after_kill | 10..20 | 18976 | 1897.6 |
| after_kill | 20..30 | 16347 | 1634.7 |
| after_kill | 30..40 | 22415 | 2241.5 |
| after_kill | 40..50 | 24923 | 2492.3 |
| after_kill | 50..60 | 24176 | 2417.6 |
