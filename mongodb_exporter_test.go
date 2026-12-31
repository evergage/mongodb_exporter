package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/andreyvit/diff"
	pmmVersion "github.com/percona/pmm/version"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/version"
	"github.com/stretchr/testify/assert"

	"github.com/percona/mongodb_exporter/collector"
	"github.com/percona/mongodb_exporter/internal/detailmetrics"
	"github.com/percona/mongodb_exporter/shared"
)

var Update = flag.Bool("update", false, "update .golden files")

// bin stores information about path of executable and attached port
type bin struct {
	path string
	port int
}

// TestBin builds, runs and tests binary.
func TestBin(t *testing.T) {
	if testing.Short() {
		t.Skip("-short is passed, skipping integration test")
	}

	var err error
	binName := "mongodb_exporter"

	binDir, err := ioutil.TempDir("/tmp", binName+"-test-bindir-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		err := os.RemoveAll(binDir)
		if err != nil {
			t.Fatal(err)
		}
	}()

	importpath := "github.com/percona/mongodb_exporter/vendor/github.com/percona/pmm"
	path := binDir + "/" + binName
	xVariables := map[string]string{
		importpath + "/version.Version":    "gotest-version",
		importpath + "/version.Branch":     "gotest-branch",
		importpath + "/version.FullCommit": "gotest-revision",
	}
	var ldflags []string
	for x, value := range xVariables {
		ldflags = append(ldflags, fmt.Sprintf("-X %s=%s", x, value))
	}
	cmd := exec.Command(
		"go",
		"build",
		"-o",
		path,
		"-ldflags",
		strings.Join(ldflags, " "),
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err = cmd.Run()
	if err != nil {
		t.Fatalf("Failed to build: %s", err)
	}

	tests := []func(*testing.T, bin){
		testFlagHelp,
		testFlagTest,
		testFlagTestWithTLS,
		testFlagVersion,
		testLandingPage,
		testDefaultGatherer,
		testBuildVersionGatherer,
	}

	portStart := 56000
	t.Run(binName, func(t *testing.T) {
		for _, f := range tests {
			f := f // capture range variable
			fName := runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name()
			portStart++
			data := bin{
				path: path,
				port: portStart,
			}
			t.Run(fName, func(t *testing.T) {
				t.Parallel()
				f(t, data)
			})
		}
	})
}

func testFlagHelp(t *testing.T, data bin) {
	cmd := exec.Command(
		data.path,
		"--help",
	)

	output, _ := cmd.CombinedOutput()
	output = regexp.MustCompile(regexp.QuoteMeta(data.path)).ReplaceAll(output, []byte("mongodb_exporter"))
	actual := string(output)

	filename := path.Join("testdata", path.Base(t.Name())+".golden")
	if *Update {
		err := ioutil.WriteFile(filename, output, 0600)
		assert.NoError(t, err)
	}
	b, err := ioutil.ReadFile(filename)
	assert.NoError(t, err)
	expected := string(b)

	if actual != expected {
		t.Errorf("diff:\n%s", diff.LineDiff(expected, actual))
	}
}

func testFlagVersion(t *testing.T, data bin) {
	// TODO: Doesn't work with go 1.13+. Should be refactored.
	t.Skip()
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		data.path,
		"--version",
		"--web.listen-address", fmt.Sprintf(":%d", data.port),
	)

	b := &bytes.Buffer{}
	cmd.Stdout = b
	cmd.Stderr = b

	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	expectedRegexp := `mongodb_exporter, version gotest-version \(branch: gotest-branch, revision: gotest-revision\)
  build user:
  build date:
  go version:
`

	expectedScanner := bufio.NewScanner(bytes.NewBufferString(expectedRegexp))
	defer func() {
		if err := expectedScanner.Err(); err != nil {
			t.Fatal(err)
		}
	}()

	gotScanner := bufio.NewScanner(b)
	defer func() {
		if err := gotScanner.Err(); err != nil {
			t.Fatal(err)
		}
	}()

	for gotScanner.Scan() {
		if !expectedScanner.Scan() {
			t.Fatalf("didn't expected more data but got '%s'", gotScanner.Text())
		}
		ok, err := regexp.MatchString(expectedScanner.Text(), gotScanner.Text())
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Fatalf("'%s' does not match regexp '%s'", gotScanner.Text(), expectedScanner.Text())
		}
	}

	if expectedScanner.Scan() {
		t.Errorf("expected '%s' but didn't got more data", expectedScanner.Text())
	}
}

