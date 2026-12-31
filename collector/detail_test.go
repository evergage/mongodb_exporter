package collector

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/percona/mongodb_exporter/collector/serverstatusv5"
	"github.com/percona/mongodb_exporter/internal/detailmetrics"
)

func TestDetailedRawCollectorDescribeAndRegistrationDoNotQueryMongoDB(t *testing.T) {
	client := new(mongo.Client)
	clientCalls := 0
	rawCalls := 0
	raw := detailedRaw(t, "mongod", 1)
	rules := detailedRules(t, "*")
	handler := newDetailedHandler(
		func() *mongo.Client {
			clientCalls++
			return client
		},
		func(*mongo.Client) (bson.Raw, error) {
			rawCalls++
			return raw, nil
		},
		false,
		rules,
	)

	collector := &detailedRawCollector{module: serverstatusv5.NewDetailed(rules), raw: raw}
	descriptions := make(chan *prometheus.Desc)
	go func() {
		collector.Describe(descriptions)
		close(descriptions)
	}()
	descriptionCount := 0
	for range descriptions {
		descriptionCount++
	}
	if descriptionCount == 0 {
		t.Fatal("direct detailed collector Describe returned no descriptors")
	}

	registry := prometheus.NewPedanticRegistry()
	if err := registry.Register(collector); err != nil {
		t.Fatalf("register direct detailed collector: %v", err)
	}
	if clientCalls != 0 || rawCalls != 0 {
		t.Fatalf("Describe and registration made %d client calls and %d raw calls", clientCalls, rawCalls)
	}

	response := serveDetailedRequest(handler)
	if response.Code != http.StatusOK {
		t.Fatalf("detail status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if clientCalls != 1 || rawCalls != 1 {
		t.Fatalf("one request made %d client calls and %d raw calls, want one each", clientCalls, rawCalls)
	}
}

func TestDetailedHandlerSuppressionRejectsBeforeMongoDBAccess(t *testing.T) {
	clientCalls := 0
	rawCalls := 0
	handler := newDetailedHandler(
		func() *mongo.Client {
			clientCalls++
			return new(mongo.Client)
		},
		func(*mongo.Client) (bson.Raw, error) {
			rawCalls++
			return nil, nil
		},
		true,
		detailedRules(t, "*"),
	)

	response := serveDetailedRequest(handler)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("suppressed detail status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if clientCalls != 0 || rawCalls != 0 {
		t.Fatalf("suppressed request made %d client calls and %d raw calls", clientCalls, rawCalls)
	}
	assertNoPrometheusMetricSamples(t, response.Body.String())
}

func TestDetailedHandlerEmptyIncludesRejectBeforeMongoDBAccess(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rules detailmetrics.Rules
	}{
		{name: "zero value"},
		{name: "empty includes", rules: detailedRules(t)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clientCalls := 0
			rawCalls := 0
			handler := newDetailedHandler(
				func() *mongo.Client {
					clientCalls++
					return new(mongo.Client)
				},
				func(*mongo.Client) (bson.Raw, error) {
					rawCalls++
					return nil, nil
				},
				false,
				tc.rules,
			)

			response := serveDetailedRequest(handler)
			if response.Code != http.StatusServiceUnavailable {
				t.Fatalf("disabled detail status = %d, want %d", response.Code, http.StatusServiceUnavailable)
			}
			if clientCalls != 0 || rawCalls != 0 {
				t.Fatalf("disabled request made %d client calls and %d raw calls", clientCalls, rawCalls)
			}
			assertNoPrometheusMetricSamples(t, response.Body.String())
		})
	}
}

