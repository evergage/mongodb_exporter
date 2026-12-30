package serverstatusv5

import (
	"bytes"
	"io/ioutil"
	"path/filepath"
	"sort"
	"testing"

	"github.com/prometheus/common/expfmt"
)

func renderFixtureMetrics(t *testing.T, role string) ([]byte, int) {
	t.Helper()
	families := gatherFixture(t, role)
	names := make([]string, 0, len(families))
	for name := range families {
		names = append(names, name)
	}
	sort.Strings(names)
	var output bytes.Buffer
	series := 0
	for _, name := range names {
		family := families[name]
		if _, err := expfmt.MetricFamilyToText(&output, family); err != nil {
			t.Fatal(err)
		}
		if name != "mongodb_server_status_decode_errors_total" {
			series += len(family.Metric)
		}
	}
	return output.Bytes(), series
}
func TestFixtureGoldenSamplesAndSeriesCeilings(t *testing.T) {
	contract := loadPolicyContract(t)
	for _, test := range []struct {
		role    string
		want    int
		ceiling int
	}{{"primary", 1670, contract.SeriesCeilings.Primary}, {"secondary", 1603, contract.SeriesCeilings.Secondary}} {
		t.Run(test.role, func(t *testing.T) {
			actual, series := renderFixtureMetrics(t, test.role)
			if series != test.want || series > test.ceiling {
				t.Fatalf("series=%d, MongoDB 5 fixture=%d, cross-version ceiling=%d", series, test.want, test.ceiling)
			}
			path := filepath.Join("testdata", "golden", test.role+".prom")
			expected, err := ioutil.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(expected, actual) {
				t.Fatalf("golden output differs for %s; review the semantic change before replacing %s", test.role, path)
			}
		})
	}
}
