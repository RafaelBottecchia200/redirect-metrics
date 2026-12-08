# k6 redirect benchmark

The three rows are individual runs on December 8, 2026. They measure the HTTP redirect response and skip navigation to the destination.

| Scenario | Requests | Observed req/s | p95 (ms) | p99 (ms) | Failed checks | Dropped iterations | PostgreSQL redirect lookups |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Warm Redis | 6,301 | 450.03 | 1.53 | 5.00 | 0 | 0 | 42 |
| Cache disabled | 6,301 | 449.78 | 1.61 | 6.25 | 0 | 0 | 6,341 |
| Redis interruption | 6,301 | 450.02 | 3.66 | 25.99 | 0 | 0 | 2,630 |

## Environment and workload

- Linux x86-64 workspace, AMD EPYC 9V74, nine logical CPUs visible to the process and about 9.7 GiB of reported memory.
- Go 1.25.5, PostgreSQL 17.12, Redis 8.0.2 and k6 1.5.0. All processes shared the same host and used loopback. These measurements used native processes. The Compose reproduction uses comparable service versions.
- Constant target of 450 requests per second for 14 seconds. Each run seeded 40 links and issued one warm-up request per link. All requests check the HTTP 302 and exact Location value.
- The interruption run suspended Redis approximately four seconds after launching k6 and resumed it five seconds later. The reported percentiles cover the entire interruption run. The cache-disabled process skipped Redis calls for its full run.
- PostgreSQL lookup counts include the 40 warm-up requests. Percentiles and check counts exclude warm-up traffic.

The warm-cache run lowered PostgreSQL lookup volume substantially. Tail latency increased during the interruption, while fallback continued to resolve links. These measurements describe one local run per scenario. Repeated runs and a distributed load generator would be needed to estimate a service-level objective.

## Raw output

| Scenario | k6 summary | Service metrics after the run |
| --- | --- | --- |
| Warm Redis | [warm.json](warm.json) | [warm.prom](warm.prom) |
| Cache disabled | [disabled.json](disabled.json) | [disabled.prom](disabled.prom) |
| Redis interruption | [outage.json](outage.json) | [outage.prom](outage.prom) |
