# Redirect Metrics

![Go](https://img.shields.io/badge/Go-1.25-167b91) ![Prometheus](https://img.shields.io/badge/metrics-Prometheus-ac4b36) ![Verify](https://github.com/RafaelBottecchia200/redirect-metrics/actions/workflows/ci.yml/badge.svg) ![License](https://img.shields.io/badge/license-MIT-4c6875)

A URL shortener with Redis-backed reads, PostgreSQL fallback and asynchronous click aggregation. The operations console includes measurements from real k6 runs.

![Redirect console with a shortened link, recorded clicks and comparative k6 latency](docs/redirect-console.png)

## Why I built this

A short URL needs to keep resolving when its cache slows down. I built a small service where the read path, cache fallback and cost of recording clicks can be examined separately and measured under the same workload.

## Run the demo

Install Docker with the Compose plugin. From the repository root:

```sh
docker compose up --build
```

Open <http://localhost:8080>. Create a short link and open it. A click appears in the table after the analytics worker flushes. Open <http://localhost:9090> for Prometheus. To observe fallback, run `docker compose pause redis`, open the short link, then run `docker compose unpause redis`. The demo publishes the console and Prometheus on loopback.

## Architecture

```mermaid
flowchart LR
    Client["HTTP client"] --> API["Go redirect service"]
    API --> Redis["Redis"]
    API -->|"Miss or cache error"| DB[("PostgreSQL")]
    API -->|"Click signal"| Queue["Bounded memory queue"]
    Queue --> Worker["Batch aggregator"]
    Worker -->|"Atomic counter update"| DB
```

| Decision | Guarantee or trade-off |
| --- | --- |
| Short codes | The generator encodes seven random bytes. A PostgreSQL primary key enforces uniqueness. Collisions trigger bounded retries and preserve existing targets. |
| Read path | Redis caches immutable targets for two minutes. Cache errors fall through to PostgreSQL with a short per-operation deadline. Redirect responses use HTTP 302 and disable browser caching. |
| Analytics | The bounded queue decouples redirects from persistence. The worker batches increments and flushes on a timer or batch size. Queue saturation is counted. An unconfirmed database update is counted separately and receives no automatic retry because retrying an ambiguous commit could inflate totals. An abrupt process exit can lose buffered events. |
| Availability | The cache can fail while redirects continue through PostgreSQL. This Compose deployment has a single database and a single application instance. The benchmark measures the stated local load under these conditions. |
| Destination handling | The service accepts absolute HTTP and HTTPS URLs and returns them in a Location header. It does not fetch destinations. |

## API and telemetry

- `POST /api/links` accepts `{"target":"https://example.org/menu"}` and returns the new code.
- `GET /r/{code}` issues a redirect and enqueues a click. HEAD resolves the link without enqueuing a click.
- `GET /api/links` returns the latest 20 links and recorded counters.
- `GET /health` probes PostgreSQL. `GET /metrics` exposes Prometheus metrics.
- Inspect `redirect_duration_seconds`, `redirect_lookups_total` and `redirect_click_events_total`. JSON logs record link creation and unconfirmed analytics batches.

## Reproduce the benchmark

Install k6, curl and Python 3. The script seeds 40 links per scenario, requests the redirect response without following it, and records checks, drops, throughput and latency percentiles.

```sh
bash bench/run-compose.sh
```

Results are written to `bench-results/`. The script recreates the app between scenarios and temporarily pauses Redis during the interruption run. It leaves the Compose services running.

See [benchmark results](bench/RESULTS.md) for measured latencies, raw k6 summaries, Prometheus counters and environment details.

## Verification

Use Go 1.25 and Docker for the container-backed test. The integration suite forces a code collision through the storage layer, checks that the original destination survives, warms the cache, closes the cache client and confirms both PostgreSQL fallback and background click persistence.

```sh
go vet ./...
go test -race ./...
go test -race -tags integration ./...
```

GitHub Actions checks formatting, runs static analysis and both suites, validates Compose and builds the Docker image.

## Screenshots and recordings

Update the console screenshot at `docs/redirect-console.png`. To add a recording, capture a cache interruption and recovery, save it as `docs/cache-fallback.gif` and embed it here with Markdown image syntax.

## License

[MIT](LICENSE)
