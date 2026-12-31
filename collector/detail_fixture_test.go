package collector

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/percona/mongodb_exporter/collector/mongod"
	"github.com/percona/mongodb_exporter/collector/serverstatusv5/fixturetool"
	"github.com/percona/mongodb_exporter/internal/detailmetrics"
)

type detailFixtureSample struct {
	name   string
	labels map[string]string
	help   string
	kind   dto.MetricType
	value  float64
}

type detailFixtureSet map[string]detailFixtureSample

func detailFixtureIdentity(sample detailFixtureSample) string {
	labels := make([]string, 0, len(sample.labels))
	for name, value := range sample.labels {
		labels = append(labels, strconv.Quote(name)+"="+strconv.Quote(value))
	}
	sort.Strings(labels)
	return sample.name + "{" + strings.Join(labels, ",") + "}"
}

func addDetailFixtureSample(t *testing.T, samples detailFixtureSet, sample detailFixtureSample) {
	t.Helper()
	identity := detailFixtureIdentity(sample)
	if _, exists := samples[identity]; exists {
		t.Fatalf("duplicate metric sample %s", identity)
	}
	samples[identity] = sample
}

func parseDetailFixtureSamples(t *testing.T, text string) detailFixtureSet {
	t.Helper()
	var parser expfmt.TextParser
	families, err := parser.TextToMetricFamilies(strings.NewReader(text))
	if err != nil {
		t.Fatalf("parse metric exposition: %v", err)
	}
	samples := make(detailFixtureSet)
	for name, family := range families {
		for _, metric := range family.GetMetric() {
			labels := make(map[string]string, len(metric.GetLabel()))
			for _, label := range metric.GetLabel() {
				if _, exists := labels[label.GetName()]; exists {
					t.Fatalf("duplicate label %q on %s", label.GetName(), name)
				}
				labels[label.GetName()] = label.GetValue()
			}
			var value float64
			switch family.GetType() {
			case dto.MetricType_COUNTER:
				if metric.Counter == nil {
					t.Fatalf("counter %s has no counter value", name)
				}
				value = metric.GetCounter().GetValue()
			case dto.MetricType_GAUGE:
				if metric.Gauge == nil {
					t.Fatalf("gauge %s has no gauge value", name)
				}
				value = metric.GetGauge().GetValue()
			default:
				t.Fatalf("unexpected metric type %s for %s", family.GetType(), name)
			}
			addDetailFixtureSample(t, samples, detailFixtureSample{
				name: name, labels: labels, help: family.GetHelp(), kind: family.GetType(), value: value,
			})
		}
	}
	return samples
}

