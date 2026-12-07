package detailmetrics

import (
	"fmt"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

const (
	Prefix         = "mongo_detail_"
	internalPrefix = "mongodb_server_status_"
)

func internalName(name string) bool {
	return len(name) > len(internalPrefix) && strings.HasPrefix(name, internalPrefix)
}

// PublicName maps an internal server-status family name to its detail name.
func PublicName(internal string) (string, bool) {
	if !internalName(internal) {
		return "", false
	}
	return Prefix + internal[len(internalPrefix):], true
}

// DetailGatherer rewrites request-local families after validating them all.
func DetailGatherer(gatherer prometheus.Gatherer) prometheus.Gatherer {
	return prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		families, err := gatherer.Gather()
		for _, family := range families {
			if !internalName(family.GetName()) {
				return nil, namespaceError("detail", family.GetName(), err)
			}
		}
		for _, family := range families {
			name, _ := PublicName(family.GetName())
			family.Name = &name
		}
		return families, err
	})
}

// FastGatherer rejects any family that can emit reserved detail sample names.
func FastGatherer(gatherer prometheus.Gatherer) prometheus.Gatherer {
	return prometheus.GathererFunc(func() ([]*dto.MetricFamily, error) {
		families, err := gatherer.Gather()
		for _, family := range families {
			name := family.GetName()
			if strings.HasPrefix(name, Prefix) ||
				(name == strings.TrimSuffix(Prefix, "_") &&
					(family.GetType() == dto.MetricType_HISTOGRAM || family.GetType() == dto.MetricType_SUMMARY)) {
				return nil, namespaceError("fast", name, err)
			}
		}
		return families, err
	})
}

func namespaceError(route, name string, gatherErr error) error {
	if gatherErr != nil {
		return fmt.Errorf("%s metric family %q violates its namespace: %w", route, name, gatherErr)
	}
	return fmt.Errorf("%s metric family %q violates its namespace", route, name)
}
