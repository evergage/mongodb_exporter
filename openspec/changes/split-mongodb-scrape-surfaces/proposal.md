## Why

The completed MongoDB 5 `serverStatus` mapping puts more than a thousand new series on the existing 60-second target. Keep the deployed exporter's legacy identity while giving smaller Prometheus and vmagent installations only the additional WiredTiger metrics they need; put the remaining detail behind a separately selectable, slower scrape path.

## What Changes

- Preserve the existing listener, `/metrics` path, legacy metrics, collector defaults, and fast-scrape behavior. Add all reviewed modern `wiredTiger` mappings to that path.
- Add a disjoint `/metrics/detail` path containing the other reviewed modern `serverStatus` mappings. Extend its bounded command vocabulary with all 323 additional numeric command leaves observed on both MongoDB 5.0.34 test roles: 158 `total`/`failed` pairs, six `create`/`collMod` validator leaves, and the direct `<UNKNOWN>` counter. Reuse grouped command labels instead of a metric name per command; keep unknown future keys bounded and unexported.
- Each HTTP scrape performs its own current-shape `serverStatus` command; the detailed path does not run a second full legacy collection or start a poller/cache. A scrape of each path means two independent MongoDB responses, not one response shared across paths.
- Route both paths through the existing listener's TLS and authentication controls. Add per-path series and health verification. Preserve the existing fast target as `job=mongodb`; a separate opt-in rollout may add the detailed path as `job=mongodb-detailed` at a slower interval. Do not enroll the new path in production Prometheus or vmagent discovery as part of the exporter change.
- **BREAKING for the unshipped candidate only:** non-WiredTiger modern metrics move off `/metrics`. Deployed `0.11.2-evg1` legacy families and target identity remain unchanged.

## Capabilities

### New Capabilities

- `tiered-mongodb-scrape-surfaces`: Defines disjoint fast and detailed HTTP metric surfaces, independent per-request MongoDB collection, route security, and rollout boundaries.

### Modified Capabilities

- `exhaustive-server-status-coverage`: Extends the reviewed finite command inventory and changes the complete modern coverage assertion from one exposition to the union of two paths. This capability currently lives in the completed, unarchived `cover-all-server-status-leaves` change; retain that path when synchronizing changes.

## Impact

- Runtime: `mongodb_exporter.go`, `collector/mongodb_collector.go`, `collector/mongod/server_status.go`, and `collector/serverstatusv5`; a narrow extension of the vendored `exporter_shared` HTTP router is required to serve two same-port paths with identical TLS/authentication.
- Contract and tests: sanitized MongoDB 5.0.34 command inventory, `collector/serverstatusv5/contract.json`, generated definitions, HELP text, finite labels, fixture/legacy parity, per-endpoint cardinality, ingestion, and concurrent-request checks.
- Keep MongoDB driver v1.8.6 and Go 1.24.2 release builds. Do not change the current Operations recipe, 9216 target, alerts, scrape interval, or remote-write routing until a separately approved staged rollout.