func readDetailFixtureRaw(t *testing.T, role string) bson.Raw {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("serverstatusv5", "testdata", "source", "server-status-"+role+"-5.0.34.json"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := fixturetool.ReconstructJSON(source)
	if err != nil {
		t.Fatal(err)
	}
	var raw bson.Raw
	if err := bson.UnmarshalExtJSON(data, true, &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

// The complete modern golden supplies the samples and metadata independently of the handler.
func detailFixtureBaseline(t *testing.T, role string) detailFixtureSet {
	t.Helper()
	golden, err := os.ReadFile(filepath.Join("serverstatusv5", "testdata", "golden", role+".prom"))
	if err != nil {
		t.Fatal(err)
	}
	detail := make(detailFixtureSet)
	for _, sample := range parseDetailFixtureSamples(t, string(golden)) {
		const oldPrefix = "mongodb_server_status_"
		if !strings.HasPrefix(sample.name, oldPrefix) {
			t.Fatalf("golden family %q has an unexpected prefix", sample.name)
		}
		sample.name = "mongo_detail_" + strings.TrimPrefix(sample.name, oldPrefix)
		addDetailFixtureSample(t, detail, sample)
	}
	if len(detail) == 0 {
		t.Fatal("empty golden fixture")
	}
	return detail
}

func selectDetailFixtureSamples(t *testing.T, source detailFixtureSet, predicate func(detailFixtureSample) bool) detailFixtureSet {
	t.Helper()
	selected := make(detailFixtureSet)
	for _, sample := range source {
		if predicate(sample) {
			addDetailFixtureSample(t, selected, sample)
		}
	}
	return selected
}

func assertDetailFixtureSamples(t *testing.T, want, got detailFixtureSet) {
	t.Helper()
	identities := make([]string, 0, len(want))
	for identity := range want {
		identities = append(identities, identity)
	}
	sort.Strings(identities)
	for _, identity := range identities {
		actual, exists := got[identity]
		if !exists {
			t.Fatalf("missing %s (got %d samples, want %d)", identity, len(got), len(want))
		}
		if !reflect.DeepEqual(actual, want[identity]) {
			t.Fatalf("%s differs: got %+v, want %+v", identity, actual, want[identity])
		}
	}
	for identity := range got {
		if _, exists := want[identity]; !exists {
			t.Fatalf("unexpected %s (got %d samples, want %d)", identity, len(got), len(want))
		}
	}
}

func TestDetailFixtureHTTPSelectionAgainstGolden(t *testing.T) {
	cases := []struct {
		name     string
		include  []string
		exclude  []string
		selected func(detailFixtureSample) bool
		nonempty bool
	}{
		{"wildcard", []string{"*"}, nil, func(s detailFixtureSample) bool { return true }, true},
		{"exact_family", []string{"mongo_detail_connections_exhaust_hello"}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_connections_exhaust_hello"
		}, true},
		{"wired_tiger_exact", []string{"mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total"}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total"
		}, true},
		{"wired_tiger_prefix", []string{"mongo_detail_wired_tiger_cache*"}, nil, func(s detailFixtureSample) bool {
			return strings.HasPrefix(s.name, "mongo_detail_wired_tiger_cache")
		}, true},
		{"wired_tiger_label", []string{`mongo_detail_wired_tiger_cache_eviction_walk_target_pages_bucket_total{lower_bound_pages="10"}`}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_wired_tiger_cache_eviction_walk_target_pages_bucket_total" && s.labels["lower_bound_pages"] == "10"
		}, true},
		{"wired_tiger_excludes", []string{"mongo_detail_wired_tiger_cache*"}, []string{"mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total", `mongo_detail_wired_tiger_cache_eviction_walk_target_pages_bucket_total{lower_bound_pages="0"}`}, func(s detailFixtureSample) bool {
			return strings.HasPrefix(s.name, "mongo_detail_wired_tiger_cache") && s.name != "mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total" && !(s.name == "mongo_detail_wired_tiger_cache_eviction_walk_target_pages_bucket_total" && s.labels["lower_bound_pages"] == "0")
		}, true},
		{"exact_not_prefix", []string{"mongo_detail_connections_exhaust"}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_connections_exhaust"
		}, false},
		{"prefix", []string{"mongo_detail_connections*"}, nil, func(s detailFixtureSample) bool {
			return strings.HasPrefix(s.name, "mongo_detail_connections")
		}, true},
		{"fixed_labels", []string{`mongo_detail_commands_total{command="find"}`}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_commands_total" && s.labels["command"] == "find"
		}, true},
		{"prefix_and_labels", []string{`mongo_detail_commands*{outcome="failed"}`}, nil, func(s detailFixtureSample) bool {
			return strings.HasPrefix(s.name, "mongo_detail_commands") && s.labels["outcome"] == "failed"
		}, true},
		{"decoded_label", []string{`mongo_detail_oplog_truncation_processing_method_info{method="sampling"}`}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_oplog_truncation_processing_method_info" && s.labels["method"] == "sampling"
		}, true},
		{"decoded_label_exclude", []string{`mongo_detail_repl_primary_only_service_state{service="rename_collection_participant_service"}`}, []string{`mongo_detail_repl_primary_only_service_state{state="paused"}`}, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_repl_primary_only_service_state" && s.labels["service"] == "rename_collection_participant_service" && s.labels["state"] != "paused"
		}, false},
		{"family_and_sample_excludes", []string{"*"}, []string{"mongo_detail_connections*", `mongo_detail_commands_total{command="find",outcome="failed"}`}, func(s detailFixtureSample) bool {
			return !strings.HasPrefix(s.name, "mongo_detail_connections") && !(s.name == "mongo_detail_commands_total" && s.labels["command"] == "find" && s.labels["outcome"] == "failed")
		}, true},
		{"exact_family_exclude", []string{"mongo_detail_command*"}, []string{"mongo_detail_commands_total"}, func(s detailFixtureSample) bool {
			return strings.HasPrefix(s.name, "mongo_detail_command") && s.name != "mongo_detail_commands_total"
		}, true},
		{"overlapping_includes", []string{`mongo_detail_commands_total{command="find"}`, `mongo_detail_commands*{outcome="total"}`, `mongo_detail_commands_total{outcome="total"}`}, nil, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_commands_total" && (s.labels["command"] == "find" || s.labels["outcome"] == "total")
		}, true},
		{"absent_label_is_not_empty", []string{`mongo_detail_commands_total{missing=""}`}, nil, func(s detailFixtureSample) bool {
			value, exists := s.labels["missing"]
			return s.name == "mongo_detail_commands_total" && exists && value == ""
		}, false},
	}
	for _, role := range []string{"primary", "secondary"} {
		t.Run(role, func(t *testing.T) {
			raw := readDetailFixtureRaw(t, role)
			detail := detailFixtureBaseline(t, role)
			for _, test := range cases {
				t.Run(test.name, func(t *testing.T) {
					rules, err := detailmetrics.Compile(test.include, test.exclude)
					if err != nil {
						t.Fatal(err)
					}
					calls := 0
					handler := newDetailedHandler(func() *mongo.Client { return new(mongo.Client) }, func(*mongo.Client) (bson.Raw, error) {
						calls++
						return raw, nil
					}, false, rules)
					response := serveDetailedRequest(handler)
					if response.Code != http.StatusOK || calls != 1 {
						t.Fatalf("detail status=%d, raw calls=%d: %s", response.Code, calls, response.Body.String())
					}
					want := selectDetailFixtureSamples(t, detail, test.selected)
					if (test.nonempty || test.name == "decoded_label_exclude" && role == "primary") && len(want) == 0 {
						t.Fatal("fixture contains no samples for this reference predicate")
					}
					got := parseDetailFixtureSamples(t, response.Body.String())
					assertDetailFixtureSamples(t, want, got)
				})
			}

			status := &mongod.ServerStatus{}
			if err := bson.Unmarshal(raw, status); err != nil {
				t.Fatal(err)
			}
			fastSamples := collectFastServerStatusMetrics(t, NewMongodbCollector(&MongodbCollectorOpts{}), status)
			for name := range fastSamples {
				if strings.HasPrefix(name, "mongo_detail_") || strings.HasPrefix(name, "mongodb_server_status_") {
					t.Errorf("fast collector emitted modern family %q", name)
				}
			}
		})
	}
}

