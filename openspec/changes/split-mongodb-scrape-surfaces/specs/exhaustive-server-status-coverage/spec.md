## MODIFIED Requirements

### Requirement: Complete fixture-union disposition

The coverage contract SHALL contain exactly one explicit disposition for every scalar leaf in the union of the supported primary and secondary fixtures and the reviewed, BSON-typed MongoDB 5.0.34 command inventory. A disposition SHALL be one of: existing legacy metric, modern metric, or reviewed drop with rationale.

No leaf SHALL remain unclassified, implicitly covered by a section prefix, or owned by both legacy and modern collectors. The 323 newly observed numeric command leaves SHALL be explicitly added to the reviewed inventory rather than admitted through runtime-generated names or labels. Existing reviewed drops SHALL remain dropped.

#### Scenario: Coverage audit
- **WHEN** the expanded fixture-union coverage audit runs
- **THEN** it SHALL report 1,904 uniquely disposed scalar leaves, including the 323 added command leaves, with zero unmapped or duplicate leaves

#### Scenario: Fixture shape changes
- **WHEN** a supported fixture or the approved command inventory gains, loses, or renames a scalar leaf
- **THEN** the audit SHALL fail until the contract and reviewed inventory are updated

### Requirement: Bounded dynamic and histogram mappings

Observed command, aggregation-stage, and operator-counter leaves SHALL use grouped metric families with fixture- and inventory-derived finite label vocabularies. The reviewed command vocabulary SHALL contain the previous 60 names and the 158 additional names observed on both MongoDB 5.0.34 test roles. Internal observed names SHALL remain explicit. Each direct command `total` or `failed` leaf SHALL feed the existing grouped command counter, with its original label schema and raw count. The six reviewed `create`/`collMod` validator counters SHALL retain their distinct configuration semantics in one bounded grouped family. The direct `<UNKNOWN>` leaf SHALL emit one fixed counter and SHALL NOT be treated as a named command pair.

Unknown future runtime keys SHALL emit no data series and SHALL increment a bounded diagnostic counter labeled only by dynamic family. Unknown keys SHALL NOT appear in metric names or labels. Observed histogram bucket counts SHALL use grouped counters with one numeric lower-bound label in the source base unit. Boundary source leaves SHALL supply labels for paired count leaves and SHALL remain explicit contract dispositions. The exporter SHALL NOT synthesize histogram sums or cumulative `le` buckets.

Final fast, detailed, combined, primary, secondary, union, and per-family series ceilings SHALL be derived from the approved output and confirmed by a live role canary. The reviewed grouped command family SHALL accommodate 218 names times two outcomes without any arbitrary runtime-label growth.

#### Scenario: Unknown dynamic key
- **WHEN** a detailed scrape includes a dynamic key absent from the reviewed inventory
- **THEN** the exporter SHALL emit no data sample for that key and SHALL increment only the family-level unknown-key diagnostic on the detailed path

#### Scenario: Fixed histogram range
- **WHEN** a reviewed raw bucket count is present
- **THEN** the endpoint assigned that source leaf SHALL emit its unscaled cumulative count with one numeric lower-bound label in the documented source unit

#### Scenario: Reviewed command with zero values
- **WHEN** MongoDB reports an approved command with `total=0` and `failed=0`
- **THEN** the detailed path SHALL retain both zero-valued labeled counters rather than creating a value-dependent sparse series

### Requirement: Deployed exporter compatibility and Prometheus ingestion

The candidate SHALL derive from the upstream source tree used for the `0.11.2-evg1` exporter pinned in Evergage Operations, retaining MongoDB Go driver v1.8.6 and all existing fast collector defaults. For an identical MongoDB response, every legacy MongoDB-derived metric name, HELP, TYPE, label name and value, and sample value on the existing telemetry path SHALL be identical to the deployed exporter. Existing process/runtime metric families and label identities SHALL also be preserved on that path, though their sampled values vary with process state. Only reviewed WiredTiger-rooted modern data families and bounded WiredTiger decode diagnostics MAY be added to the fast mongod output. The complementary reviewed modern mappings and new command counters SHALL be available only on the detailed path; mongos fast output SHALL remain compatible with the existing `--suppress.collectshardingstatus` setting.

The version-bearing `mongodb_exporter_build_info` sample MAY have different release version, branch, revision, and build-user label values. Its family name, HELP, TYPE, label names, numeric value `1`, and Go-version label SHALL be preserved on the fast path. Release builds SHALL use the production Go 1.24.2 toolchain so `go_info{version="go1.24.2"}` retains its exact series identity.

All exposed legacy and modern samples SHALL be valid Prometheus text exposition and SHALL be accepted by a running Prometheus scraper with matching metric identity and type. A binary replacement at the same fast job, target, and port SHALL resume the existing legacy time series with the same target and metric labels while ingesting the added WiredTiger series. The detailed path SHALL be proven separately under an opt-in target. A bounded restart scrape gap is permitted; a changed legacy series identity is not. Independent live exporter scrapes SHALL NOT be treated as identical MongoDB snapshots when comparing changing values.

#### Scenario: Deployed binary comparison
- **WHEN** the exact checksum-pinned `0.11.2-evg1` binary from Evergage Operations and the candidate collect an identical captured MongoDB 5 response with the production collector flags
- **THEN** every original family, HELP, TYPE, label set, and source-derived sample value on the fast path SHALL match and its only candidate additions SHALL be the reviewed WiredTiger modern samples

#### Scenario: Booted local role matrix
- **WHEN** the exact deployed and candidate binaries are started against real local MongoDB 5 standalone, replica-set primary and secondary, and sharded/config/router roles under the applicable monitoring-user access
- **THEN** fast-scrape legacy identity and WiredTiger additions SHALL be verified for each supported role, the detailed endpoint SHALL expose its complementary role-specific series, and server-status command failures SHALL remain visible without publishing cached values

#### Scenario: Live Prometheus ingestion
- **WHEN** a local running Prometheus independently scrapes the booted candidate's fast path as `job=mongodb` and detailed path as `job=mongodb-detailed` at different intervals
- **THEN** every direct exposed series from both paths SHALL be ingested with correct type and target identity, the existing fast-series identities SHALL match the deployed exporter, and no duplicate identity or missing metadata SHALL appear

#### Scenario: Production-shaped target replacement
- **WHEN** Prometheus has scraped the deployed exporter and then the candidate on one unchanged production-shaped fast target
- **THEN** previously present legacy series SHALL resume under their original labels, the new WiredTiger series SHALL be queryable with valid types and finite values, and both exporter and target health SHALL be successful without enrolling the detailed path automatically