func TestDetailedHandlerNoMatchingDataStillCollectsDiagnostics(t *testing.T) {
	clientCalls := 0
	rawCalls := 0
	raw := mustMarshalDetailedRaw(t, bson.D{
		{Key: "process", Value: "mongod"},
		{Key: "asserts", Value: bson.D{{Key: "tripwire", Value: int64(31)}}},
		{Key: "metrics", Value: bson.D{{Key: "commands", Value: bson.D{
			{Key: "unreviewed", Value: bson.D{{Key: "total", Value: int64(1)}}},
		}}}},
	})
	handler := newDetailedHandler(
		func() *mongo.Client {
			clientCalls++
			return new(mongo.Client)
		},
		func(*mongo.Client) (bson.Raw, error) {
			rawCalls++
			return raw, nil
		},
		false,
		detailedRules(t, "mongo_detail_not_present"),
	)

	response := serveDetailedRequest(handler)
	if response.Code != http.StatusOK {
		t.Fatalf("no-match detail status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if clientCalls != 1 || rawCalls != 1 {
		t.Fatalf("enabled request made %d client calls and %d raw calls, want one each", clientCalls, rawCalls)
	}
	families := detailedResponseFamilies(t, response)
	if len(families) != 1 {
		t.Fatalf("no-match detail emitted unexpected families: %v", families)
	}
	assertDetailedCounterFamily(t, families, "mongo_detail_unknown_keys_total",
		"Total ignored unknown keys in bounded modern server-status families.",
		[]detailedExpectedSample{{labels: map[string]string{"family": "commands"}, value: 1}})
}

func TestDetailedHandlerRejectsMissingClientBeforeRawLookup(t *testing.T) {
	rawCalls := 0
	handler := newDetailedHandler(
		func() *mongo.Client { return nil },
		func(*mongo.Client) (bson.Raw, error) {
			rawCalls++
			return nil, nil
		},
		false,
		detailedRules(t, "*"),
	)
	response := serveDetailedRequest(handler)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing-client detail status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if rawCalls != 0 {
		t.Fatalf("missing client made %d raw calls", rawCalls)
	}
	assertNoPrometheusMetricSamples(t, response.Body.String())
}

func TestDetailedHandlerQueryFailureDoesNotPublishStaleSamples(t *testing.T) {
	client := new(mongo.Client)
	calls := 0
	handler := newDetailedHandler(
		func() *mongo.Client { return client },
		func(*mongo.Client) (bson.Raw, error) {
			calls++
			if calls == 1 {
				return detailedRaw(t, "mongod", 17), nil
			}
			return nil, errors.New("serverStatus failed")
		},
		false,
		detailedRules(t, "*"),
	)

	first := serveDetailedRequest(handler)
	if first.Code != http.StatusOK {
		t.Fatalf("successful detail status = %d, want %d: %s", first.Code, http.StatusOK, first.Body.String())
	}
	if !strings.Contains(first.Body.String(), "mongo_detail_asserts_tripwire_total 17") {
		t.Fatalf("successful detail body lacks request value: %s", first.Body.String())
	}

	failed := serveDetailedRequest(handler)
	if failed.Code != http.StatusInternalServerError {
		t.Fatalf("failed detail status = %d, want %d", failed.Code, http.StatusInternalServerError)
	}
	assertNoPrometheusMetricSamples(t, failed.Body.String())
	if strings.Contains(failed.Body.String(), " 17") {
		t.Fatalf("failed detail response published the preceding request value: %s", failed.Body.String())
	}
	if calls != 2 {
		t.Fatalf("two requests made %d raw calls, want 2", calls)
	}
}

func TestDetailedHandlerRejectsMongosFromRawResponse(t *testing.T) {
	rawCalls := 0
	handler := newDetailedHandler(
		func() *mongo.Client { return new(mongo.Client) },
		func(*mongo.Client) (bson.Raw, error) {
			rawCalls++
			return detailedRaw(t, "mongos", 23), nil
		},
		false,
		detailedRules(t, "*"),
	)

	response := serveDetailedRequest(handler)
	if response.Code != http.StatusNotImplemented {
		t.Fatalf("mongos detail status = %d, want %d", response.Code, http.StatusNotImplemented)
	}
	if rawCalls != 1 {
		t.Fatalf("mongos detail made %d raw calls, want 1", rawCalls)
	}
	if !strings.Contains(response.Body.String(), "unavailable on mongos") {
		t.Fatalf("mongos response does not explain unavailability: %s", response.Body.String())
	}
	assertNoPrometheusMetricSamples(t, response.Body.String())
}

func TestDetailedHandlerEmitsOnlyDetailedModernMetrics(t *testing.T) {
	raw := mustMarshalDetailedRaw(t, bson.D{
		{Key: "process", Value: "mongod"},
		{Key: "asserts", Value: bson.D{{Key: "tripwire", Value: int64(31)}}},
		{Key: "metrics", Value: bson.D{{Key: "commands", Value: bson.D{
			{Key: "find", Value: bson.D{{Key: "total", Value: int64(13)}, {Key: "failed", Value: int64(2)}}},
			{Key: "insert", Value: bson.D{{Key: "total", Value: int64(19)}}},
			{Key: "unreviewed", Value: bson.D{{Key: "total", Value: int64(23)}}},
		}}}},
		{Key: "wiredTiger", Value: bson.D{{
			Key:   "cache",
			Value: bson.D{{Key: "bytes allocated for updates", Value: int64(37)}},
		}}},
	})

	handler := newDetailedHandler(
		func() *mongo.Client { return new(mongo.Client) },
		func(*mongo.Client) (bson.Raw, error) { return raw, nil },
		false,
		detailedRules(t, "mongo_detail_asserts_tripwire_total", `mongo_detail_commands_total{command="find"}`, "mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total"),
	)
	response := serveDetailedRequest(handler)
	if response.Code != http.StatusOK {
		t.Fatalf("detail status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	families := detailedResponseFamilies(t, response)
	if len(families) != 4 {
		t.Fatalf("detail emitted unexpected families: %v", families)
	}
	assertDetailedCounterFamily(t, families, "mongo_detail_asserts_tripwire_total",
		"MongoDB serverStatus asserts.tripwire.",
		[]detailedExpectedSample{{labels: map[string]string{}, value: 31}})
	assertDetailedCounterFamily(t, families, "mongo_detail_commands_total",
		"Total MongoDB serverStatus command executions by command and outcome; total includes failed executions.",
		[]detailedExpectedSample{
			{labels: map[string]string{"command": "find", "outcome": "total"}, value: 13},
			{labels: map[string]string{"command": "find", "outcome": "failed"}, value: 2},
		})
	assertDetailedCounterFamily(t, families, "mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total",
		"MongoDB serverStatus wiredTiger.cache['bytes allocated for updates'].",
		[]detailedExpectedSample{{labels: map[string]string{}, value: 37}})
	assertDetailedCounterFamily(t, families, "mongo_detail_unknown_keys_total",
		"Total ignored unknown keys in bounded modern server-status families.",
		[]detailedExpectedSample{{labels: map[string]string{"family": "commands"}, value: 1}})
	for name := range families {
		if !strings.HasPrefix(name, detailmetrics.Prefix) {
			t.Fatalf("detail body contains non-detail family %q: %s", name, response.Body.String())
		}
	}
}

func TestDetailedExpositionRejectsUnexpectedInputNamespace(t *testing.T) {
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		prometheus.NewCounter(prometheus.CounterOpts{Name: "mongodb_server_status_valid_total", Help: "Valid metric."}),
		prometheus.NewCounter(prometheus.CounterOpts{Name: "unexpected_metric_total", Help: "Invalid metric."}),
	)

	response := serveDetailedRequest(newDetailedExpositionHandler(registry))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("invalid namespace status = %d, want %d: %s", response.Code, http.StatusInternalServerError, response.Body.String())
	}
	assertNoPrometheusMetricSamples(t, response.Body.String())
}

func TestDetailedHandlerAccumulatesDiagnosticsAcrossRequestLocalRawResponses(t *testing.T) {
	client := new(mongo.Client)
	raws := []bson.Raw{
		mustMarshalDetailedRaw(t, bson.D{
			{Key: "process", Value: "mongod"},
			{Key: "asserts", Value: bson.D{{Key: "tripwire", Value: int64(101)}}},
			{Key: "catalogStats", Value: bson.D{{Key: "capped", Value: "not numeric"}}},
			{Key: "wiredTiger", Value: bson.D{{Key: "cache", Value: bson.D{{Key: "bytes allocated for updates", Value: "not numeric"}}}}},
			{Key: "metrics", Value: bson.D{{Key: "commands", Value: bson.D{{Key: "unreviewed", Value: bson.D{{Key: "total", Value: int64(1)}}}}}}},
		}),
		mustMarshalDetailedRaw(t, bson.D{
			{Key: "process", Value: "mongod"},
			{Key: "asserts", Value: bson.D{{Key: "tripwire", Value: int64(202)}}},
			{Key: "catalogStats", Value: bson.D{{Key: "capped", Value: "still not numeric"}}},
			{Key: "wiredTiger", Value: bson.D{{Key: "cache", Value: bson.D{{Key: "bytes allocated for updates", Value: "still not numeric"}}}}},
			{Key: "metrics", Value: bson.D{{Key: "commands", Value: bson.D{{Key: "unreviewed", Value: bson.D{{Key: "total", Value: int64(2)}}}}}}},
		}),
	}
	call := 0
	handler := newDetailedHandler(
		func() *mongo.Client { return client },
		func(*mongo.Client) (bson.Raw, error) {
			raw := raws[call]
			call++
			return raw, nil
		},
		false,
		detailedRules(t, "*"),
	)

	first := serveDetailedRequest(handler)
	second := serveDetailedRequest(handler)
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("detail statuses = %d, %d; want 200, 200", first.Code, second.Code)
	}
	firstBody := first.Body.String()
	secondBody := second.Body.String()
	for metric, want := range map[string]string{
		`mongo_detail_decode_errors_total{family="mongodb_server_status_catalog_stats_capped"}`:                                "1",
		`mongo_detail_decode_errors_total{family="mongodb_server_status_wired_tiger_cache_bytes_allocated_for_updates_total"}`: "1",
		`mongo_detail_unknown_keys_total{family="commands"}`:                                                                   "1",
	} {
		if !strings.Contains(firstBody, metric+" "+want) {
			t.Fatalf("first detail body lacks %s %s: %s", metric, want, firstBody)
		}
	}
	for metric, want := range map[string]string{
		`mongo_detail_decode_errors_total{family="mongodb_server_status_catalog_stats_capped"}`:                                "2",
		`mongo_detail_decode_errors_total{family="mongodb_server_status_wired_tiger_cache_bytes_allocated_for_updates_total"}`: "2",
		`mongo_detail_unknown_keys_total{family="commands"}`:                                                                   "2",
	} {
		if !strings.Contains(secondBody, metric+" "+want) {
			t.Fatalf("second detail body lacks %s %s: %s", metric, want, secondBody)
		}
	}
	if !strings.Contains(firstBody, "mongo_detail_asserts_tripwire_total 101") || strings.Contains(firstBody, "mongo_detail_asserts_tripwire_total 202") {
		t.Fatalf("first detail response did not retain only its request-local raw value: %s", firstBody)
	}
	if !strings.Contains(secondBody, "mongo_detail_asserts_tripwire_total 202") || strings.Contains(secondBody, "mongo_detail_asserts_tripwire_total 101") {
		t.Fatalf("second detail response did not retain only its request-local raw value: %s", secondBody)
	}
}

