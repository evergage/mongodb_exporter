package serverstatusv5

import (
	"testing"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func TestWiredTigerPinnedMilliseconds(t *testing.T) {
	const second int64 = 1 << 32
	const prefix = "mongodb_server_status_wired_tiger_transaction_transaction_"
	for _, tc := range []struct {
		name    string
		delta   int64
		running int
		want    float64
	}{
		{"five minute window", 300 * second, 1, 300000},
		{"increment borrow", 300*second - 91, 1, 300000},
		{"increment advance", 300*second + 91, 1, 300000},
		{"same second", 123, 1, 0},
		{"no checkpoint", 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkpoint := tc.delta
			if tc.running == 0 {
				checkpoint = 1798653869*second + 18 // durable timestamp minus an unset checkpoint
			}
			families := gatherRaw(t, bson.M{"wiredTiger": bson.M{"transaction": bson.M{
				"transaction checkpoint currently running":                                   tc.running,
				"transaction range of timestamps currently pinned":                           tc.delta,
				"transaction range of timestamps pinned by a checkpoint":                     checkpoint,
				"transaction range of timestamps pinned by the oldest timestamp":             tc.delta,
				"transaction range of timestamps pinned by the oldest active read timestamp": tc.delta,
				"transaction read timestamp of the oldest active reader":                     1798653869*second + 999,
			}}})
			for _, suffix := range []string{"currently_pinned", "pinned_by_a_checkpoint", "pinned_by_the_oldest_timestamp", "pinned_by_the_oldest_active_read_timestamp"} {
				name := prefix + "range_of_timestamps_" + suffix + "_milliseconds"
				g := requiredScopedMetric(t, families, name, nil).GetGauge()
				if g == nil || g.GetValue() != tc.want {
					t.Errorf("%s = %v, want gauge %v", name, g, tc.want)
				}
			}
			reader := requiredScopedMetric(t, families, prefix+"read_timestamp_of_the_oldest_active_reader_milliseconds", nil)
			if got := reader.GetGauge().GetValue(); got != 1798653869000 {
				t.Errorf("reader timestamp = %v", got)
			}
		})
	}
}

func TestDetailTimeUnits(t *testing.T) {
	families := gatherRaw(t, bson.M{
		"operationTime":             primitive.Timestamp{T: 1700000000, I: 98765},
		"logicalSessionRecordCache": bson.M{"lastSessionsCollectionJobTimestamp": primitive.DateTime(1700000000123)},
		"wiredTiger": bson.M{
			"snapshot-window-settings": bson.M{
				"min pinned timestamp":                              primitive.Timestamp{T: 0xffffffff, I: 0xffffffff},
				"current available snapshot window size in seconds": 300,
			},
			"transaction": bson.M{
				"transaction checkpoint most recent time (msecs)":            37,
				"transaction checkpoint history store file duration (usecs)": 1250,
			},
		},
		"tcmalloc":           bson.M{"tcmalloc": bson.M{"spinlock_total_delay_ns": 2500000}},
		"flowControl":        bson.M{"timeAcquiringMicros": 375},
		"shardingStatistics": bson.M{"resharding": bson.M{"opcounters": bson.M{"update": 7}}},
	})
	for name, want := range map[string]float64{
		"operation_time_milliseconds": 1700000000000,
		"operation_time_increment":    98765,
		"logical_session_record_cache_last_sessions_collection_job_timestamp_milliseconds":         1700000000123,
		"wired_tiger_snapshot_window_settings_min_pinned_timestamp_milliseconds":                   0,
		"wired_tiger_snapshot_window_settings_min_pinned_timestamp_increment":                      0,
		"wired_tiger_snapshot_window_settings_current_available_snapshot_window_size_milliseconds": 300000,
		"wired_tiger_transaction_transaction_checkpoint_most_recent_time_milliseconds":             37,
		"wired_tiger_transaction_transaction_checkpoint_history_store_file_duration_milliseconds":  1.25,
	} {
		g := requiredScopedMetric(t, families, "mongodb_server_status_"+name, nil).GetGauge()
		if g == nil || g.GetValue() != want {
			t.Errorf("%s = %v, want gauge %v", name, g, want)
		}
	}
	for name, want := range map[string]float64{
		"flow_control_time_acquiring_milliseconds_total":         0.375,
		"tcmalloc_tcmalloc_spinlock_delay_milliseconds_total":    2.5,
		"sharding_statistics_resharding_opcounters_update_total": 7,
	} {
		counter := requiredScopedMetric(t, families, "mongodb_server_status_"+name, nil).GetCounter()
		if counter == nil || counter.GetValue() != want {
			t.Errorf("%s = %v, want counter %v", name, counter, want)
		}
	}
}
