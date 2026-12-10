# About reporting, percentiles, and Gatling compatibility

`galaxio report` summarizes finished Gatling runs of any size in fixed memory and produces deterministic numbers you can use for CI thresholds.

## Why logs are detected by content, not filename

Gatling uses the same filename (`simulation.log`) for two different formats. Releases through 3.12.0 write tab-separated text, and releases starting in 3.13.0 write a binary stream. Checking filenames or extensions cannot tell the two formats apart, and logs from other Gatling releases can have record layout differences.

`galaxio` inspects the leading bytes of the log through `parsec` and checks the Gatling version against tested logs. Versions in the verified ranges (`3.11.5` to `3.12.0` for text, `3.13.1` to `3.15.1` for binary) are read without warnings. `3.13.0` and versions older than `3.11.5` are refused so `galaxio` does not misparse them. Versions newer than the verified range are read with a warning on `stderr`, even when `--quiet` is set, because an unverified log format may affect the reported numbers.

## Why accumulation runs in one pass using fixed memory

Performance test logs can grow to gigabytes. Keeping every sample duration in memory to sort and calculate exact order statistics would cause memory usage to grow with run length and fail on CI runners with limited RAM.

Instead, `internal/report` reads the `parsec` stream once and discards each record after updating fixed-size accumulators. Counts, minimum, maximum, mean, and population standard deviation stay exact across all timed samples because `galaxio` stores whole-millisecond sums in 128-bit integers and sums of squares in 192-bit integers, performing division and square roots only when formatting the summary.

Successful (`ok`) and failed (`failed`) requests are tracked separately so failures never skew success metrics. Requests without a recorded end time or outcome are counted explicitly instead of being treated as zero. If a log is cut short mid-write, `galaxio` still prints the summary of the records it read before truncation, and it exits `1` so scripts do not mistake a partial run for a complete one.

## Why percentiles use a t-digest and why Gatling 3.13+ differs

Exact percentiles in fixed memory are impossible without bounding the value range, such as with a fixed histogram. `galaxio` uses `github.com/caio/go-tdigest/v5` at compression `100` with a fixed random seed, so reading the same log twice always returns the same percentiles.

`galaxio` matches the percentile behavior of Gatling 3.11.x and 3.12.x, which compute `Math.round(quantile(rank / 100))` over `com.tdunning:t-digest` 3.1 `AVLTreeDigest(100)` fed in log order. Starting in Gatling 3.13.0, Gatling switched to `t-digest` 3.3, whose `AVLTreeDigest` has a bug in how it counts centroids ([tdunning/t-digest#230](https://github.com/tdunning/t-digest/issues/230)) that causes non-deterministic and skewed quantiles. For example, on the committed Gatling 3.13.1 corpus log, Gatling 3.13.1 printed `1072` ms as the 95th percentile of all requests, whereas Gatling 3.11's digest and `galaxio` both compute `1427` ms. Matching Gatling 3.13+ would reproduce the `t-digest` 3.3 bug instead of a stable metric.

### Known estimator limits and edge cases

Even when matching `t-digest` 3.1, the estimator has the following edge cases:

1. Interpolation across gaps: The default `quantile` read interpolates linearly between neighboring centroids. When a run has a wide latency gap, such as the committed 3.13.1 corpus log with 96 requests at `<= 7` ms and 6 requests at `1502` to `1503` ms, `galaxio` prints `1427` ms for p95 even though no request took `1427` ms and the sample at that rank took `1502` ms. An upstream proposal ([caio/go-tdigest#42](https://github.com/caio/go-tdigest/pull/42)) adds discrete rank lookup, which would return `1502` ms and differ from Gatling 3.11.
2. Ordering centroids with equal means: `caio/go-tdigest` keeps a merged centroid in place, whereas Java `t-digest` 3.1 removes and re-inserts it after centroids with the same mean. Across a boundary between runs of equal response times where no sample lies between them, the two can round to adjacent milliseconds. On one live Gatling 3.11.5 run, `galaxio` computed `5` ms for p75 of failed requests where Gatling 3.11 printed `6` ms.
3. Floating-point rounding across CPUs: On `arm64`, fused multiply-add instructions can change the last bit of floating-point arithmetic inside `go-tdigest` compared to `amd64`, shifting borderline half-millisecond percentiles by `1` ms (seen in 2 of 7,500 checks at default ranks). To match Java's `Math.round` across architectures, `galaxio`'s `quantile` code breaks products into separate `float64` steps.

Automated tests enforce accuracy bounds on the percentile estimates. For outcomes with at most `200` requests, no centroids merge and every percentile lies between the two recorded response times around its rank. At any size, a percentile misplaces its rank by at most `4 * q * (1 - q) / 100` of requests plus one (where `q = rank / 100`).

## Why legacy JSON exports omit HTML escaping and require four percentiles

From Gatling 3.13.5 onward, Gatling stopped generating `js/stats.json` and `js/global_stats.json`. CI plugins and dashboards still depend on the files, so `galaxio report gatling -o stats,global_stats` builds them during the tree scan.

Because the legacy schema defines fixed fields `percentiles1` through `percentiles4`, export requires four distinct percentile ranks (`50,75,95,99` by default). Older Gatling serializers HTML-escaped characters such as `"` and `\` into `&quot;` and `&#92;` inside display names, whereas `galaxio` writes standard UTF-8 JSON so decoded request and group names match the log verbatim. `-o yml` remains reserved for future OpenNFR YAML output so scripts cannot depend on an unfinished schema.