func TestDetailFixtureHandlerReevaluatesReviewedSeries(t *testing.T) {
	rules, err := detailmetrics.Compile(
		[]string{"mongo_detail_commands*", `mongo_detail_commands_total{command="find"}`},
		[]string{`mongo_detail_commands_total{command="find",outcome="failed"}`, "mongo_detail_unknown_keys_total"},
	)
	if err != nil {
		t.Fatal(err)
	}
	raws := []bson.Raw{
		mustMarshalDetailedRaw(t, bson.D{
			{Key: "process", Value: "mongod"},
			{Key: "metrics", Value: bson.D{{Key: "commands", Value: bson.D{
				{Key: "aggregate", Value: bson.D{{Key: "total", Value: int64(52)}, {Key: "failed", Value: int64(27)}}},
			}}}},
		}),
		mustMarshalDetailedRaw(t, bson.D{
			{Key: "process", Value: "mongod"},
			{Key: "metrics", Value: bson.D{{Key: "commands", Value: bson.D{
				{Key: "aggregate", Value: bson.D{{Key: "total", Value: int64(52)}, {Key: "failed", Value: int64(27)}}},
				{Key: "find", Value: bson.D{{Key: "total", Value: int64(8)}, {Key: "failed", Value: "not numeric"}}},
				{Key: "unreviewed", Value: bson.D{{Key: "total", Value: int64(1)}}},
			}}}},
		}),
	}
	calls := 0
	handler := newDetailedHandler(func() *mongo.Client { return new(mongo.Client) }, func(*mongo.Client) (bson.Raw, error) {
		if calls >= len(raws) {
			return nil, fmt.Errorf("unexpected serverStatus call %d", calls+1)
		}
		raw := raws[calls]
		calls++
		return raw, nil
	}, false, rules)
	golden := detailFixtureBaseline(t, "primary")
	for i := range raws {
		response := serveDetailedRequest(handler)
		if response.Code != http.StatusOK {
			t.Fatalf("request %d: status=%d: %s", i+1, response.Code, response.Body.String())
		}
		want := selectDetailFixtureSamples(t, golden, func(s detailFixtureSample) bool {
			return s.name == "mongo_detail_commands_total" && (s.labels["command"] == "aggregate" || (i == 1 && s.labels["command"] == "find" && s.labels["outcome"] == "total"))
		})
		if len(want) != 2+i {
			t.Fatalf("request %d: golden has %d selected command samples, want %d", i+1, len(want), 2+i)
		}
		if i == 1 {
			addDetailFixtureSample(t, want, detailFixtureSample{
				name: "mongo_detail_unknown_keys_total", labels: map[string]string{"family": "commands"},
				help: "Total ignored unknown keys in bounded modern server-status families.", kind: dto.MetricType_COUNTER, value: 1,
			})
		}
		assertDetailFixtureSamples(t, want, parseDetailFixtureSamples(t, response.Body.String()))
	}
	if calls != len(raws) {
		t.Fatalf("two requests made %d serverStatus calls", calls)
	}
}
