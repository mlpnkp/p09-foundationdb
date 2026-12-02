# Checkpoint 2 fault-run result

- Victim: `fdb3` at `10.89.10.13:4500`; roles: `commit_proxy coordinator log storage`.
- Restart: 14.679 s after SIGKILL.
- First committed load transaction observed in the journal: 4159.098 ms after confirmed SIGKILL; before restart: `true`.
- Independent probe write: not observed after confirmed SIGKILL; before restart: `false`.
- `fully_recovered` before restart: not observed; after restart: 8.445 s after restart.
- Baseline median: 2042.1 txn/s; 90% threshold: 1837.9 txn/s.
- Throughput recovery window starts: 10 s after SIGKILL; confirmed after the second full window at 30 s; qualifying windows: 1849.5, 1908.0 txn/s.
- Acknowledged canaries after recovery: 100/100 present; correctness pass: `true`.

| Window | Relative interval, s | Committed | Throughput, txn/s |
|---|---:|---:|---:|
| baseline | -30..-20 | 19005 | 1900.5 |
| baseline | -20..-10 | 20421 | 2042.1 |
| baseline | -10..0 | 24547 | 2454.7 |
| after_kill | 0..10 | 11613 | 1161.3 |
| after_kill | 10..20 | 18495 | 1849.5 |
| after_kill | 20..30 | 19080 | 1908.0 |
| after_kill | 30..40 | 21794 | 2179.4 |
| after_kill | 40..50 | 22359 | 2235.9 |
| after_kill | 50..60 | 20126 | 2012.6 |
