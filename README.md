# Percona MongoDB Exporter

[![Release](https://img.shields.io/github/release/percona/mongodb_exporter.svg?style=flat)](https://github.com/percona/mongodb_exporter/releases/latest)
[![Build Status](https://travis-ci.com/percona/mongodb_exporter.svg?branch=master)](https://travis-ci.com/percona/mongodb_exporter)
[![codecov.io Code Coverage](https://img.shields.io/codecov/c/github/percona/mongodb_exporter.svg?maxAge=2592000)](https://codecov.io/github/percona/mongodb_exporter?branch=master)
[![Go Report Card](https://goreportcard.com/badge/github.com/percona/mongodb_exporter)](https://goreportcard.com/report/github.com/percona/mongodb_exporter)
[![CLA assistant](https://cla-assistant.percona.com/readme/badge/percona/mongodb_exporter)](https://cla-assistant.percona.com/percona/mongodb_exporter)

Based on [MongoDB exporter](https://github.com/dcu/mongodb_exporter) by David Cuadrado ([@dcu](https://github.com/dcu)), but forked for full sharded support and structure changes.

## Features

- MongoDB Server Status metrics (*cursors, operations, indexes, storage, etc*)
- MongoDB Replica Set metrics (*members, ping, replication lag, etc*)
- MongoDB Replication Oplog metrics (*size, length in time, etc*)
- MongoDB Sharding metrics (*shards, chunks, db/collections, balancer operations*)
- MongoDB RocksDB storage-engine metrics (*levels, compactions, cache usage, i/o rates, etc*)
- MongoDB WiredTiger storage-engine metrics (*cache, blockmanger, tickets, etc*)
- MongoDB Top Metrics per collection (writeLock, readLock, query, etc*)

### Important Note

Metrics `mongodb_mongod_replset_oplog_*` doesn't work in [Master/Slave](https://docs.mongodb.com/v3.4/core/master-slave/) replication mode, because it was *DEPRECATED* in MongoDB `3.2` and removed in `4.0`.

## Building and running

### Prerequisites:

* [Go compiler](https://golang.org/dl/)
* Docker and [Docker Compose](https://docs.docker.com/compose/)

### Building

1. Get the code from the Percona repository:
 
    ```bash
    go get -u github.com/percona/mongodb_exporter
    ```

2. Switch to the buld directory and just run ``make`` to install all needed tools, format code with `go fmt`, build a binary for your OS and run tests.:
 
    ```bash
    cd ${GOPATH-$HOME/go}/src/github.com/percona/mongodb_exporter
    make
    ```

    *Note: Running tests requires ``docker`` (as it uses MongoDB) and ``docker-compose``, and you will also need free ``27017`` port, as ``docker-compose`` maps this port into your host OS while testing.*

    1. If you want just build a binary for your OS without codestyle checks and tests you can run command below:

        ```bash
        make build
        ```

    2. If you don't have or don't want to install the whole GO stuff, use this docker build that creates a container with a freshly built `mongodb_exporter` binary:

        ```bash
        make docker
        ```

### Nix development shell (Apple Silicon)

On `aarch64-darwin`, `nix develop` provides Go, Make, MongoDB 5.0.31 (`mongod`, `mongos`, and `mongo`), Prometheus, and Python. MongoDB 5.0 has no native Apple Silicon macOS binary; its Intel binary requires Rosetta 2. The shell provides executables but does not start servers. Other supported shell systems provide the development tools without MongoDB 5.0.

This branch builds directly on the deployed `0.11.2-evg1` exporter, which already uses MongoDB Go driver v1.8.6; it does not upgrade the driver. It adds modern server-status metrics without changing the existing collector or the production `--suppress.collectshardingstatus` option; `--suppress.collectserverstatusv5` disables the additions for a staged rollout.

Release builds use Go 1.24.2, matching the deployed artifact. Run `GOTOOLCHAIN=go1.24.2 make release-multi-arch` in the release environment; the Makefile rejects other Go versions so `go_info{version="go1.24.2"}` remains the same time series after cutover. A first build may download that Go toolchain.

### Server-status scrape surfaces

The exporter serves two metric surfaces from the same listener. They are complementary, not two names for the same snapshot:

- **`/metrics` (fast path):** retains the legacy MongoDB metrics, including legacy WiredTiger, plus exporter, process, and runtime metrics. It does not publish modern server-status metrics.
- **`/metrics/detail` (detailed path):** publishes selected modern `mongod` metrics under `mongo_detail_`, including `mongo_detail_wired_tiger_*`. It excludes legacy metrics, build-info, Go/process metrics, and fast-path self-metrics. It is unavailable on `mongos`. Only reviewed fields present in the current MongoDB response can produce samples. MongoDB 5.x and 6.x need not return the same fields.

Each successful enabled scrape performs its own current `serverStatus` command. There is no response cache, TTL, or background polling loop, and the two paths never share a response. An enabled detailed request performs one `serverStatus` command and does not run a second full legacy collection, `buildInfo`, `isMaster`, or optional legacy collector. Scraping both paths therefore intentionally adds one independent `serverStatus` request, and their values can reflect different moments. Selecting fewer detail series reduces exposition and ingestion, but does not change the command or make MongoDB return a smaller document.

Command metrics use a fixed label schema shared by MongoDB 5 and 6. The inventory covers 251 command names across both versions. `mongo_detail_commands_total{command,outcome}` distinguishes `total` (including failures) from `failed`. `mongo_detail_command_features_total{command,feature}` counts features such as `clusterUpdate` pipelines and array filters. Validator fields use `mongo_detail_command_validator_total{command,kind}` with `total`, `failed`, or `json_schema`. MongoDB's `<UNKNOWN>` sentinel has a separate unlabeled counter, `mongo_detail_unknown_commands_total`.

`mongo_detail_unknown_keys_total{family}` counts every unrecognized command, aggregation stage, or operator path on each enabled scrape. The exporter logs first-seen paths in batches without values. It retains at most 256 paths per process and writes at most eight batches per scrape, plus one suppression notice per process. The counter continues after logging stops. Restarting the exporter resets this history. Unknown keys never become metric names or labels.

With `--suppress.collectserverstatusv5`, `/metrics` retains its established legacy behavior while the modern module is disabled. `/metrics/detail` returns an unsuccessful disabled response before querying MongoDB; it does not publish an empty or older modern value.

#### Detail time units

Timestamps and current, maximum or most recent durations are `_milliseconds` gauges. Absolute timestamps use the Unix epoch. Cumulative durations are `_milliseconds_total` counters. Histogram samples count operations, and their lower-bound labels state the unit. `/metrics` retains its legacy names and units.

MongoDB logical timestamps have whole-second resolution. The separate `_increment` gauge describes event order within a second, not fractional time. WiredTiger subtracts packed logical timestamps to report pin ranges. The exporter rounds that difference to the nearest whole second before converting it to milliseconds. This is an estimate, not a millisecond-resolution clock.

Use `mongo_detail_wired_tiger_transaction_transaction_range_of_timestamps_currently_pinned_milliseconds` directly in Grafana. A five-minute pin reads `300000`. The checkpoint range is zero when no checkpoint is running. The minimum pinned timestamp and its increment are zero when MongoDB reports its all-ones sentinel.

Update selectors, dashboards and recording rules that reference the old time names. Remove manual scale factors, including division by `4294967296` for pinned ranges.

#### Configuring detail selectors

Detail is opt-in. Without a config file or with an empty `detail.include` list, `/metrics/detail` returns HTTP 503 without querying MongoDB; `/metrics` is unaffected. Pass a YAML file with `--collector.detail-config=detail.yml`. The exporter reads it once at startup and rejects invalid files or selectors before serving.

For example, `detail.yml` can contain:

```yaml
detail:
  include:
    - mongo_detail_connections*
    - 'mongo_detail_commands_total{command="find"}'
  exclude:
    - mongo_detail_connections_exhaust_hello
    - 'mongo_detail_commands_total{command="find",outcome="failed"}'
```

Each selector names an exact exported detail family, a literal name prefix followed by `*`, or `*` for every eligible family. An optional nonempty `{label="value",...}` clause matches exact, case-sensitive label values. Every named label must be present; other labels do not prevent a match. Label values are double-quoted and support `\"`, `\\`, and `\n` escapes. Whitespace around tokens is ignored, and `*` inside a quoted value is literal. Regular expressions, other operators, source paths, and PromQL expressions are not supported.

A series is emitted once if any include matches and no exclude matches. Exclusions take priority regardless of order. The example includes connection families except `mongo_detail_connections_exhaust_hello`, and includes the `find` command's total but not its failed count. Bounded detail diagnostics remain available on enabled scrapes even when data is excluded. Selection applies to each response, but does not discover unreviewed MongoDB keys.

Modern WiredTiger metrics use `/metrics/detail`. For queries written against the earlier test build, replace `mongodb_server_status_wired_tiger_` with `mongo_detail_wired_tiger_`. Use `include: ["*"]` for all reviewed detail metrics or `include: ["mongo_detail_wired_tiger_*"]` for WiredTiger alone. Existing `mongodb_mongod_wiredtiger_` queries need no changes.

#### Operations scrape boundary

The existing `job=mongodb` scrape remains on port `9216` at `/metrics` every `60s`. The optional `job=mongodb-detailed` target uses vmagent to scrape port `9217` at `/metrics/detail` every `120s`. Scrape only the detail path on the second exporter to avoid duplicate legacy collection.

### Running

To define your own MongoDB URL, use environment variable `MONGODB_URI`. If set this variable takes precedence over `--mongodb.uri` flag.

To enable HTTP basic authentication, set environment variable `HTTP_AUTH` to user:password pair. Alternatively, you can
use YAML file with `server_user` and `server_password` fields.

```bash
export MONGODB_URI='mongodb://localhost:27017'
export HTTP_AUTH='user:password'
./bin/mongodb_exporter [<flags>]
```

If you are using hidden nodes, connect to them using the `connect=direct` option. Example:

```bash
./mongodb_exporter --mongodb.uri=admin:admin123456@127.0.0.3:17003/admin/?connect=direct
```

#### Kubernetes

You can use the chart [prometheus-mongodb-exporter](https://github.com/helm/charts/tree/master/stable/prometheus-mongodb-exporter) from helm stable repository.

### Flags

See the help page with `-h`.

If you use [MongoDB Authorization](https://docs.mongodb.org/manual/core/authorization/), you must:

1. Create a user with '*clusterMonitor*' role and '*read*' on the '*local*' database, like the following (*replace username/password!*):

    ```js
    db.getSiblingDB("admin").createUser({
        user: "mongodb_exporter",
        pwd: "s3cr3tpassw0rd",
        roles: [
            { role: "clusterMonitor", db: "admin" },
            { role: "read", db: "local" }
        ]
    })
    ```

2. Set environment variable `MONGODB_URI` before starting the exporter:

    ```bash
    export MONGODB_URI=mongodb://mongodb_exporter:s3cr3tpassw0rd@localhost:27017
    ```

If you use [x.509 Certificates to Authenticate Clients](https://docs.mongodb.com/manual/tutorial/configure-x509-client-authentication/), pass in username and `authMechanism` via [connection options](https://docs.mongodb.com/manual/reference/connection-string/#connections-connection-options) to the MongoDB uri. Eg:

```
mongodb://CN=myName,OU=myOrgUnit,O=myOrg,L=myLocality,ST=myState,C=myCountry@localhost:27017/?authMechanism=MONGODB-X509
```

## Note about how this works

Point the process to any mongo port and it will detect if it is a mongos, replicaset member, or stand alone mongod and return the appropriate metrics for that type of node. This was done to prevent the need to an exporter per type of process.

## Roadmap

- Document more configurations options here
- Stabilize RocksDB and WiredTiger support
- Move MongoDB user/password/authdb to a file (for security)
- Write more go tests


## Submitting Bug Reports

If you find a bug in Percona MongoDB Exporter or one of the related projects, you should submit a report to that project's [JIRA](https://jira.percona.com) issue tracker.

Your first step should be [to search](https://jira.percona.com/issues/?jql=project=PMM%20AND%20component=MongoDB_Exporter) the existing set of open tickets for a similar report. If you find that someone else has already reported your problem, then you can upvote that report to increase its visibility.

If there is no existing report, submit a report following these steps:

1. [Sign in to Percona JIRA.](https://jira.percona.com/login.jsp) You will need to create an account if you do not have one.
2. [Go to the Create Issue screen and select the relevant project.](https://jira.percona.com/secure/CreateIssueDetails!init.jspa?pid=11600&issuetype=1&priority=3&components=11603)
3. Fill in the fields of Summary, Description, Steps To Reproduce, and Affects Version to the best you can. If the bug corresponds to a crash, attach the stack trace from the logs.

An excellent resource is [Elika Etemad's article on filing good bug reports.](http://fantasai.inkedblade.net/style/talks/filing-good-bugs/).

As a general rule of thumb, please try to create bug reports that are:

- *Reproducible.* Include steps to reproduce the problem.
- *Specific.* Include as much detail as possible: which version, what environment, etc.
- *Unique.* Do not duplicate existing tickets.
- *Scoped to a Single Bug.* One bug per report.
