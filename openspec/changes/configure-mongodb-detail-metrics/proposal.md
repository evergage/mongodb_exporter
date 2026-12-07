# Proposal

## Why

The detail endpoint uses the same long metric prefix as the fast endpoint's modern families and emits every approved detail series. Operators need names that identify the scrape surface and a way to collect only the series they use.

## What Changes

- **BREAKING (detail only):** Replace `mongodb_server_status_` with the reserved `mongo_detail_` prefix at detail exposition. Keep metric stems, types, values, and label schemas. Reserve `mongo_detail_` against use on `/metrics`.
- **BREAKING (detail only):** Require an explicit include rule for detail data. Load a YAML file at startup with `detail.include` and `detail.exclude` lists. Both lists accept exact metric names, trailing `*` prefixes, and optional exact label matches. Exclusions win. `include: ["*"]` restores the full approved data set under the new names.
- Apply the rules to candidates from each current `serverStatus` response. Match the exported family name and labels without exposing BSON paths in config. Keep bounded detail diagnostics outside the data filter.
- Preserve `/metrics`, the reviewed mapping and dynamic label limits, and the separate Operations decision to enroll detail targets. This change does not discover new BSON-to-metric mappings.

## Capabilities

### New Capabilities

### Modified Capabilities

- `tiered-mongodb-scrape-surfaces`: Reserve the detail namespace and replace unconditional detail data with config-based selection. Keep the fast endpoint and its existing response contract.
- `exhaustive-server-status-coverage`: Preserve the reviewed mappings and vocabulary. Make the detail fixture and zero-counter scenarios explicit about selection.

## Impact

- Builds on the completed, unarchived `cover-all-server-status-leaves` and `split-mongodb-scrape-surfaces` changes. Their specs must reach the main spec tree in that order before this delta is synced or archived.
- Affects exporter startup, the detail collector and exposition, and the fast exposition namespace check. No new listener, MongoDB command, driver upgrade, production artifact, or Operations scrape target.
- Consumers of the split candidate's detail output must supply a config and update metric references. Fast scrape consumers need no changes.