func testLandingPage(t *testing.T, data bin) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Run exporter.
	cmd := exec.CommandContext(
		ctx,
		data.path,
		"--web.listen-address", fmt.Sprintf(":%d", data.port),
	)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()

	// Get the main page.
	urlToGet := fmt.Sprintf("http://127.0.0.1:%d", data.port)
	body, err := waitForBody(urlToGet)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)

	expected := `<html>
<head>
	<title>MongoDB exporter</title>
</head>
<body>
	<h1>MongoDB exporter</h1>
	<p><a href="/metrics">Metrics</a></p>
</body>
</html>`
	assert.Equal(t, expected, got)
}

func testDefaultGatherer(t *testing.T, data bin) {
	metricPath := "/metrics"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		data.path,
		"--web.telemetry-path", metricPath,
		"--web.listen-address", fmt.Sprintf(":%d", data.port),
	)

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()

	body, err := waitForBody(fmt.Sprintf("http://127.0.0.1:%d%s", data.port, metricPath))
	if err != nil {
		t.Fatalf("unable to get metrics: %s", err)
	}
	got := string(body)

	metricsPrefixes := []string{
		"go_gc_duration_seconds",
		"go_goroutines",
		"go_memstats",
	}

	for _, prefix := range metricsPrefixes {
		if !strings.Contains(got, prefix) {
			t.Fatalf("no metric starting with %s", prefix)
		}
	}
}

func testBuildVersionGatherer(t *testing.T, data bin) {
	metricPath := "/metrics"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		data.path,
		"--web.telemetry-path", metricPath,
		"--web.listen-address", fmt.Sprintf(":%d", data.port),
	)

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()

	body, err := waitForBody(fmt.Sprintf("http://127.0.0.1:%d%s", data.port, metricPath))
	if err != nil {
		t.Fatalf("unable to get metrics: %s", err)
	}
	got := string(body)

	metricsPrefixes := []string{
		"mongodb_exporter_build_info",
	}

	for _, prefix := range metricsPrefixes {
		if !strings.Contains(got, prefix) {
			t.Fatalf("no metric starting with %s", prefix)
		}
	}
}

func testFlagTest(t *testing.T, data bin) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		data.path,
		"--test",
	)

	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Log(string(b))
		t.Fatal(err)
	}
	buildInfo := shared.BuildInfo{}
	err = json.Unmarshal(b, &buildInfo)
	if err != nil {
		t.Fatal(err)
	}

	if reflect.DeepEqual(buildInfo, shared.BuildInfo{}) {
		t.Fatalf("buildInfo is empty")
	}
}

func testFlagTestWithTLS(t *testing.T, data bin) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tlsCertificateKeyFile := "testdata/client.pem"
	tlsCAFile := "testdata/ca.crt"

	cmd := exec.CommandContext(
		ctx,
		data.path,
		"--mongodb.uri=mongodb://127.0.0.1:27017/admin/?ssl=true&tlsCertificateKeyFile="+tlsCertificateKeyFile+"&tlsCAFile="+tlsCAFile+"&tlsInsecure=true&serverSelectionTimeoutMS=2000",
		"--test",
	)

	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Log(string(b))
		t.Fatal(err)
	}
	buildInfo := shared.BuildInfo{}
	err = json.Unmarshal(b, &buildInfo)
	if err != nil {
		t.Fatal(err)
	}

	if reflect.DeepEqual(buildInfo, shared.BuildInfo{}) {
		t.Fatalf("buildInfo is empty")
	}
}

// waitForBody is a helper function which makes http calls until http server is up
// and then returns body of the successful call.
func waitForBody(urlToGet string) (body []byte, err error) {
	tries := 60

	// Get data, but we need to wait a bit for http server.
	for i := 0; i <= tries; i++ {
		// Try to get web page.
		body, err = getBody(urlToGet)
		if err == nil {
			return body, err
		}

		// If there is a syscall.ECONNREFUSED error (web server not available) then retry.
		if urlError, ok := err.(*url.Error); ok {
			if opError, ok := urlError.Err.(*net.OpError); ok {
				if osSyscallError, ok := opError.Err.(*os.SyscallError); ok {
					if osSyscallError.Err == syscall.ECONNREFUSED {
						time.Sleep(1 * time.Second)
						continue
					}
				}
			}
		}

		// There was an error, and it wasn't syscall.ECONNREFUSED.
		return nil, err
	}

	return nil, fmt.Errorf("failed to GET %s after %d tries: %s", urlToGet, tries, err)
}

