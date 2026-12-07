# Spec Delta

## ADDED Requirements

### Requirement: Detail metric names occupy a reserved namespace

The detail endpoint SHALL replace the leading `mongodb_server_status_` with `mongo_detail_` on every emitted family, including diagnostics. Stems, HELP, TYPE, label keys and values, metric values, and units SHALL remain unchanged. Every detail sample name SHALL start with `mongo_detail_`. The fast endpoint SHALL NOT expose any name in that namespace. Both endpoints SHALL fail a scrape that violates their namespace contract before writing exposition.

#### Scenario: Rewrite data and diagnostics
- **WHEN** detail exposes selected command counters and a bounded diagnostic
- **THEN** it emits `mongo_detail_commands_total` and the `mongo_detail_` diagnostic name with unchanged metadata, labels, and values

#### Scenario: Reject a namespace violation
- **WHEN** the fast gatherer supplies a family named `mongo_detail_unexpected` or the detail gatherer supplies a family without the required internal prefix
- **THEN** the affected endpoint returns an unsuccessful scrape and emits no metric exposition for that request

#### Scenario: Ordinary fast scrape
- **WHEN** the same MongoDB response is used for fast scrapes with different valid detail configs
- **THEN** neither scrape emits a `mongo_detail_` series, and legacy and modern WiredTiger names, types, metadata, labels, and source-derived values remain unchanged

### Requirement: Detail selector config loads at startup

The exporter SHALL accept a YAML file via `--collector.detail-config`. The optional `detail.include` and `detail.exclude` keys SHALL contain lists of strings and default to empty. The exporter SHALL load the file once before serving. It SHALL reject unreadable files, malformed YAML, unknown or duplicate keys, incorrect types, and malformed selectors with a startup error that identifies the file and, for selector errors, the list and entry.

#### Scenario: No config or includes
- **WHEN** there is no config flag, no include list, or an empty include list
- **THEN** detail is disabled and the fast endpoint retains its existing behavior

#### Scenario: Invalid config
- **WHEN** the specified file does not exist or an entry uses an unsupported operator such as `=~`
- **THEN** the exporter fails startup before serving either endpoint

#### Scenario: Valid config does not match this server
- **WHEN** an otherwise valid selector references a family or label absent on the current server
- **THEN** startup succeeds and the selector matches no such samples; a subsequent response can match without a config reload

### Requirement: Detail selection matches exported series identities

Both lists SHALL use the same syntax: an exact metric name, a name prefix followed by a single `*`, or `*` alone. Each can have an optional `{label="value",...}` clause with one or more exact, case-sensitive label equalities. Every named label SHALL be present and equal. The match uses the final detail family name and exporter-generated labels for the current response.

#### Scenario: Include a family or labeled subset
- **WHEN** the config includes `mongo_detail_commands_total{command="find"}`
- **THEN** both reviewed `find` outcomes are included when present, and sibling commands are not included by that rule

#### Scenario: Apply a prefix with labels
- **WHEN** an include uses `mongo_detail_commands*{outcome="failed"}`
- **THEN** it selects only series with the matching name prefix and the matching exported `outcome` label; extra labels do not prevent a match

#### Scenario: Match exact names and labels
- **WHEN** a selector uses an exact family name or tests a label against an empty string
- **THEN** a longer family name does not match the exact name, and a missing label does not match the empty string

#### Scenario: Reject unsupported selector forms
- **WHEN** a rule contains an internal wildcard, a source path, a duplicate label key, an unquoted value, a non-equality operator, or a PromQL expression
- **THEN** the config is rejected at startup

### Requirement: Detail excludes take priority over includes

The detail endpoint SHALL emit an eligible data series once if it matches at least one include and no excludes. Rule order SHALL NOT affect the result. `"*"` SHALL match all eligible detail data. Bounded detail diagnostics SHALL remain outside the data filter for enabled scrapes.

#### Scenario: Exclude a family and one command outcome
- **WHEN** the config includes `"*"` and excludes `mongo_detail_connections*` and `mongo_detail_commands_total{command="find",outcome="failed"}`
- **THEN** it emits no connection data and no failed `find` series, but still emits `find` totals and other commands' failed series when present

#### Scenario: Overlap and a newly present series
- **WHEN** exact and wildcard include rules overlap and a later response contains an additional reviewed series matching both rules
- **THEN** the new series appears once on that scrape without config changes, unless an exclude matches it

#### Scenario: Excluded malformed sibling
- **WHEN** an excluded command counter is malformed and an included sibling in the grouped commands family is valid
- **THEN** the excluded counter does not suppress the valid selected sample or record a decode error for the exclusion

#### Scenario: Diagnostics remain available
- **WHEN** a configured exclusion removes all data and an unknown dynamic key appears in the raw response
- **THEN** detail emits no data series but still emits the applicable bounded diagnostic under `mongo_detail_`

