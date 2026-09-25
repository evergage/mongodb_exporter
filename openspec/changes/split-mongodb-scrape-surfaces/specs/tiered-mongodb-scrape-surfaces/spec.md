## Purpose

Provide a compatibility-preserving fast MongoDB exporter scrape and a separately selectable detailed scrape without multiplying collection work within either request or introducing cached MongoDB values.

## ADDED Requirements

### Requirement: Fast scrape preserves deployed metrics and adds WiredTiger detail

The existing telemetry path (`/metrics` by default) SHALL preserve every deployed legacy MongoDB, exporter, process, and runtime metric family and its HELP, TYPE, and label schema. For the same MongoDB response, legacy MongoDB-derived sample identities and values SHALL be unchanged. On mongod and replica-set members, this path SHALL add every reviewed modern definition whose source root is `wiredTiger` and only bounded diagnostics for decoding those WiredTiger definitions; it SHALL NOT emit modern data definitions from other source roots. MongoDB router (`mongos`) behavior SHALL remain legacy-compatible.

#### Scenario: Existing target scrapes a mongod
- **WHEN** the unchanged production-shaped target scrapes the fast path with the default collector flags
- **THEN** it receives its legacy metrics with unchanged identities plus all present approved modern WiredTiger samples, and receives no non-WiredTiger modern samples

#### Scenario: MongoDB router scrape
- **WHEN** the existing fast path scrapes a mongos
- **THEN** it emits the existing mongos-compatible output without mongod-only modern server-status families

### Requirement: Detailed scrape exposes only complementary modern metrics

The detailed path (`/metrics/detail` by default) SHALL emit the approved modern definitions whose source root is not `wiredTiger`, including the expanded finite command inventory. It SHALL NOT emit legacy, WiredTiger-modern, build-info, Go, process, or fast-path exporter self-metrics. No complete Prometheus sample identity SHALL occur on both paths for the same MongoDB response. Source fields with an approved `drop` disposition SHALL remain absent from both paths.

#### Scenario: Both paths are scraped
- **WHEN** fast and detailed scrapes independently observe a supported mongod
- **THEN** their modern output is disjoint and its union covers every approved modern definition present in their respective responses, without requiring equal sample values between those responses

#### Scenario: Unsupported router detail
- **WHEN** the detailed path is requested against a mongos
- **THEN** the response explicitly reports that the detailed mongod collection is unavailable and emits no mongod modern series

### Requirement: Bounded per-command counters on the detailed path

The detailed path SHALL include all 323 additional numeric command paths observed on both MongoDB 5.0.34 test roles. The 158 additional command names SHALL reuse `mongodb_server_status_commands_total{command,outcome="total"|"failed"}` for their 316 direct counters. `total` SHALL mean all executions including failures; `failed` SHALL mean failed executions. The six `create` and `collMod` `validator.{total,failed,jsonSchema}` leaves SHALL use one separately grouped counter family with `command` and validator-kind labels, retaining their command-validator meaning rather than claiming document-write validation failures. The direct numeric `metrics.commands.<UNKNOWN>` sentinel SHALL use one dedicated counter series. Every accepted command and label value SHALL be explicitly reviewed and finite; unreviewed runtime command keys SHALL NOT become metric names or label values. Approved zero counters SHALL remain present when returned by MongoDB.

#### Scenario: New named command is present
- **WHEN** a reviewed new command has numeric `total` and `failed` values in `serverStatus`
- **THEN** the detail path emits exactly two samples in the existing grouped command family with that fixed `command` value and their respective outcomes

#### Scenario: Validator and unknown-command counters are present
- **WHEN** the response contains the six approved validator leaves and the direct `<UNKNOWN>` value
- **THEN** detail emits six validator-kind samples and one unknown-command sample without inventing an outcome for `<UNKNOWN>`

#### Scenario: Unreviewed runtime command key appears
- **WHEN** MongoDB reports a command name outside the reviewed vocabulary
- **THEN** neither endpoint emits that name in a sample or label, and the detailed path records only a bounded family-level unknown-key diagnostic

### Requirement: Independent collection without caching or polling

When modern collection is enabled, each request to the fast path SHALL perform the existing single `serverStatus` command and legacy collection flow. Each request to the detailed path SHALL perform one `serverStatus` command of the same shape and SHALL NOT invoke a second full legacy collection, `buildInfo`, `isMaster`, or optional database, collection, top, index, connection-pool, or replica-set collectors. The two requests SHALL NOT share a response, cache, TTL, or background polling loop. Registering the detailed collector SHALL NOT query MongoDB. A failed detailed MongoDB command SHALL produce an unsuccessful detailed HTTP scrape without publishing an older value as if it were current; the fast path SHALL retain its established failure behavior. When `--suppress.collectserverstatusv5` is set, fast SHALL retain its legacy collection and detail SHALL report disabled without querying MongoDB.

#### Scenario: Overlapping requests
- **WHEN** both endpoints are requested concurrently
- **THEN** each issues at most its own single `serverStatus` command and the detailed request issues no other MongoDB command

#### Scenario: Detail command fails
- **WHEN** the detailed `serverStatus` request fails
- **THEN** that request returns an unsuccessful HTTP status and does not emit stale MongoDB-derived samples

#### Scenario: Modern module suppressed
- **WHEN** the exporter starts with `--suppress.collectserverstatusv5`
- **THEN** fast continues to export its existing legacy metrics and detail reports disabled without querying MongoDB

### Requirement: Both routes retain web security and path configuration

Both metric paths SHALL use the same listener, TLS configuration, and HTTP basic-authentication policy. When the configured `--web.telemetry-path` is not `/metrics`, the detail route SHALL be that configured base path followed by `/detail`; the original path SHALL continue to expose fast metrics. Neither route SHALL silently become accessible without the configured authentication.

#### Scenario: Protected detailed request
- **WHEN** web TLS or basic authentication is configured and a client requests detail
- **THEN** the same TLS and authentication policy that protects the existing telemetry path applies

#### Scenario: Custom telemetry path
- **WHEN** an operator sets a valid nondefault telemetry path
- **THEN** fast metrics remain at that exact path and detail is exposed at its `/detail` child path without changing the listener

### Requirement: Cardinality and rollout remain separately controlled

Tests and staging verification SHALL derive and enforce fast, detailed, and combined series ceilings for both supported roles, including the expanded command family. The existing `job=mongodb` target on port 9216 and its interval SHALL remain unchanged during exporter validation. Enabling the detailed scrape SHALL be an explicit later target-discovery decision using `job=mongodb-detailed` and a slower interval; it SHALL NOT duplicate sample identities or silently enroll small clusters. A running Prometheus SHALL ingest every series emitted by either selected target with valid metadata.

#### Scenario: Fixture cardinality audit
- **WHEN** the updated primary and secondary fixtures are rendered for both paths
- **THEN** each endpoint stays within its approved role and per-family ceilings, and an added unapproved family or label value fails the audit

#### Scenario: Staged detailed discovery
- **WHEN** a separately authorized large-cluster target scrapes detail
- **THEN** the fast target stays `job=mongodb` with the same address, labels, path, and interval, while the opt-in detailed target is `job=mongodb-detailed` with the detail path and a deliberate slower interval
