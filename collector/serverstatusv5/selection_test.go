package serverstatusv5

import (
	"testing"

	"github.com/percona/mongodb_exporter/internal/detailmetrics"
	"github.com/prometheus/client_golang/prometheus"
	"go.mongodb.org/mongo-driver/bson"
)

const (
	selectionCommandsFamily = "mongodb_server_status_commands_total"
	selectionStateFamily    = "mongodb_server_status_repl_primary_only_service_state"
	selectionDecodeFamily   = "mongodb_server_status_decode_errors_total"
	selectionUnknownFamily  = "mongodb_server_status_unknown_keys_total"
)

func selectionRules(t *testing.T, include, exclude []string) detailmetrics.Rules {
	t.Helper()
	rules, err := detailmetrics.Compile(include, exclude)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func selectionRaw(t *testing.T, document bson.M) bson.Raw {
	t.Helper()
	data, err := bson.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return bson.Raw(data)
}

func TestDetailedSelectsFixedLabelsBeforeDecode(t *testing.T) {
	rules := selectionRules(t, []string{
		`mongo_detail_commands_total{command="find"}`,
		`mongo_detail_commands*{command="find",outcome="total"}`,
	}, []string{`mongo_detail_commands_total{command="find",outcome="failed"}`})
	raw := selectionRaw(t, bson.M{"metrics": bson.M{"commands": bson.M{
		"find":       bson.M{"total": 12, "failed": "invalid"},
		"insert":     bson.M{"total": 7, "failed": 2},
		"unreviewed": bson.M{"total": 4},
	}}})

	report := collectScopedReport(NewDetailed(rules), raw)
	if len(report.Errors) != 0 || report.Emitted != 1 {
		t.Fatalf("report=%+v, want one selected sample without decode errors", report)
	}
	families := gatherScopedModule(t, NewDetailed(rules), raw)
	commands := families[selectionCommandsFamily]
	if commands == nil || len(commands.GetMetric()) != 1 {
		t.Fatalf("commands=%v, want one selected sample despite overlapping includes", commands)
	}
	selected := requiredScopedMetric(t, families, selectionCommandsFamily, map[string]string{"command": "find", "outcome": "total"})
	if got := metricValueDTO(selected); got != 12 {
		t.Fatalf("selected find total=%v, want 12", got)
	}
	if _, exists := families[selectionDecodeFamily]; exists {
		t.Fatal("excluded malformed command recorded a decode error")
	}
	unknown := requiredScopedMetric(t, families, selectionUnknownFamily, map[string]string{"family": "commands"})
	if got := metricValueDTO(unknown); got != 1 {
		t.Fatalf("unknown-key diagnostic=%v, want 1", got)
	}
}

func TestDetailedSelectedErrorIsolatesFamily(t *testing.T) {
	rules := selectionRules(t, []string{
		`mongo_detail_commands_total{command="find"}`,
		"mongo_detail_connections_exhaust_hello",
	}, nil)
	raw := selectionRaw(t, bson.M{
		"metrics":     bson.M{"commands": bson.M{"find": bson.M{"total": 12, "failed": "invalid"}}},
		"connections": bson.M{"exhaustHello": 3},
	})

	report := collectScopedReport(NewDetailed(rules), raw)
	if len(report.Errors) != 1 || report.Errors[0].Family != selectionCommandsFamily || report.Errors[0].Path != "metrics.commands.find.failed" {
		t.Fatalf("decode errors=%+v, want the selected malformed find outcome", report.Errors)
	}
	families := gatherScopedModule(t, NewDetailed(rules), raw)
	if _, exists := families[selectionCommandsFamily]; exists {
		t.Fatal("selected malformed outcome did not suppress its family")
	}
	connections := requiredScopedMetric(t, families, "mongodb_server_status_connections_exhaust_hello", nil)
	if got := metricValueDTO(connections); got != 3 {
		t.Fatalf("healthy connections=%v, want 3", got)
	}
	diagnostic := requiredScopedMetric(t, families, selectionDecodeFamily, map[string]string{"family": selectionCommandsFamily})
	if got := metricValueDTO(diagnostic); got != 1 {
		t.Fatalf("decode diagnostic=%v, want 1", got)
	}
}

func TestDetailedSelectsBSONDerivedLabels(t *testing.T) {
	const publicFamily = "mongo_detail_repl_primary_only_service_state"
	raw := selectionRaw(t, bson.M{"repl": bson.M{"primaryOnlyServices": bson.M{
		"RenameCollectionParticipantService": bson.M{"state": "running"},
		"ReshardingDonorService":             bson.M{"state": 42},
		"ReshardingRecipientService":         bson.M{"state": "paused"},
	}}})
	for _, test := range []struct {
		name        string
		include     []string
		exclude     []string
		wantSample  bool
		wantFailure bool
	}{
		{
			name:       "include-derived-label",
			include:    []string{publicFamily + `{state="running"}`},
			exclude:    []string{publicFamily + `{service="resharding_donor_service"}`},
			wantSample: true,
		},
		{
			name:       "exclude-derived-label",
			include:    []string{publicFamily},
			exclude:    []string{publicFamily + `{state="paused"}`, publicFamily + `{service="resharding_donor_service"}`},
			wantSample: true,
		},
		{
			name:        "potentially-selected-malformed-label",
			include:     []string{publicFamily + `{state="running"}`},
			wantFailure: true,
		},
		{
			name:    "identical-derived-include-and-exclude",
			include: []string{publicFamily + `{state="running"}`},
			exclude: []string{publicFamily + `{state="running"}`},
		},
		{
			name:    "definitely-excluded-family",
			include: []string{publicFamily},
			exclude: []string{publicFamily},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			rules := selectionRules(t, test.include, test.exclude)
			report := collectScopedReport(NewDetailed(rules), raw)
			if test.wantFailure {
				if len(report.Errors) != 1 || report.Errors[0].Family != selectionStateFamily || report.Errors[0].Path != "repl.primaryOnlyServices.ReshardingDonorService.state" {
					t.Fatalf("decode errors=%+v, want the potentially selected malformed state", report.Errors)
				}
			} else if len(report.Errors) != 0 {
				t.Fatalf("unexpected decode errors: %+v", report.Errors)
			}
			families := gatherScopedModule(t, NewDetailed(rules), raw)
			states := families[selectionStateFamily]
			if !test.wantSample {
				if states != nil {
					t.Fatalf("unexpected selected states: %v", states)
				}
			} else {
				if states == nil || len(states.GetMetric()) != 1 {
					t.Fatalf("states=%v, want only running rename service", states)
				}
				selected := requiredScopedMetric(t, families, selectionStateFamily, map[string]string{
					"service": "rename_collection_participant_service",
					"state":   "running",
				})
				if got := metricValueDTO(selected); got != 1 {
					t.Fatalf("selected state=%v, want 1", got)
				}
			}
			if test.wantFailure {
				diagnostic := requiredScopedMetric(t, families, selectionDecodeFamily, map[string]string{"family": selectionStateFamily})
				if got := metricValueDTO(diagnostic); got != 1 {
					t.Fatalf("decode diagnostic=%v, want 1", got)
				}
			} else if _, exists := families[selectionDecodeFamily]; exists {
				t.Fatal("excluded state recorded a decode error")
			}
		})
	}
}