// getBody is a helper function which retrieves http body from given address.
func getBody(urlToGet string) ([]byte, error) {
	resp, err := http.Get(urlToGet)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	return body, nil
}

func TestVersionInfo(t *testing.T) {
	t.Run("Check version parameters", func(t *testing.T) {
		var currentTime = time.Now()
		pmmVersion.Version = "1.2.3"
		pmmVersion.PMMVersion = "4.5.6"
		pmmVersion.FullCommit = "test-commit-sha"
		pmmVersion.Branch = "test-branch"
		pmmVersion.Timestamp = strconv.FormatInt(currentTime.Unix(), 10)

		initVersionInfo()

		assert.Equal(t, pmmVersion.Version+"-pmm-"+pmmVersion.PMMVersion, version.Version)
		assert.Equal(t, pmmVersion.FullCommit, version.Revision)
		assert.Equal(t, pmmVersion.Branch, version.Branch)
		assert.Equal(t, currentTime.Format(versionDataFormat), version.BuildDate)
	})

	t.Run("Check Empty Timestamp", func(t *testing.T) {
		pmmVersion.Timestamp = ""
		initVersionInfo()
		assert.Equal(t, time.Unix(0, 0).Format(versionDataFormat), version.BuildDate)
	})

	t.Run("Check PMMVersion Empty", func(t *testing.T) {
		pmmVersion.Version = "1.2.3"
		pmmVersion.PMMVersion = ""
		initVersionInfo()
		assert.Equal(t, pmmVersion.Version, version.Version)
	})
}

