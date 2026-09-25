## Context

See `proposal.md` for motivation and the two capability deltas for observable behavior. This plan applies to the `production-serverstatusv5` ancestry of the deployed `0.11.2-evg1` binary (MongoDB driver v1.8.6), not the saved original development branch. The current `/metrics` handler gathers one `MongodbCollector`; its `Describe` calls `Collect` during registration. Each later scrape obtains `buildInfo` and `isMaster`, then issues a single `serverStatus` command for its node type and any enabled auxiliary collectors. On mongod, `GetServerStatus` decodes legacy fields and retains the same `bson.Raw` for modern emission. There is no ticker or response cache today.

`collector/serverstatusv5/contract.json` disposes all 1,581 leaves in the sanitized 5.0.34 primary/secondary fixture union. Generated definitions contain source-path segments and produce 495 modern WiredTiger samples on either fixture and 852 primary / 785 secondary modern non-WiredTiger samples. The separate read-only live inventories show 323 more numeric command paths on both shard roles: 316 direct `total`/`failed` leaves, six validator leaves, and `<UNKNOWN>`. Their values were not captured. The contract deliberately excludes unknown runtime keys, so extending the finite inventory is an explicit review step, not runtime auto-discovery.

The vendored `exporter_shared.RunServer` creates its own mux with one telemetry path and a landing page, and owns the TLS/basic-auth wrapper. Operations discovers the existing `mongodb` target on port 9216 every 60 seconds in both Prometheus and vmagent. Nothing in this change enrolls a second production target.

## Goals / Non-Goals

**Goals:**
- Put unchanged deployed legacy output plus all reviewed modern WiredTiger samples on the original target; preserve its request-triggered collection and optional-collector behavior.
- Put every other reviewed modern sample, including all 323 newly inventoried command leaves, on an independently fetched, slower-target-eligible detailed route.
- Keep a fixed, auditable vocabulary, valid Prometheus families, independent request errors, and the same web authentication and transport controls on both routes.
- Treat booted MongoDB and Prometheus checks against the checksum-pinned deployed binary as release gates, not as substitutes for unit/contract tests.

**Non-Goals:**
- No cached BSON, TTL, single-flight refresh, background poller, or requirement that two independent HTTP scrapes see equal MongoDB values. Concurrent requests can issue concurrent commands as they do today.
- No automatic production target discovery, remote-write change, alert rewrite, driver upgrade, or general vendored-library update. The vendored HTTP helper change is limited to multi-route support.
- No new runtime-discovered command label values or exposure of reviewed identity/text drops.

## Decisions

### Select modern mappings by source ownership

Generate two immutable sets of modern definitions using their existing `PathSegments`: `wiredTiger` root for fast, all other roots for detailed. Build each module's descriptors from only its selected definitions, then collect only those definitions; don't parse `contract.json` or filter exposition text per scrape. Tests assert that no generated family crosses the two sets, that the sets' union equals every approved modern definition, and that no legacy family is emitted from detailed. Keep the original legacy exporter and its global legacy metric behavior on fast. The 47 legacy-owned WiredTiger leaves remain legacy, rather than receiving duplicate modern series. Assign the command/aggregation/operator unknown-key diagnostic to detailed; scope modern decode diagnostics so neither path exposes the other's source families.

Alternative rejected: family-name regex or post-exposition filtering obscures source ownership and can leak grouped diagnostics. Two full `MongodbCollector` instances would repeat optional and replica-set commands as well as server status.

### Each route collects one current MongoDB response

Fast retains its existing flow: get the shared Mongo client, determine version/node type, fetch one `serverStatus` with `recordStats:0` and `opLatencies.histograms:true`, decode legacy fields, emit legacy metrics, then emit only WiredTiger modern definitions from that same raw document. Its optional/replset commands remain governed by existing flags. The detailed collector reuses the same process-level client getter and the **same command construction** for one raw `serverStatus` call per HTTP request, but neither unmarshals legacy structs nor invokes `buildInfo`, `isMaster`, or any optional legacy collectors. Factor the existing raw-command operation so fast and detailed paths cannot drift in command shape. Detailed `Describe` uses static generated descriptors and performs no MongoDB I/O at registration; fast retains its current registration behavior.