func TestDetailedHandlerConcurrentRequestsKeepRawResponsesLocalWhileSimulatedFastRawOperationOverlaps(t *testing.T) {
	client := new(mongo.Client)
	firstRaw := detailedRaw(t, "mongod", 101)
	secondRaw := detailedRaw(t, "mongod", 202)
	fastRaw := detailedRaw(t, "mongod", 303)
	firstEntered := make(chan struct{})
	secondEntered := make(chan struct{})
	fastEntered := make(chan struct{})
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})
	releaseFast := make(chan struct{})
	var mu sync.Mutex
	detailRawCalls := 0
	fastRawCalls := 0

	handler := newDetailedHandler(
		func() *mongo.Client { return client },
		func(*mongo.Client) (bson.Raw, error) {
			mu.Lock()
			detailRawCalls++
			call := detailRawCalls
			mu.Unlock()
			switch call {
			case 1:
				close(firstEntered)
				<-releaseFirst
				return firstRaw, nil
			case 2:
				close(secondEntered)
				<-releaseSecond
				return secondRaw, nil
			default:
				return nil, errors.New("unexpected extra detailed serverStatus request")
			}
		},
		false,
		detailedRules(t, "*"),
	)
	simulatedFastRawGetter := func(*mongo.Client) (bson.Raw, error) {
		mu.Lock()
		fastRawCalls++
		mu.Unlock()
		close(fastEntered)
		<-releaseFast
		return fastRaw, nil
	}

	firstResult := make(chan *httptest.ResponseRecorder, 1)
	secondResult := make(chan *httptest.ResponseRecorder, 1)
	fastResult := make(chan error, 1)
	go func() { firstResult <- serveDetailedRequest(handler) }()
	<-firstEntered
	go func() {
		_, err := simulatedFastRawGetter(client)
		fastResult <- err
	}()
	<-fastEntered
	go func() { secondResult <- serveDetailedRequest(handler) }()
	<-secondEntered

	// The simulated fast operation completes while both detail requests are
	// blocked in their own raw getters, so the three operations overlap.
	close(releaseFast)
	if err := <-fastResult; err != nil {
		t.Fatalf("simulated fast raw operation: %v", err)
	}
	close(releaseSecond)
	second := <-secondResult
	close(releaseFirst)
	first := <-firstResult

	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("concurrent detail statuses = %d, %d; want 200, 200", first.Code, second.Code)
	}
	firstBody := first.Body.String()
	secondBody := second.Body.String()
	if !strings.Contains(firstBody, "mongo_detail_asserts_tripwire_total 101") || strings.Contains(firstBody, " 202") || strings.Contains(firstBody, " 303") {
		t.Fatalf("first detail response did not retain only its request-local raw value: %s", firstBody)
	}
	if !strings.Contains(secondBody, "mongo_detail_asserts_tripwire_total 202") || strings.Contains(secondBody, " 101") || strings.Contains(secondBody, " 303") {
		t.Fatalf("second detail response did not retain only its request-local raw value: %s", secondBody)
	}
	mu.Lock()
	defer mu.Unlock()
	if detailRawCalls != 2 {
		t.Fatalf("two concurrent detail requests made %d raw calls, want exactly one each", detailRawCalls)
	}
	if fastRawCalls != 1 {
		t.Fatalf("simulated fast operation made %d raw calls, want 1", fastRawCalls)
	}
}