## MODIFIED Requirements

### Requirement: Detailed scrape exposes only complementary modern metrics

The detailed path (`/metrics/detail` by default) SHALL expose only selected approved modern definitions whose source root is not `wiredTiger`, including the expanded finite command inventory when selected. It SHALL NOT emit legacy, WiredTiger-modern, build-info, Go, process, or fast-path exporter self-metrics. No complete Prometheus sample identity SHALL occur on both paths for the same MongoDB response. Source fields with an approved `drop` disposition SHALL remain absent from both paths.

#### Scenario: Both paths are scraped
- **WHEN** fast and detailed scrapes independently observe a supported mongod and detail has `include: ["*"]` with no excludes
- **THEN** their modern output is disjoint and its union covers every approved modern definition present in their respective responses, without requiring equal sample values between those responses

#### Scenario: Unsupported router detail
- **WHEN** the enabled detailed path is requested against a mongos
- **THEN** the response returns HTTP 501 and emits no mongod modern series

### Requirement: Bounded per-command counters on the detailed path

The detailed path SHALL make all 323 additional numeric command paths observed on both MongoDB 5.0.34 test roles available for selection. The 158 additional command names SHALL reuse `mongo_detail_commands_total{command,outcome="total"|"failed"}` for their 316 direct counters. `total` SHALL mean all executions including failures; `failed` SHALL mean failed executions. The six `create` and `collMod` `validator.{total,failed,jsonSchema}` leaves SHALL use one separately grouped counter family with `command` and validator-kind labels, retaining their command-validator meaning rather than claiming document-write validation failures. The direct numeric `metrics.commands.<UNKNOWN>` sentinel SHALL use one dedicated counter series. Every accepted command and label value SHALL be explicitly reviewed and finite; unreviewed runtime command keys SHALL NOT become metric names or label values. Approved zero counters SHALL remain present when returned by MongoDB and selected.

#### Scenario: New named command is present
- **WHEN** a reviewed new command has numeric `total` and `failed` values in `serverStatus` and the rules select both series
- **THEN** the detail path emits exactly two samples in the grouped command family with that fixed `command` value and their respective outcomes

#### Scenario: Validator and unknown-command counters are present
- **WHEN** the response contains the six approved validator leaves and the direct `<UNKNOWN>` value, and the rules select those series
- **THEN** detail emits six validator-kind samples and one unknown-command sample without adding an outcome for `<UNKNOWN>`

#### Scenario: Unreviewed runtime command key appears
- **WHEN** MongoDB reports a command name outside the reviewed vocabulary, even with `include: ["*"]`
- **THEN** neither endpoint emits that name in a sample or label, and the detailed path records only a bounded family-level unknown-key diagnostic

### Requirement: Independent collection without caching or polling

When modern collection is enabled, each request to the fast path SHALL perform the existing single `serverStatus` command and legacy collection flow. An enabled detailed path SHALL perform one `serverStatus` command of the same shape per request and SHALL NOT invoke a second full legacy collection, `buildInfo`, `isMaster`, or optional database, collection, top, index, connection-pool, or replica-set collectors. The two requests SHALL NOT share a response, cache, TTL, or background polling loop. Registering the detailed collector SHALL NOT query MongoDB. A failed detailed MongoDB command SHALL produce an unsuccessful HTTP scrape without publishing older values; fast failure behavior SHALL remain unchanged. With `--suppress.collectserverstatusv5`, fast SHALL retain legacy collection and detail SHALL be disabled regardless of config. With no include rules, detail SHALL be disabled without changing fast collection. A disabled detail request SHALL return HTTP 503 before MongoDB access.

#### Scenario: Overlapping requests
- **WHEN** both endpoints are requested concurrently with detail enabled
- **THEN** each issues at most its own single `serverStatus` command and the detailed request issues no other MongoDB command

#### Scenario: Detail command fails
- **WHEN** the detailed `serverStatus` request fails
- **THEN** the request returns an unsuccessful HTTP status and does not emit stale MongoDB-derived samples

#### Scenario: Modern module suppressed
- **WHEN** the exporter starts with `--suppress.collectserverstatusv5` and a valid nonempty detail include list
- **THEN** fast continues to export its established legacy metrics and detail returns HTTP 503 without querying MongoDB

#### Scenario: No include rules
- **WHEN** detail is requested without any configured include rules
- **THEN** the request returns HTTP 503 without querying MongoDB, and modern fast collection remains enabled when the suppression flag is off

#### Scenario: Enabled selection matches no data
- **WHEN** detail has an include rule but no data matches after exclusions on a successful mongod response
- **THEN** the scrape succeeds with any applicable diagnostics and no data series
