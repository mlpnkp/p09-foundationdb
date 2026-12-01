# Результаты контрольной точки 2

Сдаваемый воспроизводимый прогон: `demo-20261130-v2`.

- `demo-20261130-v2/replay.mp4` — короткая запись реального терминального запуска.
- `demo-20261130-v2.typescript` — исходная timestamped terminal recording; воспроизведение:
  `script -p results/checkpoint-2/demo-20261130-v2.typescript`.
- `demo-20261130-v2/journal.jsonl.gz` — полный сжатый журнал.
- `demo-20261130-v2/journal-sample.jsonl` — 100 строк около отказа.
- `demo-20261130-v2/events.jsonl` — события с timestamps.
- `demo-20261130-v2/recovery-windows.csv` и `summary.md` — обработанный результат.
- `demo-20261130-v2/SHA256SUMS` — переносимые SHA-256 исходного и сжатого журналов,
  событий, анализа, записи и replay.

Прогон с marker и финальным состоянием: `demo-20261201-markers-v2` (роль A).

- `demo-20261201-markers-v2.typescript` — запись терминала, `script -p` для воспроизведения.
- `demo-20261201-markers-v2/final.jsonl.gz` — финальное состояние 1000 горячих ключей и markers.
- `demo-20261201-markers-v2/resolution.json`, `resolution.txt` — разрешение `unknown` и
  проверка markers.
- `demo-20261201-markers-v2/unknown-retries.txt` — сверка marker с чтениями повторов.
- `demo-20261201-markers-v2/tamper-check.txt` — отказ `resolve` на копии без одного marker.
- Остальные файлы того же состава, что у `demo-20261130-v2`; `SHA256SUMS` включает новые.

Несжатый `journal.jsonl` намеренно исключён из Git из-за размера около 104 МБ и хранится
локально рядом с остальными файлами. Первый прогон `demo-20261130` тоже сохранён локально
как диагностический, но не сдаётся: в нём не хватило времени для второго полного окна
восстановления throughput.