func detailedRaw(t *testing.T, process string, tripwire int64) bson.Raw {
	t.Helper()
	return mustMarshalDetailedRaw(t, bson.D{
		{Key: "process", Value: process},
		{Key: "asserts", Value: bson.D{{Key: "tripwire", Value: tripwire}}},
	})
}

func mustMarshalDetailedRaw(t *testing.T, document interface{}) bson.Raw {
	t.Helper()
	data, err := bson.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return bson.Raw(data)
}

func serveDetailedRequest(handler http.Handler) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/metrics/detail", nil)
	handler.ServeHTTP(response, request)
	return response
}

func detailedRules(t *testing.T, include ...string) detailmetrics.Rules {
	t.Helper()
	rules, err := detailmetrics.Compile(include, nil)
	if err != nil {
		t.Fatalf("compile detail rules: %v", err)
	}
	return rules
}

func detailedResponseFamilies(t *testing.T, response *httptest.ResponseRecorder) map[string]*dto.MetricFamily {
	t.Helper()
	parser := expfmt.TextParser{}
	families, err := parser.TextToMetricFamilies(strings.NewReader(response.Body.String()))
	if err != nil {
		t.Fatalf("parse detail metrics: %v\n%s", err, response.Body.String())
	}
	return families
}

type detailedExpectedSample struct {
	labels map[string]string
	value  float64
}