func TestNewMetricsHandlersKeepFastAndDetailGatherersSeparate(t *testing.T) {
	previousRegisterer := prometheus.DefaultRegisterer
	previousGatherer := prometheus.DefaultGatherer
	fastRegistry := prometheus.NewRegistry()
	prometheus.DefaultRegisterer = fastRegistry
	prometheus.DefaultGatherer = fastRegistry
	defer func() {
		prometheus.DefaultRegisterer = previousRegisterer
		prometheus.DefaultGatherer = previousGatherer
	}()

	fastOnly := prometheus.NewGauge(prometheus.GaugeOpts{Name: "fast_route_only", Help: "Test-only fast route metric."})
	fastOnly.Set(1)
	if err := fastRegistry.Register(fastOnly); err != nil {
		t.Fatal(err)
	}

	mongodbCollector := collector.NewMongodbCollector(&collector.MongodbCollectorOpts{
		URI:                    "mongodb://127.0.0.1:1/?serverSelectionTimeoutMS=1",
		SuppressServerStatusV5: true,
	})
	rules, err := detailmetrics.Compile([]string{"*"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	fast, detail := newMetricsHandlers(mongodbCollector, rules)

	fastResponse := httptest.NewRecorder()
	fast.ServeHTTP(fastResponse, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if fastResponse.Code != http.StatusOK {
		t.Fatalf("fast handler status = %d, want %d: %s", fastResponse.Code, http.StatusOK, fastResponse.Body.String())
	}
	if !strings.Contains(fastResponse.Body.String(), "fast_route_only 1") {
		t.Fatalf("fast handler did not use the default gatherer: %s", fastResponse.Body.String())
	}

	detailResponse := httptest.NewRecorder()
	detail.ServeHTTP(detailResponse, httptest.NewRequest(http.MethodGet, "/metrics/detail", nil))
	if detailResponse.Code < 400 {
		t.Fatalf("suppressed detail status = %d, want non-2xx", detailResponse.Code)
	}
	if strings.Contains(detailResponse.Body.String(), "fast_route_only") {
		t.Fatalf("detail handler leaked the fast gatherer: %s", detailResponse.Body.String())
	}
}

func testMetricFamily(name string) *dto.MetricFamily {
	help := "Route test metric."
	labelName, labelValue := "target", "primary"
	value := 42.0
	return &dto.MetricFamily{
		Name: &name,
		Help: &help,
		Type: dto.MetricType_GAUGE.Enum(),
		Metric: []*dto.Metric{{
			Label: []*dto.LabelPair{{Name: &labelName, Value: &labelValue}},
			Gauge: &dto.Gauge{Value: &value},
		}},
	}
}

func testAggregateFamily(name string, kind dto.MetricType) *dto.MetricFamily {
	family := testMetricFamily(name)
	count, sum := uint64(1), 42.0
	family.Type = kind.Enum()
	family.Metric[0].Gauge = nil
	switch kind {
	case dto.MetricType_HISTOGRAM:
		family.Metric[0].Histogram = &dto.Histogram{SampleCount: &count, SampleSum: &sum}
	case dto.MetricType_SUMMARY:
		family.Metric[0].Summary = &dto.Summary{SampleCount: &count, SampleSum: &sum}
	}
	return family
}

func TestDetailPublicName(t *testing.T) {
	for _, tt := range []struct {
		internal string
		public   string
		ok       bool
	}{
		{"mongodb_server_status_connections", "mongo_detail_connections", true},
		{"mongodb_server_status_wired_tiger_cache_bytes_allocated_for_updates_total", "mongo_detail_wired_tiger_cache_bytes_allocated_for_updates_total", true},
		{"mongodb_server_status_mongodb_server_status_connections", "mongo_detail_mongodb_server_status_connections", true},
		{"mongodb_server_status_", "", false},
		{"mongodb_server_status", "", false},
		{"xmongodb_server_status_connections", "", false},
		{"mongo_detail_connections", "", false},
		{"", "", false},
	} {
		got, ok := detailmetrics.PublicName(tt.internal)
		if got != tt.public || ok != tt.ok {
			t.Errorf("PublicName(%q) = %q, %t; want %q, %t", tt.internal, got, ok, tt.public, tt.ok)
		}
	}
}

func TestDetailGathererPreservesFamiliesAndErrors(t *testing.T) {
	gatherErr := errors.New("partial collection")
	data := testMetricFamily("mongodb_server_status_connections")
	diagnostic := testMetricFamily("mongodb_server_status_decode_errors_total")
	*diagnostic.Metric[0].Label[0].Value = "mongodb_server_status_connections"
	families := []*dto.MetricFamily{data, diagnostic}
	gatherer := detailmetrics.DetailGatherer(prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		return families, gatherErr
	}))

	got, err := gatherer.Gather()
	wantData := testMetricFamily("mongo_detail_connections")
	wantDiagnostic := testMetricFamily("mongo_detail_decode_errors_total")
	*wantDiagnostic.Metric[0].Label[0].Value = "mongodb_server_status_connections"
	want := []*dto.MetricFamily{wantData, wantDiagnostic}
	if err != gatherErr || !reflect.DeepEqual(got, want) {
		t.Fatalf("detail gather = %#v, %v; want %#v, %v", got, err, want, gatherErr)
	}

	first := testMetricFamily("mongodb_server_status_connections")
	bad := testMetricFamily("unexpected_metric")
	gatherer = detailmetrics.DetailGatherer(prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		return []*dto.MetricFamily{first, bad}, gatherErr
	}))
	got, err = gatherer.Gather()
	if len(got) != 0 || !errors.Is(err, gatherErr) {
		t.Fatalf("invalid detail gather = %#v, %v; want no families and wrapped collection error", got, err)
	}
	if first.GetName() != "mongodb_server_status_connections" {
		t.Fatalf("detail family was renamed before validation: %q", first.GetName())
	}
}

func TestFastGathererPreservesPartialErrors(t *testing.T) {
	gatherErr := errors.New("partial collection")
	families := []*dto.MetricFamily{testMetricFamily("ordinary")}
	gatherer := detailmetrics.FastGatherer(prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		return families, gatherErr
	}))
	got, err := gatherer.Gather()
	if err != gatherErr || len(got) != 1 || &got[0] != &families[0] || got[0] != families[0] {
		t.Fatalf("ordinary gather = %#v, %v; want the original families and error", got, err)
	}

	families = append(families, testMetricFamily("mongo_detail_reserved"))
	got, err = gatherer.Gather()
	if len(got) != 0 || !errors.Is(err, gatherErr) {
		t.Fatalf("reserved gather = %#v, %v; want no families and wrapped collection error", got, err)
	}
}

