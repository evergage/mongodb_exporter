package detailmetrics

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v2"
)

type labelEquality struct {
	name  string
	value string
}

type selector struct {
	name   string
	prefix bool
	labels []labelEquality
}

// Rules is an immutable set of detail selectors. Its zero value is disabled.
type Rules struct {
	include []selector
	exclude []selector
}

// Load reads and compiles one detail configuration document. An empty path disables detail.
func Load(path string) (Rules, error) {
	if path == "" {
		return Rules{}, nil
	}

	file, err := os.Open(path)
	if err != nil {
		return Rules{}, fmt.Errorf("%s: %w", path, err)
	}
	defer file.Close()

	decoder := yaml.NewDecoder(file)
	decoder.SetStrict(true)
	var document map[yamlString]yamlDetail
	if err := decoder.Decode(&document); err != nil {
		if err == io.EOF {
			return Rules{}, fmt.Errorf("%s: expected one YAML document", path)
		}
		return Rules{}, fmt.Errorf("%s: %w", path, err)
	}
	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return Rules{}, fmt.Errorf("%s: invalid trailing YAML document: %w", path, err)
		}
		return Rules{}, fmt.Errorf("%s: expected a single YAML document", path)
	}
	if document == nil {
		return Rules{}, fmt.Errorf("%s: expected a mapping", path)
	}

	var include, exclude []string
	for key, detail := range document {
		if !key.valid {
			return Rules{}, fmt.Errorf("%s: expected a string key", path)
		}
		if key.value != "detail" {
			return Rules{}, fmt.Errorf("%s: unknown key %q", path, key.value)
		}
		if !detail.valid {
			return Rules{}, fmt.Errorf("%s: detail must be a mapping", path)
		}
		for listName, list := range detail.fields {
			if !listName.valid {
				return Rules{}, fmt.Errorf("%s: detail requires string keys", path)
			}
			if listName.value != "include" && listName.value != "exclude" {
				return Rules{}, fmt.Errorf("%s: unknown key detail.%s", path, listName.value)
			}
			if !list.valid {
				return Rules{}, fmt.Errorf("%s: detail.%s must be a list of strings", path, listName.value)
			}
			values := make([]string, 0, len(list.values))
			for i, entry := range list.values {
				if !entry.valid {
					return Rules{}, fmt.Errorf("%s: detail.%s entry %d must be a string", path, listName.value, i+1)
				}
				values = append(values, entry.value)
			}
			if listName.value == "include" {
				include = values
			} else {
				exclude = values
			}
		}
	}

	rules, err := Compile(include, exclude)
	if err != nil {
		return Rules{}, fmt.Errorf("%s: %w", path, err)
	}
	return rules, nil
}

// yamlString checks the YAML tag as well as the decoded Go type.
type yamlString struct {
	value string
	valid bool
}

func (s *yamlString) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var value interface{}
	if err := unmarshal(&value); err != nil {
		return err
	}
	text, ok := value.(string)
	if !ok {
		return nil
	}

	// yaml.v2 also decodes binary and timestamp scalars into strings, but its type error retains the YAML tag.
	var probe struct{}
	err := unmarshal(&probe)
	if typeErr, ok := err.(*yaml.TypeError); ok && len(typeErr.Errors) == 1 &&
		strings.Contains(typeErr.Errors[0], ": cannot unmarshal !!str ") {
		s.value = text
		s.valid = true
	}
	return nil
}

type yamlDetail struct {
	fields map[yamlString]yamlList
	valid  bool
}

func (d *yamlDetail) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var value interface{}
	if err := unmarshal(&value); err != nil {
		return err
	}
	if _, ok := value.(map[interface{}]interface{}); !ok {
		return nil
	}
	if err := unmarshal(&d.fields); err != nil {
		return err
	}
	d.valid = true
	return nil
}

type yamlList struct {
	values []yamlString
	valid  bool
}

func (l *yamlList) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var value interface{}
	if err := unmarshal(&value); err != nil {
		return err
	}
	if _, ok := value.([]interface{}); !ok {
		return nil
	}
	if err := unmarshal(&l.values); err != nil {
		return err
	}
	l.valid = true
	return nil
}

// Compile validates and compiles detail include and exclude selectors.
func Compile(include, exclude []string) (Rules, error) {
	includes, err := compileList("include", include)
	if err != nil {
		return Rules{}, err
	}
	excludes, err := compileList("exclude", exclude)
	if err != nil {
		return Rules{}, err
	}
	return Rules{include: includes, exclude: excludes}, nil
}

func compileList(name string, entries []string) ([]selector, error) {
	var result []selector
	for i, entry := range entries {
		parsed, err := parseSelector(entry)
		if err != nil {
			return nil, fmt.Errorf("detail.%s entry %d (%q): %w", name, i+1, entry, err)
		}
		result = append(result, parsed)
	}
	return result, nil
}

// Enabled reports whether there is at least one include selector.
func (r Rules) Enabled() bool {
	return len(r.include) != 0
}

// Match reports whether a complete series identity is included and not excluded.
func (r Rules) Match(publicName string, labels map[string]string) bool {
	included := false
	for _, rule := range r.include {
		if rule.matches(publicName, labels) {
			included = true
			break
		}
	}
	if !included {
		return false
	}
	for _, rule := range r.exclude {
		if rule.matches(publicName, labels) {
			return false
		}
	}
	return true
}

