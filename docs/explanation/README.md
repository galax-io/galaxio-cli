# Explanation

These guides step back from individual commands to examine the architectural boundaries, design constraints, and statistical trade-offs behind `galaxio-cli`.

## Architecture and ecosystem boundaries

Understand how `galaxio` separates Cobra command wiring from internal packages, embeds `parsec` across a licence boundary, and compiles into a static distroless container.

- [About the architecture](architecture.md)

## Reporting arithmetic and Gatling compatibility

Understand how single-pass bounded-memory reporting works, why `galaxio` matches Gatling 3.11/3.12 percentile estimates rather than Gatling 3.13+, and what accuracy guarantees and edge cases apply.

- [About reporting, percentiles, and Gatling compatibility](reporting-and-percentiles.md)