Each detail response is based only on its own raw document. The detail HTTP handler performs the MongoDB fetch before writing response headers, so it can return an unsuccessful scrape on a command failure instead of hiding the error inside `prometheus.Collector.Collect`, which cannot return an error. It passes the successful response to request-local modern exposition; no shared mutable raw value or cache is used. Malformed data in one modern family retains the module's family-isolation and decode-diagnostic behavior. Fast error and self-metric behavior stays compatible with the deployed collector. The unsupported mongos detail path reports unavailable after its own response identifies the node as a router; the mongos fast path is unchanged.
When `--suppress.collectserverstatusv5` is set, keep the existing legacy fast scrape behavior and make the detailed route unavailable before any MongoDB query. Do not expose an empty successful detailed target.

Alternatives rejected: fast-published snapshots make detail dependent on another scraper and need expiry/invalidation semantics; a shared TTL or poller changes fast freshness and introduces background work. A second full collector repeats `buildInfo`, `isMaster`, and all enabled auxiliary commands. One direct detail `serverStatus` per deliberately slower scrape is an acceptable bounded increase; measure server-side/scrape latency before choosing the staging interval.

### Extend the finite command contract without per-command families

Build a sanitized, BSON-typed command inventory from the two read-only 5.0.34 live path inventories; zero or otherwise synthetic values prevent retaining production/test-host counters or credentials. Review the 158 exact new names and all 323 paths, then add their primary/secondary presence to the coverage fixtures and explicit contract. The updated 1,904-leaf union must remain one-to-one with the contract. Approved paths are compiled into generated definitions and finite dynamic-path allowlists; future unknown names remain diagnostic-only.

The 316 direct leaves reuse `mongodb_server_status_commands_total{command,outcome}`. Preserve the existing `command` label (not a new `op_type` alias) and the semantics that `total` includes failures. Map six `create`/`collMod` validator leaves to one separate counter family, `mongodb_server_status_command_validator_total{command,kind}`, whose `kind` values distinguish `total`, `failed`, and `json_schema`. These refer to commands using a validator, not documents rejected by validation. Expose the direct numeric sentinel as `mongodb_server_status_unknown_commands_total` with no invented `outcome` label. Give the existing grouped command and command-feature families one accurate family-level HELP description instead of whichever source path happens to generate first. Preserve old modern label/type/units for previously approved fields except this reviewed HELP correction. Keep zero-valued approved counters present when the corresponding BSON value exists.

At the enlarged union the commands family has at most 218 names x two outcomes = 436 labelsets (previous ceiling 120, overall per-family ceiling 210). Recalculate all per-family and endpoint bounds rather than simply raising every limit. For the enriched fixtures, modern fast has 495 samples on each role and detailed has 1,175 primary / 1,108 secondary before diagnostics; the combined modern output has 1,670 / 1,603. These are fixture-specific ceilings, not claims that every live role has that exact shape. At a hypothetical five-minute detailed scrape, the 323 additions yield 93,024 samples per node per day in each scraping pipeline and still add 323 active series; fleet cost needs measured target counts and staging data.

### Preserve same-port authentication and separate registries

Extend the vendored `exporter_shared` HTTP routing seam to register the original telemetry path and its `/detail` child under one existing HTTP/HTTPS listener and the same authentication wrapper. Retain the original flag, listener, landing-page behavior, TLS baseline, and `/metrics` instrumentation. Validate path collisions and nondefault `--web.telemetry-path` before starting the server. Do not open an unauthenticated listener or duplicate private TLS/auth logic in the exporter.

