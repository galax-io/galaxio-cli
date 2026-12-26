# About reporting, percentiles, and Gatling compatibility

`galaxio report` is designed to summarize finished Gatling runs of arbitrary size in fixed memory while giving teams numbers they can safely write CI thresholds against. Several deliberate trade-offs shape how logs are detected, read, summarized, and exported.

## Why logs are detected by content, not filename

Gatling uses the same filename (`simulation.log`) for two completely different wire formats: tab-separated text through Gatling 3.12.0, and a compact binary stream starting in Gatling 3.13.0. Relying on file names or extensions cannot distinguish them, and a log from an earlier or newer Gatling release may carry subtle record differences.

`galaxio` therefore inspects the leading bytes of the opened log via `parsec` and applies a verified version gate. Versions inside the verified ranges (`3.11.5`–`3.12.0` text and `3.13.1`–`3.15.1` binary) are accepted cleanly; versions below `3.11.5`, `3.13.0`, and non-release version strings are refused rather than misparsed; and releases newer than the verified ceiling are read with a warning on `stderr`—even under `--quiet`—because an unverified format qualifies every figure beneath it.

## Why accumulation runs in one bounded-memory pass

Performance test logs can grow to gigabytes. Retaining every sample duration in memory to sort and compute exact order statistics would make memory usage scale linearly with run length and fail on constrained CI runners.

Instead, `galaxio` walks the `parsec` stream once and discards each item immediately after folding it into fixed-size accumulators. Counts, minimum, maximum, mean, and population standard deviation remain exact over all timed samples by storing whole-millisecond sums in 128-bit integers and sums of squares in 192-bit integers, performing division and square roots only when formatting the summary.

Successful (`ok`) and failed (`failed`) requests are accumulated separately so slow or fast failures never skew success metrics, and requests with no recorded end time (or lost outcomes) are counted explicitly rather than coerced to zero. A run cut short mid-write still prints the summary of what was recorded before truncation, while exiting `1` so scripts cannot mistake a partial run for a complete one.

## Why percentiles use a t-digest—and why Gatling 3.13+ differs

Exact percentiles in fixed memory are impossible without bounding the value range (for example with a fixed histogram). `galaxio` uses `github.com/caio/go-tdigest/v5` at compression `100` with a fixed-seed generator, so reading the same log twice always produces identical percentiles.

Crucially, `galaxio` targets the percentile behavior of **Gatling 3.11.x and 3.12.x**, which compute `Math.round(quantile(rank / 100))` over `com.tdunning:t-digest` 3.1 `AVLTreeDigest(100)` fed in log order. Beginning with Gatling 3.13.0, Gatling switched to `t-digest` 3.3, whose `AVLTreeDigest` contains a centroid-counting defect ([tdunning/t-digest#230](https://github.com/tdunning/t-digest/issues/230)) that causes non-deterministic and skewed quantiles. On a recorded Gatling 3.13.1 run, for example, Gatling 3.13.1 printed `1072` ms as the 95th percentile of all requests, whereas Gatling 3.11's digest and `galaxio` both compute `1427` ms. Matching Gatling 3.13+ would mean reproducing a bug rather than a stable metric.

### Known estimator subtleties and bounds

Even when matching `t-digest` 3.1, three subtle properties of the estimator matter in practice:

1. **Interpolation across gaps**: The default `quantile` read interpolates linearly between neighbouring centroids. When a run has a wide latency gap—such as a recorded Gatling 3.13.1 run, which has 96 requests at `<= 7` ms and 6 requests at `1502`–`1503` ms—`galaxio` prints `1427` ms for p95 even though no request actually took `1427` ms and the sample at that rank took `1502` ms. An upstream proposal ([caio/go-tdigest#42](https://github.com/caio/go-tdigest/pull/42)) adds discrete rank lookup, which would return `1502` ms and diverge from Gatling 3.11.
2. **Equal-mean centroid ordering**: `caio/go-tdigest` keeps a merged centroid in place, whereas Java `t-digest` 3.1 removes and re-inserts it after centroids of equal mean. Across a boundary between runs of identical response times where no sample lies between them, the two can round to adjacent milliseconds—on one live Gatling 3.11.5 run, `galaxio` computed `5` ms for p75 of failed requests where Gatling 3.11 printed `6` ms.
3. **CPU architecture floating-point rounding**: On `arm64`, fused multiply-add instructions can change the last bit of floating-point arithmetic inside `go-tdigest` compared to `amd64`, shifting rare borderline half-millisecond percentiles by `1` ms (observed on 2 out of 7,500 checks at default ranks). To match Java's `Math.round` consistently across architectures, `galaxio`'s quantile calculation explicitly breaks floating-point products into separate steps.

To keep these estimates trustworthy for thresholds, automated tests enforce two invariants: for outcomes with at most `200` requests, no centroids merge and every percentile lies between the two recorded response times bracketing its position; at any size, a percentile misplaces its rank by at most `4 * q * (1 - q) / 100` of requests plus one (where `q = rank / 100`).

## Why legacy JSON exports drop HTML escaping and keep four slots

From Gatling 3.13.5 onward, Gatling stopped generating `js/stats.json` and `js/global_stats.json`. Existing CI plugins and dashboards still depend on those files, so `galaxio report gatling -o stats,global_stats` reconstructs them directly from the single-pass tree scan.

Because the legacy schema defines fixed fields `percentiles1` through `percentiles4`, export requires exactly four distinct percentile ranks (`50,75,95,99` by default). Unlike older Gatling serializers that HTML-escaped characters like `"` and `\` into `&quot;` and `&#92;` inside display names, `galaxio` writes standard UTF-8 JSON so decoded request and group names match the original simulation log verbatim. Meanwhile, `-o yml` remains explicitly reserved for future OpenNFR YAML reporting so existing scripts cannot silently rely on an unfinalized schema.
