package serverstatusv5

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestDetailBlockCacheAcrossVersions(t *testing.T) {
	const family = "mongodb_server_status_wired_tiger_block_manager_block_cache_lookups_total"
	rules := selectionRules(t, []string{"mongo_detail_wired_tiger_block_manager_block_cache_lookups_total"}, nil)
	legacy := bson.M{"block cache lookups": 17}
	current := bson.M{"lookups": 29, "unreviewed": 42}
	for _, tc := range []struct {
		name string
		wt   bson.M
		want float64
	}{
		{"MongoDB 5", bson.M{"block-manager": legacy}, 17},
		{"MongoDB 6", bson.M{"block-cache": current}, 29},
		{"both locations", bson.M{"block-manager": legacy, "block-cache": current}, 17},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := selectionRaw(t, bson.M{"wiredTiger": tc.wt})
			families := gatherScopedModule(t, NewDetailed(rules), raw)
			metrics := families[family].GetMetric()
			if len(families) != 1 || len(metrics) != 1 || metrics[0].GetCounter().GetValue() != tc.want {
				t.Fatalf("got %v, want one block-cache lookup counter with value %v", families, tc.want)
			}
		})
	}
}
