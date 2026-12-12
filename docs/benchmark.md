# Synthetic ingestion benchmark

On December 11, 2026, the final DynamoDB Local run processed **240 deliveries in 1.681 seconds**, or **142.81 deliveries per second**. Median latency was **6.408 ms**, p95 was **15.027 ms** and p99 was **20.813 ms**. This was a single sequential worker on a developer laptop.

## Method

The [driver](../backend/cmd/bench/main.go) preloads unique scoped resources into fresh tables. It constructs 20 deterministic groups with 12 deliveries each. A separate index-to-policy label array supplies expected results. The timer starts after seeding. Each sample spans raw input parsing, inspection, policy evaluation, conditional persistence or replay detection, any retry waits and the final queue outcome. Sorted microseconds use nearest-rank percentiles. Throughput divides total deliveries, including failures, by elapsed wall time. Final classification queries and printing happen after timing.

The driver calls the same local delivery routine synchronously. A wrapper injects temporary and permanent inventory errors. Backoff is 2 ms then 4 ms to keep the test small. This differs from the interactive local queue. The timing excludes queue backlog, network ingress, SQS, Lambda cold starts, human review and remediation. No resource was inspected in AWS.

| Class | Count | Final observed outcome |
|---|---:|---|
| Violation, one per policy per group | 120 | 120 findings |
| Healthy bucket and restricted ingress | 40 | 0 findings |
| Replay of the first event | 20 | 20 duplicates, 0 extra findings |
| Malformed JSON | 20 | 20 schema dead letters |
| Two inventory failures then recovery | 20 | 20 findings on third attempts |
| Inventory unavailable throughout | 20 | 20 dependency dead letters |

There were 120 retries and 40 dead letters. Of 180 labeled, unique, inspectable events, the actual policy codes gave 140 true positives, 40 true negatives, no false positives and no false negatives. Precision was 140/140 and recall was 140/140. Malformed, duplicate and permanently unavailable deliveries are excluded from these denominators. This narrow fixture set repeats known patterns and does not predict real-world accuracy.

## Observed runs

| Raw JSONL | Go | Store | Deliveries/s | p50 ms | p95 ms | p99 ms |
|---|---|---|---:|---:|---:|---:|
| [Initial](../evidence/benchmark.jsonl) | 1.27.0 | DynamoDB Local | 164.37 | 5.173 | 13.703 | 16.203 |
| [Patched](../evidence/benchmark-go1.27.5.jsonl) | 1.27.5 | DynamoDB Local | 132.82 | 6.844 | 16.090 | 21.890 |
| [Repeat](../evidence/benchmark-repeat.jsonl) | 1.27.5 | DynamoDB Local | 130.80 | 6.713 | 16.329 | 22.257 |
| [Final](../evidence/benchmark-final.jsonl) | 1.27.5 | DynamoDB Local | 142.81 | 6.408 | 15.027 | 20.813 |
| [Memory reference](../evidence/memory.jsonl) | 1.27.0 | Map and mutex | 544.52 | 0.000 | 7.412 | 7.852 |

A zero sample in the memory run reflects the observed timer resolution. It is not evidence of instantaneous execution. These are separate runs on a shared system, with background load, JVM warmup and different build states. They do not isolate the effect of a toolchain change.

## Reproduction

Windows 11 Home build 26300, Intel Core i7-12700H, 20 logical CPUs, about 15.7 GiB visible memory. DynamoDB Local 3.3.1 ran in memory on port 18743 using Temurin 21.0.13.1+2 with a 320 MiB maximum Java heap. DynamoDB Local ran directly because the desktop Docker engine was offline. The Compose configuration provides a second way to run the same emulator version with different resource limits.

```powershell
# In a dedicated DynamoDB Local 3.3.1 distribution folder with Java 21 on PATH
java -Xmx320m "-Djava.library.path=./DynamoDBLocal_lib" -jar DynamoDBLocal.jar -port 18743 -sharedDb -inMemory -disableTelemetry -cors http://127.0.0.1:8787
# In another PowerShell window at the CloudGuard root
.\scripts\Benchmark.ps1 -Rounds 20
go -C backend run ./cmd/bench -rounds 20 -ddb 0 > work/memory.jsonl
node scripts/check-evidence.cjs work/reproduced.jsonl
```

Follow the [official local emulator instructions](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/DynamoDBLocal.DownloadingAndRunning.html). Keep the standalone test database on an isolated host and stop it after testing. The alternative Docker command is `docker compose -p cloudguard-local up -d dynamodb`. Stop that directly launched database with `docker compose -p cloudguard-local stop dynamodb`. Each run uses fresh table names. Stop the ephemeral emulator to discard the test tables.

Each raw file has 240 delivery rows and a final summary. `node scripts/check-evidence.cjs` recomputes outcome and percentile totals across the saved files. The Go driver compares actual persisted policy codes to fixture labels before returning success.