func TestDetailedUnknownKeysRemainWhenAllDataExcluded(t *testing.T) {
	rules := selectionRules(t, []string{"*"}, []string{"*"})
	raw := selectionRaw(t, bson.M{"metrics": bson.M{"commands": bson.M{
		"find":       bson.M{"total": "invalid"},
		"unreviewed": bson.M{"total": 2},
	}}})
	report := collectScopedReport(NewDetailed(rules), raw)
	if len(report.Errors) != 0 || report.Emitted != 0 {
		t.Fatalf("report=%+v, want no selected data or decode errors", report)
	}
	families := gatherScopedModule(t, NewDetailed(rules), raw)
	if _, exists := families[selectionCommandsFamily]; exists {
		t.Fatal("excluded command data was emitted")
	}
	if _, exists := families[selectionDecodeFamily]; exists {
		t.Fatal("excluded malformed data recorded a decode error")
	}
	unknown := requiredScopedMetric(t, families, selectionUnknownFamily, map[string]string{"family": "commands"})
	if got := metricValueDTO(unknown); got != 1 {
		t.Fatalf("unknown-key diagnostic=%v, want 1", got)
	}
}

func TestDetailedSelectionFindsNewlyPresentSeriesOnce(t *testing.T) {
	rules := selectionRules(t, []string{
		"mongo_detail_commands_total",
		`mongo_detail_commands_total{outcome="total"}`,
	}, nil)
	collector := &rawModuleCollector{module: NewDetailed(rules), raw: selectionRaw(t, bson.M{
		"metrics": bson.M{"commands": bson.M{"find": bson.M{"total": 5}}},
	})}
	registry := prometheus.NewPedanticRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatal(err)
	}
	first := gatherRegistered(t, registry)
	if commands := first[selectionCommandsFamily]; commands == nil || len(commands.GetMetric()) != 1 {
		t.Fatalf("first commands=%v, want one sample", commands)
	}
	collector.raw = selectionRaw(t, bson.M{"metrics": bson.M{"commands": bson.M{
		"find": bson.M{"total": 6}, "insert": bson.M{"total": 9},
	}}})
	second := gatherRegistered(t, registry)
	if commands := second[selectionCommandsFamily]; commands == nil || len(commands.GetMetric()) != 2 {
		t.Fatalf("second commands=%v, want two samples, once each", commands)
	}
	insert := requiredScopedMetric(t, second, selectionCommandsFamily, map[string]string{"command": "insert", "outcome": "total"})
	if got := metricValueDTO(insert); got != 9 {
		t.Fatalf("new insert sample=%v, want 9", got)
	}
}
