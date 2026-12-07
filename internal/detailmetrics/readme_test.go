package detailmetrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestREADMEExample(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	section := strings.SplitN(string(readme), "#### Configuring detail selectors\n", 2)
	if len(section) != 2 {
		t.Fatal("README detail selector section not found")
	}
	fence := strings.SplitN(section[1], "```yaml\n", 2)
	if len(fence) != 2 {
		t.Fatal("README detail YAML example not found")
	}
	example := strings.SplitN(fence[1], "\n```", 2)
	if len(example) != 2 {
		t.Fatal("README detail YAML example is not closed")
	}
	path := filepath.Join(t.TempDir(), "detail.yml")
	if err := os.WriteFile(path, []byte(example[0]+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rules, err := Load(path)
	if err != nil {
		t.Fatalf("load README example: %v", err)
	}
	if !rules.Enabled() {
		t.Fatal("README example must enable detail")
	}
	for _, test := range []struct {
		name   string
		labels map[string]string
		want   bool
	}{
		{"mongo_detail_connections_exhaust_is_master", nil, true},
		{"mongo_detail_connections_exhaust_hello", nil, false},
		{"mongo_detail_commands_total", map[string]string{"command": "find", "outcome": "total"}, true},
		{"mongo_detail_commands_total", map[string]string{"command": "find", "outcome": "failed"}, false},
		{"mongo_detail_commands_total", map[string]string{"command": "insert", "outcome": "total"}, false},
		{"mongo_detail_commands_total", nil, false},
		{"mongo_detail_asserts_tripwire_total", nil, false},
		{"mongodb_server_status_connections_exhaust_is_master", nil, false},
	} {
		if got := rules.Match(test.name, test.labels); got != test.want {
			t.Errorf("README example Match(%q, %v) = %t, want %t", test.name, test.labels, got, test.want)
		}
	}
}
