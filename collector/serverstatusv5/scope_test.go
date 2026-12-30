package serverstatusv5

import (
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/percona/mongodb_exporter/internal/detailmetrics"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.mongodb.org/mongo-driver/bson"
)

func matchAllDetailed(t *testing.T) *Module {
	t.Helper()
	rules, err := detailmetrics.Compile([]string{"*"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return NewDetailed(rules)
}

func gatherScopedModule(t *testing.T, module *Module, raw bson.Raw) map[string]*dto.MetricFamily {
	t.Helper()
	collector := &rawModuleCollector{module: module, raw: raw}
	registry := prometheus.NewPedanticRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}
	return gatherRegistered(t, registry)
}

func gatherScopedFixture(t *testing.T, module *Module, role string) map[string]*dto.MetricFamily {
	t.Helper()
	return gatherScopedModule(t, module, loadFixtureRaw(t, role))
}

func scopedDescriptorFamilies(module *Module) map[string]struct{} {
	families := make(map[string]struct{}, len(module.descriptors))
	for family := range module.descriptors {
		families[family] = struct{}{}
	}
	return families
}

func scopedMetricIdentity(family string, metric *dto.Metric) string {
	labels := make([]string, 0, len(metric.GetLabel()))
	for _, label := range metric.GetLabel() {
		labels = append(labels, strconv.Quote(label.GetName())+"="+strconv.Quote(label.GetValue()))
	}
	sort.Strings(labels)
	return strconv.Quote(family) + "{" + strings.Join(labels, ",") + "}"
}

func scopedMetricIdentities(t *testing.T, families map[string]*dto.MetricFamily) map[string]struct{} {
	t.Helper()
	identities := map[string]struct{}{}
	for family, metrics := range families {
		for _, metric := range metrics.GetMetric() {
			identity := scopedMetricIdentity(family, metric)
			if _, exists := identities[identity]; exists {
				t.Fatalf("duplicate sample identity %s", identity)
			}
			identities[identity] = struct{}{}
		}
	}
	return identities
}

func TestDetailedDescriptorsAndFixtureIdentitiesMatchComplete(t *testing.T) {
	if got, want := scopedDescriptorFamilies(matchAllDetailed(t)), scopedDescriptorFamilies(New()); !reflect.DeepEqual(got, want) {
		t.Fatalf("detail has %d descriptor families, complete module has %d", len(got), len(want))
	}

	for _, role := range []string{"primary", "secondary"} {
		detailed := scopedMetricIdentities(t, gatherScopedFixture(t, matchAllDetailed(t), role))
		complete := scopedMetricIdentities(t, gatherScopedFixture(t, New(), role))
		if !reflect.DeepEqual(detailed, complete) {
			t.Fatalf("%s detail has %d identities, complete module has %d", role, len(detailed), len(complete))
		}
	}
}

func numericDefinitionForRoot(t *testing.T, root string, match bool) metricDefinition {
	t.Helper()
	for _, definition := range metricDefinitions {
		if len(definition.PathSegments) > 0 && (definition.PathSegments[0] == root) == match && definition.Transform == "" && definition.ValueLabel == "" {
			return definition
		}
	}
	t.Fatalf("no numeric definition for root %q, match=%t", root, match)
	return metricDefinition{}
}

func rawWithInvalidDefinitions(t *testing.T, definitions ...metricDefinition) bson.Raw {
	t.Helper()
	document := bson.M{}
	for _, definition := range definitions {
		current := document
		for _, segment := range definition.PathSegments[:len(definition.PathSegments)-1] {
			next, ok := current[segment].(bson.M)
			if !ok {
				next = bson.M{}
				current[segment] = next
			}
			current = next
		}
		current[definition.PathSegments[len(definition.PathSegments)-1]] = "not numeric"
	}
	data, err := bson.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return bson.Raw(data)
}

func collectScopedReport(module *Module, raw bson.Raw) Report {
	metrics := make(chan prometheus.Metric, len(metricDefinitions)+len(generatedDynamicFamilies)+1)
	report := module.Collect(raw, metrics)
	close(metrics)
	return report
}

func reportIncludesFamily(report Report, family string) bool {
	for _, failure := range report.Errors {
		if failure.Family == family {
			return true
		}
	}
	return false
}

func requiredScopedMetric(t *testing.T, families map[string]*dto.MetricFamily, family string, labels map[string]string) *dto.Metric {
	t.Helper()
	metric := metricWithLabels(families[family], labels)
	if metric == nil {
		t.Fatalf("missing metric %s with labels %v", family, labels)
	}
	return metric
}

func TestDetailedDiagnosticsIncludeWiredTiger(t *testing.T) {
	wiredTiger := numericDefinitionForRoot(t, "wiredTiger", true)
	other := numericDefinitionForRoot(t, "wiredTiger", false)
	raw := rawWithInvalidDefinitions(t, wiredTiger, other)

	for name, module := range map[string]*Module{"detail": matchAllDetailed(t), "complete": New()} {
		report := collectScopedReport(module, raw)
		if !reportIncludesFamily(report, wiredTiger.Family) || !reportIncludesFamily(report, other.Family) {
			t.Fatalf("%s module lost decode diagnostics: %+v", name, report.Errors)
		}
	}

	rules := selectionRules(t, []string{"*"}, []string{"mongo_detail_wired_tiger_*"})
	report := collectScopedReport(NewDetailed(rules), raw)
	if reportIncludesFamily(report, wiredTiger.Family) || !reportIncludesFamily(report, other.Family) {
		t.Fatalf("excluded WiredTiger decode errors=%+v", report.Errors)
	}

	data, err := bson.Marshal(bson.M{"metrics": bson.M{"commands": bson.M{"unreviewed": bson.M{"total": 1}}}})
	if err != nil {
		t.Fatal(err)
	}
	for name, module := range map[string]*Module{"detail": matchAllDetailed(t), "complete": New()} {
		families := gatherScopedModule(t, module, bson.Raw(data))
		unknown := requiredScopedMetric(t, families, "mongodb_server_status_unknown_keys_total", map[string]string{"family": "commands"})
		if got := metricValueDTO(unknown); got != 1 {
			t.Fatalf("%s unknown-key diagnostic=%v, want 1", name, got)
		}
	}
}

func TestScopedModulesDoNotLeakRoleTransitions(t *testing.T) {
	const wiredTigerFamily = "mongodb_server_status_wired_tiger_cache_bytes_allocated_for_updates_total"
	const commandsFamily = "mongodb_server_status_commands_total"
	roles := []string{"primary", "secondary"}

	wiredTigerPresence := map[string]bool{"primary": true, "secondary": false}
	rawForRole := func(role string) bson.Raw {
		document := bson.M{}
		if wiredTigerPresence[role] {
			document["wiredTiger"] = bson.M{"cache": bson.M{"bytes allocated for updates": int64(1)}}
		}
		data, err := bson.Marshal(document)
		if err != nil {
			t.Fatal(err)
		}
		return bson.Raw(data)
	}
	for _, sequence := range [][]string{{"primary", "secondary"}, {"secondary", "primary"}} {
		t.Run("wired-tiger-"+sequence[0]+"-to-"+sequence[1], func(t *testing.T) {
			collector := &rawModuleCollector{module: matchAllDetailed(t), raw: rawForRole(sequence[0])}
			registry := prometheus.NewPedanticRegistry()
			if err := registry.Register(collector); err != nil {
				t.Fatal(err)
			}
			first := gatherRegistered(t, registry)
			firstPresent := metricWithLabels(first[wiredTigerFamily], nil) != nil
			if firstPresent != wiredTigerPresence[sequence[0]] {
				t.Fatalf("first WiredTiger presence=%t, want %t", firstPresent, wiredTigerPresence[sequence[0]])
			}
			collector.raw = rawForRole(sequence[1])
			second := gatherRegistered(t, registry)
			secondPresent := metricWithLabels(second[wiredTigerFamily], nil) != nil
			if secondPresent != wiredTigerPresence[sequence[1]] {
				t.Fatalf("transitioned WiredTiger presence=%t, want %t", secondPresent, wiredTigerPresence[sequence[1]])
			}
		})
	}

	detailedPresence := map[string]bool{}
	for _, role := range roles {
		families := gatherScopedFixture(t, matchAllDetailed(t), role)
		detailedPresence[role] = metricWithLabels(families[commandsFamily], map[string]string{"command": "insert", "outcome": "total"}) != nil
	}
	if detailedPresence["primary"] == detailedPresence["secondary"] {
		t.Fatal("detailed transition fixture presence must differ")
	}
	for _, sequence := range [][]string{{"primary", "secondary"}, {"secondary", "primary"}} {
		t.Run("detailed-"+sequence[0]+"-to-"+sequence[1], func(t *testing.T) {
			collector := &rawModuleCollector{module: matchAllDetailed(t), raw: loadFixtureRaw(t, sequence[0])}
			registry := prometheus.NewPedanticRegistry()
			if err := registry.Register(collector); err != nil {
				t.Fatal(err)
			}
			first := gatherRegistered(t, registry)
			firstPresent := metricWithLabels(first[commandsFamily], map[string]string{"command": "insert", "outcome": "total"}) != nil
			if firstPresent != detailedPresence[sequence[0]] {
				t.Fatalf("first detailed insert presence=%t, want %t", firstPresent, detailedPresence[sequence[0]])
			}
			collector.raw = loadFixtureRaw(t, sequence[1])
			second := gatherRegistered(t, registry)
			secondPresent := metricWithLabels(second[commandsFamily], map[string]string{"command": "insert", "outcome": "total"}) != nil
			if secondPresent != detailedPresence[sequence[1]] {
				t.Fatalf("transitioned detailed insert presence=%t, want %t", secondPresent, detailedPresence[sequence[1]])
			}
		})
	}
}