func TestFastMetricsHandlerNamespaceAndGatherErrors(t *testing.T) {
	previousRegisterer := prometheus.DefaultRegisterer
	previousGatherer := prometheus.DefaultGatherer
	defer func() {
		prometheus.DefaultRegisterer = previousRegisterer
		prometheus.DefaultGatherer = previousGatherer
	}()

	exporter := collector.NewMongodbCollector(&collector.MongodbCollectorOpts{
		URI:                    "mongodb://127.0.0.1:1/?serverSelectionTimeoutMS=1",
		SuppressServerStatusV5: true,
	})
	gatherErr := errors.New("partial collection")
	tests := []struct {
		name     string
		extra    *dto.MetricFamily
		err      error
		wantCode int
	}{
		{name: "ordinary", wantCode: http.StatusOK},
		{name: "ordinary partial error", err: gatherErr, wantCode: http.StatusOK},
		{name: "reserved family", extra: testMetricFamily("mongo_detail_unexpected"), wantCode: http.StatusInternalServerError},
		{name: "reserved family with partial error", extra: testMetricFamily("mongo_detail_unexpected"), err: gatherErr, wantCode: http.StatusInternalServerError},
		{name: "histogram generates reserved names", extra: testAggregateFamily("mongo_detail", dto.MetricType_HISTOGRAM), wantCode: http.StatusInternalServerError},
		{name: "summary generates reserved names", extra: testAggregateFamily("mongo_detail", dto.MetricType_SUMMARY), wantCode: http.StatusInternalServerError},
		{name: "base name gauge is allowed", extra: testMetricFamily("mongo_detail"), wantCode: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			families := []*dto.MetricFamily{testMetricFamily("fast_route_only")}
			if tt.extra != nil {
				families = append(families, tt.extra)
			}
			prometheus.DefaultRegisterer = prometheus.NewRegistry()
			prometheus.DefaultGatherer = prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
				return families, tt.err
			})
			fast, _ := newMetricsHandlers(exporter, detailmetrics.Rules{})
			response := httptest.NewRecorder()
			fast.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
			body := response.Body.String()
			if response.Code != tt.wantCode {
				t.Fatalf("fast status = %d, want %d: %s", response.Code, tt.wantCode, body)
			}
			if tt.wantCode == http.StatusOK {
				want := "# HELP fast_route_only Route test metric.\n# TYPE fast_route_only gauge\nfast_route_only{target=\"primary\"} 42\n"
				if !strings.Contains(body, want) {
					t.Fatalf("ordinary metric changed or missing: %s", body)
				}
				if tt.extra != nil && !strings.Contains(body, "mongo_detail{target=\"primary\"} 42\n") {
					t.Fatalf("permitted base-name gauge missing: %s", body)
				}
			} else if strings.Contains(body, "# HELP ") || strings.Contains(body, "# TYPE ") || strings.Contains(body, "fast_route_only{") {
				t.Fatalf("failed scrape exposed metric families: %s", body)
			}
		})
	}
}

func TestDetailConfigStartup(t *testing.T) {
	const helperEnv = "MONGODB_EXPORTER_DETAIL_STARTUP_HELPER"
	const configEnv = "MONGODB_EXPORTER_DETAIL_STARTUP_CONFIG"
	if mode := os.Getenv(helperEnv); mode != "" {
		os.Args = []string{"mongodb_exporter", "--collector.detail-config", os.Getenv(configEnv), "--web.listen-address", "127.0.0.1:0", "--mongodb.uri=not-a-mongodb-uri"}
		if mode == "test" {
			os.Args = append(os.Args, "--test")
		}
		// Startup must reject the config before registering collectors.
		prometheus.DefaultRegisterer = nil
		main()
		t.Fatal("exporter returned without exiting")
	}

	dir, err := ioutil.TempDir("", "detail-config-startup-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	missing := path.Join(dir, "missing.yaml")
	invalid := path.Join(dir, "invalid.yaml")
	selector := "mongo_detail_connections=~"
	if err := ioutil.WriteFile(invalid, []byte("detail:\n  include:\n    - '"+selector+"'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		filename string
		mode     string
		want     []string
	}{
		{"missing file", missing, "server", []string{missing}},
		{"invalid selector", invalid, "server", []string{invalid, "include", selector}},
		{"test mode skips config", missing, "test", []string{"Can't connect to MongoDB"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDetailConfigStartup$")
			cmd.Env = append(os.Environ(), helperEnv+"="+tt.mode, configEnv+"="+tt.filename)
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("startup did not exit: %v: %s", ctx.Err(), out)
			}
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 1 {
				t.Fatalf("startup error = %v, want exit status 1: %s", err, out)
			}
			for _, want := range tt.want {
				if !strings.Contains(string(out), want) {
					t.Errorf("startup output %q does not contain %q", out, want)
				}
			}
			if tt.mode == "test" && strings.Contains(string(out), tt.filename) {
				t.Errorf("--test unexpectedly read detail config: %s", out)
			}
		})
	}
}
