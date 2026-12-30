package serverstatusv5

import (
	"strconv"
	"strings"
	"sync"

	"github.com/prometheus/common/log"
)

const (
	unknownPathLimit = 256
	unknownPathBytes = 1024
	unknownLineBytes = 4000
	unknownLineLimit = 8
)

type unknownPath struct {
	family string
	path   string
}

type unknownPathLog struct {
	mu         sync.Mutex
	seen       map[unknownPath]struct{}
	lines      []string
	suppressed bool
	oversized  bool
	notice     bool
}

// record queues each full field path once, without its value.
func (l *unknownPathLog) record(family string, root []string, path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.suppressed {
		return
	}
	// Check the raw key before formatting: a server repeats its inventory every scrape.
	key := unknownPath{family, path}
	if len(path) > unknownPathBytes {
		if !l.oversized {
			l.notice = true
			l.oversized = true
		}
		return
	}
	if _, ok := l.seen[key]; ok {
		return
	}
	if len(l.seen) == unknownPathLimit {
		l.suppress()
		return
	}

	var b strings.Builder
	b.WriteString("family=")
	b.WriteString(strconv.Quote(family))
	b.WriteString(" path=")
	for _, segment := range root {
		b.WriteString(strconv.Quote(segment))
		b.WriteByte('.')
	}
	for i, segment := range strings.Split(path, "\x00") {
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(strconv.Quote(segment))
	}
	entry := b.String()
	last := len(l.lines) - 1
	if last >= 0 && len(l.lines[last])+2+len(entry) <= unknownLineBytes {
		l.lines[last] += "; " + entry
	} else if len(l.lines) < unknownLineLimit && len(entry) <= unknownLineBytes {
		l.lines = append(l.lines, entry)
	} else {
		l.suppress()
		return
	}
	if l.seen == nil {
		l.seen = make(map[unknownPath]struct{})
	}
	l.seen[key] = struct{}{}
}

// suppress is called with mu held.
func (l *unknownPathLog) suppress() {
	l.suppressed = true
	if !l.oversized {
		l.notice = true
	}
}

func (l *unknownPathLog) flush() {
	l.mu.Lock()
	lines, notice := l.lines, l.notice
	l.lines, l.notice = nil, false
	l.mu.Unlock()
	for _, line := range lines {
		log.Warnf("Unknown serverStatus fields: %s", line)
	}
	if notice {
		log.Warnf("Unknown serverStatus field logging limit reached; oversized or additional paths may be suppressed")
	}
}
