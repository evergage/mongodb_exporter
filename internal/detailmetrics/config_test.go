package detailmetrics

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompileAndMatch(t *testing.T) {
	tests := []struct {
		name    string
		include []string
		exclude []string
		metric  string
		labels  map[string]string
		want    bool
	}{
		{name: "disabled", metric: "mongo_detail_commands_total"},
		{name: "exact name", include: []string{"mongo_detail_commands_total"}, metric: "mongo_detail_commands_total", want: true},
		{name: "exact is not prefix", include: []string{"mongo_detail_commands"}, metric: "mongo_detail_commands_total"},
		{name: "prefix includes its own name", include: []string{"mongo_detail_commands*"}, metric: "mongo_detail_commands", want: true},
		{name: "prefix includes longer name", include: []string{"mongo_detail_commands*"}, metric: "mongo_detail_commands_total", want: true},
		{name: "prefix does not match another family", include: []string{"mongo_detail_commands*"}, metric: "mongo_detail_connections"},
		{name: "match all", include: []string{"*"}, metric: "mongo_detail_connections", want: true},
		{name: "match all with labels", include: []string{`*{outcome="failed"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"outcome": "failed", "command": "find"}, want: true},
		{name: "match all still requires labels", include: []string{`*{outcome="failed"}`}, metric: "mongo_detail_connections"},
		{name: "prefix and subset of labels", include: []string{`mongo_detail_commands*{outcome="failed"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"outcome": "failed", "command": "find"}, want: true},
		{name: "case sensitive", include: []string{`mongo_detail_commands_total{command="find"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": "Find"}},
		{name: "empty value present", include: []string{`mongo_detail_commands_total{command=""}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": ""}, want: true},
		{name: "empty value absent", include: []string{`mongo_detail_commands_total{command=""}`}, metric: "mongo_detail_commands_total"},
		{name: "literal star in value", include: []string{`mongo_detail_commands_total{command="find*"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": "find*"}, want: true},
		{name: "star in value is not a wildcard", include: []string{`mongo_detail_commands_total{command="find*"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": "findMore"}},
		{name: "escape and unicode", include: []string{`mongo_detail_x{value="line\nquote\"slash\\雪"}`}, metric: "mongo_detail_x", labels: map[string]string{"value": "line\nquote\"slash\\雪"}, want: true},
		{name: "whitespace around tokens", include: []string{" \t mongo_detail_x  *  { label_1  =  \"value\" , _b = \"\" } \n"}, metric: "mongo_detail_xyz", labels: map[string]string{"label_1": "value", "_b": ""}, want: true},
		{name: "prometheus colon in family", include: []string{`:mongo:detail_9`}, metric: ":mongo:detail_9", want: true},
		{name: "overlapping includes", include: []string{"mongo_detail_commands*", `mongo_detail_commands_total{command="find"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": "find"}, want: true},
		{name: "exclude family wins", include: []string{"*"}, exclude: []string{"mongo_detail_connections*"}, metric: "mongo_detail_connections_total"},
		{name: "exclude label wins", include: []string{"*", `mongo_detail_commands_total{command="find"}`}, exclude: []string{`mongo_detail_commands_total{command="find",outcome="failed"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": "find", "outcome": "failed"}},
		{name: "exclude sibling only", include: []string{"*"}, exclude: []string{`mongo_detail_commands_total{command="find",outcome="failed"}`}, metric: "mongo_detail_commands_total", labels: map[string]string{"command": "find", "outcome": "total"}, want: true},
		{name: "missing exclude label is not empty", include: []string{"*"}, exclude: []string{`*{command=""}`}, metric: "mongo_detail_commands_total", want: true},
		{name: "exclude without include remains disabled", exclude: []string{"*"}, metric: "mongo_detail_commands_total"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := Compile(tt.include, tt.exclude)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if got := rules.Enabled(); got != (len(tt.include) != 0) {
				t.Errorf("Enabled() = %v", got)
			}
			if got := rules.Match(tt.metric, tt.labels); got != tt.want {
				t.Errorf("Match(%q, %v) = %v, want %v", tt.metric, tt.labels, got, tt.want)
			}
			if got := rules.MayMatch(tt.metric, tt.labels, ""); got != tt.want {
				t.Errorf("MayMatch with complete labels = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompileRejectsMalformedSelectors(t *testing.T) {
	invalid := []string{
		"", "   ", "9metric", "mongo.detail", "metrics.commands.find.total", "mongo/detail",
		"mongo*detail", "mongo**", "*mongo", "**", "mongo + 1", "rate(mongo[5m])",
		`mongo{}`, `mongo{ }`, `mongo{9label="x"}`, `mongo{a:b="x"}`, `mongo{a.b="x"}`,
		`mongo{a=x}`, `mongo{a='x'}`, `mongo{a=~"x"}`, `mongo{a!="x"}`,
		`mongo{a!~"x"}`, `mongo{a=="x"}`, `mongo{a="x",a="y"}`, `mongo{a="x",}`,
		`mongo{a="x" b="y"}`, `mongo{a="x"`, `mongo{a="x"} + 1`,
		`mongo{a="\t"}`, `mongo{a="\x41"}`, `mongo{a="\u0061"}`, `mongo{a="\q"}`,
		`mongo{a="unterminated}`, "mongo{a=\"raw\nnewline\"}", "mongo{a=\"invalid\xff\"}",
	}
	for _, input := range invalid {
		t.Run(input, func(t *testing.T) {
			for _, list := range []string{"include", "exclude"} {
				include, exclude := []string{"*"}, []string(nil)
				if list == "include" {
					include = append(include, input)
				} else {
					exclude = []string{"mongo_detail_valid", input}
				}
				_, err := Compile(include, exclude)
				if err == nil {
					t.Errorf("Compile accepted %q in %s", input, list)
					continue
				}
				if !strings.Contains(err.Error(), "detail."+list+" entry 2") {
					t.Errorf("Compile error lacks list and entry: %v", err)
				}
			}
		})
	}
}

func TestMayMatchDeferredLabel(t *testing.T) {
	tests := []struct {
		name     string
		include  []string
		exclude  []string
		fixed    map[string]string
		deferred string
		want     bool
	}{
		{name: "disabled", deferred: "state"},
		{name: "deferred can match", include: []string{`mongo_detail_x{state="running"}`}, deferred: "state", want: true},
		{name: "wrong deferred label is absent", include: []string{`mongo_detail_x{state="running"}`}, deferred: "method"},
		{name: "missing label is not empty", include: []string{`mongo_detail_x{state=""}`}},
		{name: "deferred can be empty", include: []string{`mongo_detail_x{state=""}`}, deferred: "state", want: true},
		{name: "fixed empty label is present", include: []string{`mongo_detail_x{state=""}`}, fixed: map[string]string{"state": ""}, want: true},
		{name: "fixed label overrides deferred", include: []string{`mongo_detail_x{state="running"}`}, fixed: map[string]string{"state": "down"}, deferred: "state"},
		{name: "another required label is absent", include: []string{`mongo_detail_x{state="running",method="find"}`}, deferred: "state"},
		{name: "fixed and deferred labels", include: []string{`mongo_detail_x{state="running",method="find"}`}, fixed: map[string]string{"method": "find"}, deferred: "state", want: true},
		{name: "definite exclusion", include: []string{"*"}, exclude: []string{`mongo_detail_x{method="find"}`}, fixed: map[string]string{"method": "find"}, deferred: "state"},
		{name: "exclusion requiring missing label cannot match", include: []string{"*"}, exclude: []string{`mongo_detail_x{method="find"}`}, deferred: "state", want: true},
		{name: "deferred exclusion might not match", include: []string{"*"}, exclude: []string{`mongo_detail_x{state="running"}`}, deferred: "state", want: true},
		{name: "same deferred value excluded", include: []string{`mongo_detail_x{state="running"}`}, exclude: []string{`mongo_detail_x{state="running"}`}, deferred: "state"},
		{name: "empty deferred value excluded", include: []string{`mongo_detail_x{state=""}`}, exclude: []string{`mongo_detail_x{state=""}`}, deferred: "state"},
		{name: "different deferred value remains possible", include: []string{`mongo_detail_x{state="running"}`}, exclude: []string{`mongo_detail_x{state="down"}`}, deferred: "state", want: true},
		{name: "one deferred alternative remains", include: []string{`mongo_detail_x{state="running"}`, `mongo_detail_x{state="down"}`}, exclude: []string{`mongo_detail_x{state="running"}`}, deferred: "state", want: true},
		{name: "all deferred alternatives excluded", include: []string{`mongo_detail_x{state="running"}`, `mongo_detail_x{state="down"}`}, exclude: []string{`mongo_detail_x{state="down"}`, `mongo_detail_x{state="running"}`}, deferred: "state"},
		{name: "different fixed label prevents exclusion", include: []string{`mongo_detail_x{state="running"}`}, exclude: []string{`mongo_detail_x{state="running",method="find"}`}, fixed: map[string]string{"method": "other"}, deferred: "state", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := Compile(tt.include, tt.exclude)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if got := rules.MayMatch("mongo_detail_x", tt.fixed, tt.deferred); got != tt.want {
				t.Errorf("MayMatch(%v, %q) = %v, want %v", tt.fixed, tt.deferred, got, tt.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	var dir string
	for i := 0; ; i++ {
		dir = filepath.Join(os.TempDir(), fmt.Sprintf("detail-config-test-%d-%d", os.Getpid(), i))
		err := os.Mkdir(dir, 0700)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			t.Fatal(err)
		}
	}
	defer os.RemoveAll(dir)

	tests := []struct {
		name    string
		yaml    string
		enabled bool
		match   bool
		error   []string
	}{
		{name: "empty mapping", yaml: "{}\n"},
		{name: "no lists", yaml: "detail: {}\n"},
		{name: "empty includes", yaml: "detail: {include: []}\n"},
		{name: "only excludes", yaml: "detail: {exclude: ['*']}\n"},
		{name: "wildcard", yaml: "detail: {include: ['*']}\n", enabled: true, match: true},
		{name: "labeled include", yaml: "detail:\n  include:\n    - 'mongo_detail_commands_total{command=\"find\"}'\n", enabled: true, match: true},
		{name: "excluded label", yaml: "detail:\n  include: ['*']\n  exclude: ['mongo_detail_commands_total{command=\"find\"}']\n", enabled: true},
		{name: "alias list", yaml: "detail:\n  include: &rules ['mongo_detail_commands_total']\n  exclude: *rules\n", enabled: true},
		{name: "explicit string tag", yaml: "detail: {include: [!!str true]}\n", enabled: true},
		{name: "comments after document", yaml: "detail: {include: ['*']}\n...\n# comment\n", enabled: true, match: true},
		{name: "empty file", error: []string{"document"}},
		{name: "root null", yaml: "null\n", error: []string{"mapping"}},
		{name: "root sequence", yaml: "[]\n", error: []string{"unmarshal"}},
		{name: "root scalar", yaml: "value\n", error: []string{"unmarshal"}},
		{name: "root unknown", yaml: "other: {}\n", error: []string{"unknown", "other"}},
		{name: "root number key", yaml: "1: {}\n", error: []string{"string key"}},
		{name: "root binary key", yaml: "!!binary ZGV0YWls: {}\n", error: []string{"string key"}},
		{name: "duplicate detail", yaml: "detail: {}\ndetail: {}\n", error: []string{"already set"}},
		{name: "detail null", yaml: "detail: null\n", error: []string{"detail", "mapping"}},
		{name: "detail scalar", yaml: "detail: value\n", error: []string{"detail", "mapping"}},
		{name: "detail sequence", yaml: "detail: []\n", error: []string{"detail", "mapping"}},
		{name: "unknown list", yaml: "detail: {includes: []}\n", error: []string{"unknown", "includes"}},
		{name: "detail number key", yaml: "detail: {1: []}\n", error: []string{"string keys"}},
		{name: "duplicate include", yaml: "detail:\n  include: []\n  include: ['*']\n", error: []string{"already set"}},
		{name: "duplicate exclude", yaml: "detail:\n  exclude: []\n  exclude: []\n", error: []string{"already set"}},
		{name: "list null", yaml: "detail: {include: null}\n", error: []string{"detail.include", "list"}},
		{name: "list bool", yaml: "detail: {exclude: true}\n", error: []string{"detail.exclude", "list"}},
		{name: "list scalar", yaml: "detail: {include: mongo_detail_x}\n", error: []string{"detail.include", "list"}},
		{name: "list map", yaml: "detail: {include: {value: mongo_detail_x}}\n", error: []string{"detail.include", "list"}},
		{name: "null entry", yaml: "detail: {include: ['*', null]}\n", error: []string{"detail.include", "entry 2", "string"}},
		{name: "implicit null entry", yaml: "detail:\n  include:\n    -\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "boolean entry", yaml: "detail: {include: [true]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "yaml boolean entry", yaml: "detail: {exclude: [yes]}\n", error: []string{"detail.exclude", "entry 1", "string"}},
		{name: "integer entry", yaml: "detail: {include: [1]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "float entry", yaml: "detail: {include: [1.5]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "sequence entry", yaml: "detail: {include: [[]]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "map entry", yaml: "detail: {include: [{}]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "binary entry", yaml: "detail: {include: [!!binary bW9uZ29fZGV0YWlsX3g=]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "timestamp entry", yaml: "detail: {include: [!!timestamp 2026-12-07]}\n", error: []string{"detail.include", "entry 1", "string"}},
		{name: "invalid include selector", yaml: "detail: {include: ['*', 'mongo_detail_x{a=~\"x\"}']}\n", error: []string{"detail.include", "entry 2", "mongo_detail_x"}},
		{name: "invalid exclude without includes", yaml: "detail: {exclude: ['mongo.detail']}\n", error: []string{"detail.exclude", "entry 1", "mongo.detail"}},
		{name: "malformed yaml", yaml: "detail: [\n", error: []string{"yaml"}},
		{name: "second document", yaml: "detail: {include: ['*']}\n---\ndetail: {}\n", error: []string{"single YAML document"}},
		{name: "empty second document", yaml: "detail: {}\n---\n", error: []string{"single YAML document"}},
		{name: "malformed second document", yaml: "detail: {}\n---\n[\n", error: []string{"trailing YAML document"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tt.name, " ", "_")+".yaml")
			file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.WriteString(tt.yaml); err != nil {
				file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			rules, err := Load(path)
			if len(tt.error) != 0 {
				if err == nil {
					t.Fatalf("Load accepted invalid YAML: %s", tt.yaml)
				}
				for _, part := range append([]string{path}, tt.error...) {
					if !strings.Contains(err.Error(), part) {
						t.Errorf("Load error %q does not contain %q", err, part)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := rules.Enabled(); got != tt.enabled {
				t.Errorf("Enabled() = %v, want %v", got, tt.enabled)
			}
			if got := rules.Match("mongo_detail_commands_total", map[string]string{"command": "find"}); got != tt.match {
				t.Errorf("Match() = %v, want %v", got, tt.match)
			}
		})
	}

	rules, err := Load("")
	if err != nil || rules.Enabled() {
		t.Errorf("Load(empty path) = %v, %v, want disabled rules", rules, err)
	}
	missing := filepath.Join(dir, "does-not-exist.yaml")
	if _, err := Load(missing); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("Load(missing file) error = %v, want path", err)
	}
}
