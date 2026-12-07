# Spec Delta

## MODIFIED Requirements

### Requirement: Bounded dynamic and histogram mappings

Observed command, aggregation-stage, and operator-counter leaves SHALL use grouped metric families with fixture- and inventory-derived finite label vocabularies. The reviewed command vocabulary SHALL contain the previous 60 names and the 158 additional names observed on both MongoDB 5.0.34 test roles. Internal observed names SHALL remain explicit. Each direct command `total` or `failed` leaf SHALL feed the existing grouped command counter, with its original label schema and raw count, when selected. The six reviewed `create`/`collMod` validator counters SHALL retain their distinct configuration semantics in one bounded grouped family. The direct `<UNKNOWN>` leaf SHALL emit one fixed counter when selected and SHALL NOT be treated as a named command pair.

Unknown future runtime keys SHALL emit no data series and SHALL increment a bounded diagnostic counter labeled only by dynamic family on an enabled detail scrape. Unknown keys SHALL NOT appear in metric names or labels. Observed histogram bucket counts SHALL use grouped counters with one numeric lower-bound label in the source base unit. Boundary source leaves SHALL supply labels for paired count leaves and SHALL remain explicit contract dispositions. The exporter SHALL NOT synthesize histogram sums or cumulative `le` buckets.

Final fast, detailed, combined, primary, secondary, union, and per-family series ceilings SHALL be derived from the approved output and confirmed by a live role canary. The full detail ceiling SHALL use `include: ["*"]` with no excludes. The reviewed grouped command family SHALL accommodate 218 names times two outcomes without any arbitrary runtime-label growth.

#### Scenario: Unknown dynamic key
- **WHEN** an enabled detailed scrape includes a dynamic key absent from the reviewed inventory
- **THEN** the exporter emits no data sample for that key and increments only the family-level unknown-key diagnostic on the detailed path

#### Scenario: Fixed histogram range
- **WHEN** a reviewed raw bucket count is present and selected on its assigned endpoint
- **THEN** that endpoint emits its unscaled cumulative count with one numeric lower-bound label in the documented source unit

#### Scenario: Reviewed command with zero values
- **WHEN** MongoDB reports an approved command with `total=0` and `failed=0` and the detail rules select both outcomes
- **THEN** the detailed path retains both zero-valued labeled counters rather than creating a value-dependent sparse series
