# Report output reference

`galaxio report` reads finished load-test logs, prints summaries, and exports legacy JSON files. The sections below specify supported inputs, run discovery rules, summary calculations, terminal formatting, export schemas, and exit codes.

For usage examples, see [How to summarize and export Gatling test results in CI](../how-to/report-gatling-runs.md). For percentile estimator details and Gatling version differences, see [About reporting, percentiles, and Gatling compatibility](../explanation/reporting-and-percentiles.md).

## Supported tools and log formats

| Tool | Format | Supported Gatling versions | Detection |
| --- | --- | --- | --- |
| `gatling` | Text (`simulation.log`, tab-separated) | `3.11.5` through `3.12.0` | Leading bytes of file content (never filename or extension) |
| `gatling` | Binary (`simulation.log`) | `3.13.1` through `3.15.1` | Leading bytes of file content |

- Versions below `3.11.5`, non-release version strings, and `3.13.0` are refused with exit `1` and an error naming the found version and supported range.
- Versions above the verified upper bound are read with a warning on `stderr` (`report: warning: ...`), printed even under `--quiet`.

---

## Run discovery ([PATH])

| `[PATH]` argument | Resolution behavior |
| --- | --- |
| Omitted | Searches `target/gatling` under the current working directory. |
| Run directory | Reads `<dir>/simulation.log`. |
| `simulation.log` file | Reads that file directly; exports write to `<containing-dir>/js/`. |
| Results root directory | Reads the run named in `lastRun.txt` if that run exists; otherwise reads the most recently modified run directory. |
| Explicit `""` or whitespace | Rejected with exit `2`. |

---

## Human output (default, without `-o`)

Without `-o`, `galaxio report gatling` writes no files and prints a run description block and a summary block to `stdout` (suppressed by `--quiet`).

### Example output

```text
run         io.galaxio.parsec.corpus.CorpusSimulation
id          io.galaxio.parsec.corpus.CorpusSimulation
started     2026-09-06T04:47:41.110Z
tool        gatling 3.13.1
log         binary, internal/report/testdata/corpus/gatling/3.13.1/simulation.log
found by    path
span        2026-09-06T04:47:41.603Z .. 2026-09-06T04:47:44.829Z (3.226s)
requests    102 (84 ok, 18 failed)
groups      12 traversals
users       12 events
errors      6
assertions  10 payloads the run declared

102 requests · 25.5 req/s      ✓ 84 ok · 82.35 % · 21/s      ✗ 18 failed · 17.65 % · 4.5/s

response time, ms       min   mean    std    p50    p75    p95    p99    max
all                       0     89    353      1      1   1427   1502   1503
✓ ok                      0    108    387      1      1   1502   1502   1503
✗ failed                  0      1      1      1      2      4      4      4

███████████████░░░░░  76.47 %    78  ok under 800 ms
░░░░░░░░░░░░░░░░░░░░      0 %     0  ok 800 to 1200 ms
█░░░░░░░░░░░░░░░░░░░   5.88 %     6  ok 1200 ms and over
████░░░░░░░░░░░░░░░░  17.65 %    18  failed

times in ms · percentiles are galaxio's t-digest estimates, interpolated
```

### Run description fields

Keys are left-aligned in an 11-character column. Log-supplied text that contains invalid UTF-8 or control characters is quoted with Go `strconv.Quote`.

| Key | Presence condition | Value |
| --- | --- | --- |
| `run` | `Run.Name != ""` | Simulation name recorded in the log. |
| `id` | `Run.ID != ""` | Run identifier recorded in the log. |
| `started` | `!Run.Start.IsZero()` | UTC timestamp formatted as `2006-01-02T15:04:05.000Z07:00`. |
| `tool` | Always | `<tool> <toolVersion>`. |
| `log` | Always | `<format>, <logPath>` (`text` or `binary`). |
| `found by` | Always | Discovery rule (`path`, `lastRun.txt`, etc. from `parsec`). |
| `span` | Start and end bounds both present | `<start> .. <end> (<duration>)`. |
| `requests` | Always | `<total> (<ok> ok, <failed> failed)`. |
| `unknown` | `Tally.Unknown > 0` | `<n> request(s) whose outcome the source lost`. |
| `groups` | Always | `<n> traversal(s)`. |
| `users` | Always | `<n> event(s)` (virtual-user start and end events). |
| `errors` | Always | Count of error records. |
| `assertions` | `declared > 0` | `<n> payload(s) the run declared`. |
| `other` | `Tally.Other > 0` | `<n> record(s) of a kind this release does not know`. |
| `absent` | `--verbose` and absent capabilities exist | Comma-separated capabilities the source cannot record (e.g. response codes). |

### Summary statistics and arithmetic

Successful (`ok`) and failed (`failed`) samples are accumulated separately. Failed samples never contribute to `ok` metrics. Samples without a recorded end duration are counted in request totals and excluded from timing statistics (emitting a `report: warning: ...` line on `stderr`).

| Metric | Definition | Absent value |
| --- | --- | --- |
| `count` | Requests of that outcome. | `0` |
| `share` | `float64(count) / float64(total) * 100`, up to 2 decimals. | `-` when `total == 0` |
| `rate` | `count / ceil_seconds(span)`. | `-` when span is unknown or `<= 0` |
| `min`, `max` | Exact minimum/maximum over timed requests in whole ms. | `-` when no timed request |
| `mean` | Exact arithmetic mean over timed requests, rounded half up to whole ms. | `-` when no timed request |
| `std` | Exact population standard deviation over timed requests, rounded half up to whole ms. | `-` when no timed request |
| `p<rank>` | Deterministic t-digest estimate (`github.com/caio/go-tdigest/v5`, compression `100`), interpolated as `AVLTreeDigest(100)` of t-digest 3.1 and rounded half up (`Math.round`). | `-` when no timed request |
| Response-time bands | Four counts: `ok` with `t < LOW`, `LOW <= t < HIGH`, `t >= HIGH`, and all `failed` requests. Default `LOW=800`, `HIGH=1200`. | Bar length `0` when count is `0` |

