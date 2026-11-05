## 1. Reviewed Coverage and Cardinality

- [x] 1.1 Reconstruct a sanitized BSON-typed fixture extension for the 323 observed command paths from the two retained values-free live inventories; verify the primary/secondary union has 1,904 distinct scalar leaves and contains no host identity, credential, or captured counter value.
- [x] 1.2 Extend `collector/serverstatusv5/contract.json` with one reviewed disposition per new leaf, the 218-name command vocabulary, grouped validator and unknown-command definitions, and generic command-family HELP; verify the fixture audit reports no missing, duplicate, or stale paths and generated definitions are current.
- [x] 1.3 Recompute explicit family/endpoint/role ceilings (including 436 command outcome labelsets) and update bounded-vocabulary tests; verify unknown commands cannot produce metric names/labels and approved zero counters remain present when returned.

## 2. Disjoint Emission and Per-Request MongoDB Calls

- [x] 2.1 Partition generated modern definitions and scoped diagnostics by source root before descriptor construction and collection; verify the fast/detailed sample identity sets are disjoint, their union equals approved modern output, and no grouped family crosses the partition.
- [x] 2.2 Keep the legacy fast collector and its existing extra collectors intact while emitting only modern WiredTiger definitions from the same fetched raw response; verify same-input legacy families, HELP, TYPE, labels, and values match the exact deployed baseline, and `--suppress.collectserverstatusv5` preserves legacy fast output while disabling detail without a MongoDB request.
- [x] 2.3 Reuse the current `serverStatus` command construction and process-level Mongo client for a lightweight detailed collector that reads only raw BSON; verify one detailed HTTP collection issues exactly one `serverStatus` and no `buildInfo`, `isMaster`, or optional/replset collector commands, including when both endpoints run concurrently.
- [x] 2.4 Make the detailed HTTP request boundary perform the raw fetch before metric gathering, pass a request-local response to static-describing modern exposition, and return a non-success status on command failure; verify registration issues no MongoDB command, concurrent requests never share raw state, failed requests expose no stale samples, and mongos is explicitly non-applicable.

## 3. One Secured Listener, Two Registries

- [x] 3.1 Extend the vendored HTTP server helper narrowly for two paths on one listener and unchanged landing page/TLS/basic-auth handling; verify `/metrics`, `/metrics/detail`, a nondefault telemetry path, rejected colliding paths, and unauthorized or invalid-TLS requests behave correctly.
- [x] 3.2 Register fast in the existing gatherer and detailed in a separate modern-only gatherer, wiring the existing flags without changing the port; verify detailed exposition has no legacy, WiredTiger-modern, build-info, Go/process, or fast self-metric series, while the fast exposition preserves the deployed schema.

## 4. Booted-Binary and Prometheus Acceptance

- [x] 4.1 Check the `0.11.2-evg1` archive checksum against the pin in Evergage Operations and build the candidate with Go 1.24.2 and driver v1.8.6; verify executable version/build-info labels and record artifact hashes without adding binaries or private material to Git.
- [x] 4.2 Boot the exact baseline and candidate against isolated local MongoDB 5 standalone and replica-set primary/secondary roles; scrape actual HTTP endpoints and verify legacy parity by captured identical BSON or correctly bracketed live counters/gauges, plus raw-value checks for every present new WiredTiger and detailed family.
- [x] 4.3 Repeat actual binary scrapes for local sharded data/config members and mongos, with production-shaped collector flags; verify role-appropriate presence/absence, separate detailed endpoint behavior, and no regression in legacy mongos/replica output.
- [x] 4.4 Exercise locally configured monitoring-user X.509/TLS, HTTP authentication, unsupported role, and failed MongoDB collection on both routes; verify fast behavior stays compatible and detailed errors do not publish old data or bypass web security.
- [x] 4.5 Run isolated Prometheus with fast `job=mongodb` and slower detail `job=mongodb-detailed` against the booted candidate, and replace the exact baseline behind an unchanged fast target; verify every directly emitted series is actually ingested with correct metadata, zero duplicate identities, successful target health, expected role/series ceilings, and legacy series continuity.
- [x] 4.6 Measure local `serverStatus` command counts and scrape latency for independently timed fast/detail requests, including concurrency; verify one command per endpoint request, no background polling or extra detailed `buildInfo`/`isMaster`, and record a defensible slow-interval/capacity recommendation for staged use.

## 5. Handoff and Staged-Rollout Boundary

- [x] 5.1 Update README, changelog, and candidate PR explanation for both URLs, exact metric ownership, fixed command label schema, MongoDB load, and separate Operations enrollment; verify docs name unchanged `job=mongodb` and opt-in `job=mongodb-detailed` and do not imply complete coverage of unreviewed future runtime keys.
- [x] 5.2 Run the generated-contract freshness check, relevant Go 1.24.2 tests, strict OpenSpec validation, and the full booted-binary/Prometheus acceptance matrix; verify artifacts and logs document any unavailable role explicitly rather than marking an unexercised check as passed.
- [x] 5.3 Propose (but do not apply in this exporter change) a separate opt-in Operations target using `job=mongodb-detailed` and a measured slower interval, preserving `job=mongodb` on 9216 at 60 seconds; verify its review plan covers small-cluster headroom, vmagent remote-write queue/drops, real alert/dashboard consumers, rollback, and no duplicate series.
