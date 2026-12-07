# Design

## Context

See `proposal.md` for the scope and migration impact. Today `collector/detail.go` fetches one raw `serverStatus` document and exposes it through a fresh Prometheus registry per request. Its reusable `serverstatusv5.Module` has reviewed non-WiredTiger definitions and persistent diagnostic counters. `mongodb_exporter.go` serves `/metrics` through the default gatherer and delegates routing, TLS, and auth to `exporter_shared`.

The generated family names and both module diagnostics already start with `mongodb_server_status_`. The module groups decoded candidates by family and suppresses a family if one of its candidates fails to decode. Command and outcome labels are fixed by the definitions. Other labels, such as `method` and replica-set service `state`, come from the BSON value.

## Goals / Non-Goals

**Goals:**

- Prove the namespace split at the scrape boundary, independently of collector registration and MongoDB input.
- Give operators one selector grammar for whole families and labeled series. Keep internal metric definitions independent of that grammar.
- Preserve family isolation for selected data without letting excluded samples suppress a family's selected siblings.

**Non-Goals:**

- Generic discovery of new BSON fields or labels, source-path selectors, PromQL evaluation, and filtering on sample values or scrape-time labels.
- Config reload, shared status snapshots, changes to MongoDB command options, or Operations target enrollment.

## Decisions

### Rename structured families immediately before detail encoding

Wrap the detail registry's gatherer at the `promhttp.HandlerFor` boundary. Replace the leading `mongodb_server_status_` once and preserve the nonempty stem. Use the same pure name function to compare a candidate with a selector before collection completes. Only the exposition wrapper changes family names. Existing diagnostic label keys and values remain unchanged, including diagnostic labels that carry an internal family identifier. The request-local registry owns the gathered families, so the wrapper need not clone their samples.

Guard the fast gatherer before encoding. If it returns a family with the reserved `mongo_detail_` prefix, return an error with no families. Also reject a histogram or summary named `mongo_detail`: the encoder would add a suffix such as `_count` and produce a reserved sample name. Fast uses `ContinueOnError` and can otherwise serialize partial output. Preserve its existing gather-error behavior for ordinary input. Detail uses `HTTPErrorOnError` and rejects unexpected internal family names before returning any families. Encoder-generated suffixes preserve the required leading prefix on detail samples. Keep both guards outside the routing helper to preserve TLS, auth, and custom paths.

Changing descriptor names in the generator would tie mapping to a route. Renaming text after encoding would require parsing the scrape format and would make name checks format-dependent. The structured boundary avoids both.

### Compile one startup config for the detail route

Add `--collector.detail-config` to the existing Kingpin server startup flow. Load the optional file once before listener startup using the YAML library already used by `exporter_shared` (`gopkg.in/yaml.v2`). Accept one document with `detail.include` and `detail.exclude`. Strictly check keys and string types rather than relying on YAML scalar coercion. Report file errors and the list and entry for invalid selectors. Leave the existing `--test` connection-check flow unchanged.

```yaml
detail:
  include:
    - mongo_detail_connections*
    - 'mongo_detail_commands_total{command="find"}'
  exclude:
    - mongo_detail_connections_exhaust_hello
    - 'mongo_detail_commands_total{command="find",outcome="failed"}'
```

Compile each string into an exact name, a literal prefix, or match-all, followed by an optional nonempty block of label equalities. Use standard Prometheus identifier spelling and quoted label values. Support escaped quote, backslash, and newline in values. Ignore whitespace around tokens. Stars inside quoted label values are literal. A label match needs both presence and equality. No regex, implicit wildcards, or check against the catalog at startup. A catalog check would reject useful config shared across roles, versions, and newly added reviewed mappings.

Pass the immutable rules to the detail handler only. No includes means HTTP 503 before acquiring a client, as does the existing module suppression flag. A configured rule set that happens to match no data is an enabled scrape: one `serverStatus` call and successful exposition of any applicable diagnostics.

### Select candidates before family-wide errors are applied

Keep the reviewed definitions and dynamic key policy. For each detail candidate, use its proposed public family name and fixed labels to decide whether to skip it before decoding. Use the label schema to distinguish an absent label from a label whose value still needs to be decoded. If selection depends on a BSON-derived label, run the existing transform and finish matching against the resulting labels. A candidate conclusively excluded before decode must not cause a family error. If a necessary label cannot be decoded for a potentially selected candidate, keep the current family error policy. Leave fast collection unchanged.

Run bounded unknown-key diagnostics independently on enabled detail scrapes. Emit decode diagnostics for selected or potentially selected data errors. The data rules do not filter diagnostic families. Filtering the gathered families alone would be too late: a malformed excluded command could already have suppressed valid selected commands.

### Compare exact scrape output with an independent baseline

Reuse the primary and secondary BSON fixtures, the existing golden metrics, and the preselection detail scope. Check that wildcard output equals the full reviewed detail data set with only the prefix changed. For exact and labeled cases, use a test-only reference filter over those known data series. Compare names, label sets, HELP, TYPE, and values, and fail on duplicates. Test diagnostics separately with explicit raw inputs so counters are deterministic. Exercise the actual HTTP responses and induce a namespace violation through each gatherer. Use two responses with the same compiled config to show that newly present reviewed series are evaluated at scrape time.

## Risks / Trade-offs

- **Vanishing detail series on cutover.** Supply a nonempty include list before enabling the new binary on a detail target. Update detail dashboards and rules for the new names. Nothing changes for fast consumers.
- **False confidence from `"*"`.** It opts in to all eligible data, including reviewed series added by a future exporter build. It does not lift the existing cardinality bounds or expose unknown runtime BSON keys.
- **MongoDB load remains on enabled scrapes.** A narrow selector reduces exposition and ingestion. It does not make MongoDB return a smaller document.

## Migration Plan

Apply this change on top of the split-endpoint stack. Land the two predecessor specs before syncing or archiving this delta. Stage the config, verify both routes locally, and test a separate local Prometheus target with the chosen subset. Use `include: ["*"]` without exclusions if the target needs the former full detail data set. Update detail metric references before enrolling any Operations target. Disable or remove the detail target to stop that scrape without changing fast collection. A binary rollback to the split candidate restores its old names and unconditional detail output, so remove the new flag before that rollback.