func assertDetailedCounterFamily(t *testing.T, families map[string]*dto.MetricFamily, name, help string, want []detailedExpectedSample) {
	t.Helper()
	family := families[name]
	if family == nil {
		t.Fatalf("missing detail family %q", name)
	}
	if family.GetName() != name || family.GetHelp() != help || family.GetType() != dto.MetricType_COUNTER {
		t.Fatalf("detail family %q has name %q, help %q and type %s", name, family.GetName(), family.GetHelp(), family.GetType())
	}
	if len(family.GetMetric()) != len(want) {
		t.Fatalf("detail family %q has %d samples, want %d", name, len(family.GetMetric()), len(want))
	}
	seen := make([]bool, len(want))
	for _, metric := range family.GetMetric() {
		labels := make(map[string]string, len(metric.GetLabel()))
		for _, label := range metric.GetLabel() {
			labels[label.GetName()] = label.GetValue()
		}
		matched := false
		for i, sample := range want {
			if !seen[i] && reflect.DeepEqual(labels, sample.labels) {
				if metric.GetCounter() == nil || metric.GetCounter().GetValue() != sample.value {
					t.Fatalf("detail family %q labels %v has counter %v, want %v", name, labels, metric.GetCounter(), sample.value)
				}
				seen[i] = true
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("detail family %q has unexpected or duplicate labels %v", name, labels)
		}
	}
}

func assertNoPrometheusMetricSamples(t *testing.T, body string) {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		parser := expfmt.TextParser{}
		families, err := parser.TextToMetricFamilies(strings.NewReader(line + "\n"))
		if err != nil {
			continue
		}
		for name, family := range families {
			if len(family.GetMetric()) != 0 {
				t.Fatalf("response unexpectedly contains Prometheus sample %q: %s", name, body)
			}
		}
	}
}
