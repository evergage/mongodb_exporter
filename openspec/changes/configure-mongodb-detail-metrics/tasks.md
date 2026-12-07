# Tasks

## 1. Reserve the detail namespace

- [x] 1.1 Add the structured name rewrite at the detail gatherer boundary in `collector/detail.go`. In HTTP tests, compare rewritten data and diagnostic names, unchanged metadata and samples, and rejection of an unexpected internal name.
- [x] 1.2 Guard the fast gatherer in `mongodb_exporter.go`. In an HTTP test, inject a reserved name beside an ordinary metric and require a failed scrape with no metrics. Check normal fast output and partial gather errors against the existing behavior.
- [x] 1.3 Update the README scrape-surface names and migration note. Check that its detail examples use `mongo_detail_` and that its fast examples retain the existing names.

## 2. Load and apply detail selection

- [x] 2.1 Add `--collector.detail-config` and compile both YAML rule lists at server startup. Add tests for name types, label equality and escaping, missing labels, unknown keys, duplicate keys, non-string entries, multi-document YAML, missing files, and malformed selectors. Check that invalid config fails before the listener starts.
- [x] 2.2 Pass the compiled config to `collector/detail.go` and the detail module. Add tests for HTTP 503 before MongoDB access when disabled or suppressed, and for one status command on enabled scrapes that match no data. Keep and run the existing command failure, router, and concurrent request tests.
- [x] 2.3 Apply the selector to detail candidates before family error isolation in `collector/serverstatusv5/module.go`. Add tests for fixed and BSON-derived labels, exclude precedence, duplicate matches, and a malformed excluded sibling. Check that selected decode errors and bounded unknown-key diagnostics still behave as specified.
- [x] 2.4 Compare exact primary and secondary fixture outputs against the existing golden data and an independent reference filter. Cover wildcard, exact names, prefixes, labels, and family and sample exclusions. Check renamed detail output, unchanged fast output, and no duplicate identities or metadata drift. Replay a later response containing a newly present reviewed series and an unreviewed key under the same config.
- [x] 2.5 Add the YAML example and startup flag to the README. Check the example with the config loader. Document the default-disabled route, the selector grammar, and the difference between reducing sample output and reducing MongoDB command work.

## 3. Check the integrated scrape paths

- [x] 3.1 Run `go test ./collector/serverstatusv5/... ./cmd/serverstatus-definitions` and the targeted detail-config, detail-handler, and route-isolation tests in `.` and `./collector`. Check that the existing generated mapping and fixture audits pass without mapping changes.
- [x] 3.2 Run a local exporter against a supported mongod and have a local Prometheus scrape both paths. Check successful ingestion under separate jobs, no `mongo_detail_` series on fast, and the expected retained and excluded series on detail. Use the same-input fixture test for exact value comparisons, not independent live scrapes.

## Workflow follow-up

- Archive or sync the precursor capabilities before this delta: `cover-all-server-status-leaves`, then `split-mongodb-scrape-surfaces`.
- Treat production artifact rollout and Operations scrape enrollment as separate decisions.