// MayMatch reports whether some value of deferredLabel could make this candidate match.
// A missing label other than deferredLabel is known to be absent; an empty deferredLabel means the identity is complete.
func (r Rules) MayMatch(publicName string, fixedLabels map[string]string, deferredLabel string) bool {
	for _, include := range r.include {
		possible, value, constrained := include.possible(publicName, fixedLabels, deferredLabel)
		if !possible {
			continue
		}
		excluded := false
		for _, exclude := range r.exclude {
			excludePossible, excludeValue, excludeConstrained := exclude.possible(publicName, fixedLabels, deferredLabel)
			if excludePossible && (!excludeConstrained || (constrained && value == excludeValue)) {
				excluded = true
				break
			}
		}
		if !excluded {
			return true
		}
	}
	return false
}

func (s selector) matches(name string, labels map[string]string) bool {
	possible, _, _ := s.possible(name, labels, "")
	return possible
}

func (s selector) possible(name string, fixed map[string]string, deferred string) (bool, string, bool) {
	if s.prefix {
		if !strings.HasPrefix(name, s.name) {
			return false, "", false
		}
	} else if name != s.name {
		return false, "", false
	}

	var deferredValue string
	constrained := false
	for _, label := range s.labels {
		if value, present := fixed[label.name]; present {
			if value != label.value {
				return false, "", false
			}
		} else if deferred != "" && label.name == deferred {
			deferredValue = label.value
			constrained = true
		} else {
			return false, "", false
		}
	}
	return true, deferredValue, constrained
}

type selectorParser struct {
	text string
	pos  int
}

func parseSelector(text string) (selector, error) {
	p := selectorParser{text: text}
	p.space()
	var result selector
	if p.take('*') {
		result.prefix = true
	} else {
		start := p.pos
		if p.pos == len(p.text) || !metricFirst(p.text[p.pos]) {
			return selector{}, fmt.Errorf("expected a metric name or *")
		}
		p.pos++
		for p.pos < len(p.text) && metricNext(p.text[p.pos]) {
			p.pos++
		}
		result.name = p.text[start:p.pos]
		p.space()
		result.prefix = p.take('*')
	}
	p.space()
	if p.pos == len(p.text) {
		return result, nil
	}
	if !p.take('{') {
		return selector{}, fmt.Errorf("unexpected input at byte %d", p.pos+1)
	}
	p.space()
	for {
		start := p.pos
		if p.pos == len(p.text) || !labelFirst(p.text[p.pos]) {
			return selector{}, fmt.Errorf("expected a label name at byte %d", p.pos+1)
		}
		p.pos++
		for p.pos < len(p.text) && labelNext(p.text[p.pos]) {
			p.pos++
		}
		name := p.text[start:p.pos]
		for _, label := range result.labels {
			if label.name == name {
				return selector{}, fmt.Errorf("duplicate label %q", name)
			}
		}
		p.space()
		if !p.take('=') {
			return selector{}, fmt.Errorf("expected = after label %q", name)
		}
		p.space()
		value, err := p.quotedValue()
		if err != nil {
			return selector{}, fmt.Errorf("label %q: %w", name, err)
		}
		result.labels = append(result.labels, labelEquality{name: name, value: value})
		p.space()
		if p.take('}') {
			break
		}
		if !p.take(',') {
			return selector{}, fmt.Errorf("expected , or } at byte %d", p.pos+1)
		}
		p.space()
	}
	p.space()
	if p.pos != len(p.text) {
		return selector{}, fmt.Errorf("unexpected input at byte %d", p.pos+1)
	}
	return result, nil
}

func (p *selectorParser) quotedValue() (string, error) {
	if !p.take('"') {
		return "", fmt.Errorf("expected a quoted value")
	}
	start := p.pos
	var value strings.Builder
	escaped := false
	for p.pos < len(p.text) {
		switch p.text[p.pos] {
		case '"':
			text := p.text[start:p.pos]
			p.pos++
			if escaped {
				value.WriteString(text)
				text = value.String()
			}
			if !utf8.ValidString(text) {
				return "", fmt.Errorf("value is not valid UTF-8")
			}
			return text, nil
		case '\n', '\r':
			return "", fmt.Errorf("unescaped newline in value")
		case '\\':
			escaped = true
			value.WriteString(p.text[start:p.pos])
			p.pos++
			if p.pos == len(p.text) {
				return "", fmt.Errorf("unterminated escape")
			}
			switch p.text[p.pos] {
			case 'n':
				value.WriteByte('\n')
			case '"', '\\':
				value.WriteByte(p.text[p.pos])
			default:
				return "", fmt.Errorf("unsupported escape \\%c", p.text[p.pos])
			}
			p.pos++
			start = p.pos
		default:
			p.pos++
		}
	}
	return "", fmt.Errorf("unterminated quoted value")
}

func (p *selectorParser) take(c byte) bool {
	if p.pos < len(p.text) && p.text[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *selectorParser) space() {
	for p.pos < len(p.text) {
		r, size := utf8.DecodeRuneInString(p.text[p.pos:])
		if !unicode.IsSpace(r) {
			break
		}
		p.pos += size
	}
}

func labelFirst(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func labelNext(c byte) bool {
	return labelFirst(c) || c >= '0' && c <= '9'
}

func metricFirst(c byte) bool {
	return c == ':' || labelFirst(c)
}

func metricNext(c byte) bool {
	return c == ':' || labelNext(c)
}
