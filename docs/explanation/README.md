# Explanation

The explanation guides cover the design of `galaxio-cli`, its package boundaries with `parsec`, and how it calculates report metrics and percentiles.

## Architecture and ecosystem boundaries

Learn how `galaxio` separates Cobra command wiring from internal packages, uses `parsec` across a license boundary, and builds into a static distroless container.

- [About the architecture](architecture.md)

## Reporting arithmetic and Gatling compatibility

Learn how `galaxio` summarizes logs in one pass using fixed memory, why its percentile estimates match Gatling 3.11 and 3.12 instead of Gatling 3.13+, and what accuracy guarantees apply.

- [About reporting, percentiles, and Gatling compatibility](reporting-and-percentiles.md)