Keep the original Prometheus registry/gatherer for fast, including Go/process/build-info and legacy exporter self-metrics. A separate detail gatherer/registry owns only the modern descriptors and consumes the handler's request-local raw response; it must not fetch MongoDB a second time or inherit the default gatherer. Concurrent detail requests must not share mutable request data. Route-specific status is signaled by HTTP success/failure and scoped modern diagnostics without reusing a fast legacy metric name.

### Verification uses booted binaries and a real TSDB

Contract tests prove exact fixture/command ownership, label bounds, HELP/TYPE, absence of duplicates, role transitions, and generator freshness. Controlled identical-BSON tests compare deployed-branch legacy output with candidate fast output byte-for-byte after canonicalizing ordering. For a live replacement gate, verify the exact Chef-pinned `0.11.2-evg1` checksum and build the candidate with Go 1.24.2. Boot both binaries against local MongoDB 5 standalone, replica-set primary/secondary, shard/config members, and mongos where applicable; exercise both candidate HTTP paths, optional collector flags, monitoring-user TLS/X.509, and failure paths. Compare live changing counters/gauges by brackets or captured same-input BSON, not by asserting equal values from independent scrapes. Account for process-lifetime legacy histogram labels by comparing fresh baseline and fresh candidate instances.

Start an isolated real Prometheus with the fast path under `job=mongodb` and the detailed path under `job=mongodb-detailed` at intentionally different intervals. Query target health, `scrape_samples_scraped`, per-path active series, family metadata, and actual ingestion of every emitted sample; compare legacy identities to the exact baseline and reject any target-label collision or duplicate data. Keep captures, client certificates, and test binaries outside Git. Local unit tests and synthetic fixtures support these boot-and-ingest checks; they do not replace them.

## Risks / Trade-offs

- [WiredTiger fast cost] All 495 new WT series arrive on every current 60-second target, so this is a sizable relative increase over the roughly 398 observed baseline primary samples. Measure small-cluster scrape and head-series headroom before promotion.
- [MongoDB load] Every detail scrape adds one full `serverStatus` command; two independent fast scrapers already issue separate requests. Bound detail frequency through an explicit opt-in job and check real command/scrape duration under representative load.
- [Incomplete or evolving command vocabulary] New fixtures contain a fixed inventory from two roles, not arbitrary future MongoDB versions. Unknown keys remain bounded diagnostics and require review to promote.
- [HTTP security regression] A change to the vendored routing helper can bypass or alter auth/TLS if done twice. Exercise both paths and the original landing page with and without auth/TLS in integration tests.
- [Independent scrape values] MongoDB changes between fast and detailed requests. Compare identities on live scrapes and values on identical captured input; do not report mismatches solely because their timestamps differ.
- [In-flight OpenSpec dependency] The original coverage capability exists in a completed, unarchived change, while main `openspec/specs/` is empty. Review/archive that change before synchronizing this modified-capability delta; do not silently rewrite its completed historical artifact.

## Migration Plan

1. Develop and verify the two routes locally on the production-rooted branch without touching the Operations target definitions. Preserve the old `/metrics` port/path, release metadata contract, and Go/driver pin. Gate on the exact deployed-binary comparison and booted MongoDB/Prometheus role matrix above.
2. Stage a replacement behind the unchanged fast target and observe baseline identities, 495 WT additions, scrape success, and small-cluster capacity. Roll back the binary if any legacy family/label or alert behavior changes.
3. Only after a separate Operations review, opt selected larger-cluster nodes into the detailed path as `job=mongodb-detailed` at a measured slower interval. Keep `job=mongodb` unchanged. Verify vmagent delivery and backend head/queue/cardinality before expanding discovery; avoid duplicate sample identities.
4. If detailed collection degrades MongoDB or ingestion, remove only the detailed target first; the fast path remains independently usable. Revert the exporter binary to the pinned artifact if its legacy contract fails.