Bar fill rule: 20 cells total. Filled cells equal `round_half_up(20 * count / total)`, clamped to `[1, 19]` whenever `0 < count < total`, `0` when `count == 0`, and `20` when `count == total`.

Percentile options (`--percentiles`): Accepts comma-separated floats `> 0` and `<= 100`. Ranks are sorted and deduplicated. Default: `50,75,95,99`.

Band options (`--bounds`): Accepts `LOW,HIGH` where `LOW >= 0` and `HIGH > LOW` in whole milliseconds. Default: `800,1200`.

### Terminal color and progress block

- Color: Enabled on `stdout` when `stdout` is an ANSI-capable terminal and `--no-color` and `NO_COLOR` are unset. On Linux and macOS, `TERM` must be non-empty and not `dumb`. On Windows, console `ENABLE_VIRTUAL_TERMINAL_PROCESSING` (`0x0004`) must be active and `TERM != "dumb"`.
- Progress block: Drawn to `stderr` when `stderr` is an ANSI-capable terminal and `--quiet` is not set. Appears after `500 ms` of reading, redraws at most every `200 ms`, displays 6 lines (capped at `79` columns) including `min`, `mean`, `p50`, `p95`, `p99`, `max`, and erases itself before output or errors are written.

---

## Legacy JSON export (`-o stats,global_stats`)

When `-o` is specified, no human description or explanatory text is printed to `stdout`, and no progress block is drawn to `stderr`. Selected files are written under `<selected-run-dir>/js/` as UTF-8 JSON with 4-space indentation and a trailing newline.

### Flag contract

| Parameter | Values | Validation |
| --- | --- | --- |
| `-o`, `--output` | `stats`, `global_stats`, or `stats,global_stats` | Duplicate valid names are deduplicated. Empty entries, unknown names, and `yml` exit `2` during flag parsing. (`yml` is reserved for future OpenNFR output.) |
| `--overwrite` | `bool` | Requires `-o`. Replaces existing regular files atomically via temp file + rename. Refuses symlinks and directories with exit `1`. |
| `--percentiles` | 4 distinct ranks | Export requires exactly 4 distinct percentile ranks after sorting/deduplication; otherwise exits `2`. |

### `global_stats.json` structure

Top-level JSON object (`statistics`):

| Field | Type | Description |
| --- | --- | --- |
| `name` | `string` | `"All Requests"` for global root; node display name inside `stats.json`. |
| `numberOfRequests` | `{total, ok, ko}` (`int64`) | Request counts. |
| `minResponseTime` | `{total, ok, ko}` (`int64`) | Minimum response time in ms (`0` when `Count == 0`). |
| `maxResponseTime` | `{total, ok, ko}` (`int64`) | Maximum response time in ms (`0` when `Count == 0`). |
| `meanResponseTime` | `{total, ok, ko}` (`int64`) | Mean response time in ms (`0` when `Count == 0`). |
| `standardDeviation` | `{total, ok, ko}` (`int64`) | Population standard deviation in ms (`0` when `Count == 0`). |
| `percentiles1`..`percentiles4` | `{total, ok, ko}` (`int64`) | 1st to 4th sorted percentile estimates in ms. |
| `group1`..`group4` | `{name, htmlName, count, percentage}` | Response-time bands (`t < LOW ms`, `LOW ms <= t < HIGH ms`, `t >= HIGH ms`, `failed`). |
| `meanNumberOfRequestsPerSecond` | `{total, ok, ko}` (`float64`) | Request rates over whole-run span in rounded-up seconds. |

### `stats.json` structure

Top-level JSON object (`treeNode`):

| Field | Type | Description |
| --- | --- | --- |
| `type` | `string` | `"GROUP"` or `"REQUEST"`. |
| `name` | `string` | Display name (`"All Requests"` at root; original log name preserved with standard JSON escaping). |
| `path` | `string` | `" / "`-joined path from root (`""` at root). |
| `pathFormatted` | `string` | Deterministic identifier (`group_<slug>-<hash>` or `req_<slug>-<hash>`). |
| `stats` | `statistics` | Statistics object (same schema as `global_stats.json`). |
| `contents` | `map<string, treeNode>` | Child nodes keyed by unique identifier (`omitempty`; omitted on `REQUEST` nodes). |

Export preconditions: Fails with exit `1` if `Tally.Unknown > 0`, if any populated column has requests lacking recorded end times, or if a populated column lacks a usable positive whole-run span for rate calculation.

---

## Exit codes (`galaxio report`)

| Code | Conditions |
| --- | --- |
| `0` | Help requested without export flags, or run read and summarized/exported completely without fatal conditions. (A run with `0` requests exits `0`.) |
| `1` | Run not found, unreadable path, invalid/unsupported Gatling version (`< 3.11.5`, `3.13.0`, non-release), truncated log (partial report is still printed to `stdout`), damaged log (nothing printed), cancelled context, run with requests and `span == 0` (summary printed with `-` rates), lost sample outcomes (`Unknown > 0`, summary printed), export collision without `--overwrite`, non-regular export target, or missing export measurements. |
| `2` | Invalid `-o` format (including `yml` or empty element), invalid `--percentiles` or `--bounds`, `--overwrite` without `-o`, `-o`/`--overwrite` without `<tool>`, unsupported `<tool>`, empty `[PATH]` `""`, or `> 2` positional arguments. |
