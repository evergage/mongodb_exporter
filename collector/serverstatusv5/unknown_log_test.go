package serverstatusv5

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestUnknownPathLogDeduplicatesAndEscapes(t *testing.T) {
	var l unknownPathLog
	root := []string{"wiredTiger", "a.b"}
	l.record("family\nname", root, "leaf\x00quote\"\n")
	l.record("family\nname", root, "leaf\x00quote\"\n")
	if len(l.seen) != 1 || len(l.lines) != 1 {
		t.Fatalf("expected one path and line, got %d and %d", len(l.seen), len(l.lines))
	}
	want := `family="family\nname" path="wiredTiger"."a.b"."leaf"."quote\"\n"`
	if l.lines[0] != want {
		t.Fatalf("got %q, want %q", l.lines[0], want)
	}
	l.flush()
	l.record("family\nname", root, "leaf\x00quote\"\n")
	if len(l.lines) != 0 {
		t.Fatal("a previously logged path was queued again")
	}
}

func TestUnknownPathLogConcurrentScrapes(t *testing.T) {
	var l unknownPathLog
	var wg sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for repeat := 0; repeat < 10; repeat++ {
				for i := 0; i < 122; i++ {
					l.record("family", []string{"root"}, fmt.Sprintf("field%d", i))
				}
				l.flush()
			}
		}()
	}
	wg.Wait()
	l.flush()
	if len(l.seen) != 122 || l.suppressed || len(l.lines) != 0 {
		t.Fatalf("unexpected state: %d paths, suppressed=%t, %d pending lines", len(l.seen), l.suppressed, len(l.lines))
	}
}

func TestUnknownPathLogLimits(t *testing.T) {
	t.Run("ordinary burst", func(t *testing.T) {
		var l unknownPathLog
		for i := 0; i < 122; i++ {
			l.record("family", []string{"root"}, fmt.Sprintf("field%d", i))
		}
		if len(l.seen) != 122 || len(l.lines) > unknownLineLimit || l.suppressed {
			t.Fatalf("unexpected burst: %d paths, %d lines, suppressed=%t", len(l.seen), len(l.lines), l.suppressed)
		}
		for _, line := range l.lines {
			if len(line) > unknownLineBytes {
				t.Fatalf("line contains %d bytes", len(line))
			}
		}
	})
	t.Run("lifetime cap", func(t *testing.T) {
		var l unknownPathLog
		for i := 0; i < unknownPathLimit; i++ {
			l.record("family", nil, fmt.Sprintf("field%d", i))
			if i%50 == 49 {
				l.flush()
			}
		}
		l.record("family", nil, "overflow")
		if len(l.seen) != unknownPathLimit || !l.notice {
			t.Fatalf("cap not enforced: %d paths, notice=%t", len(l.seen), l.notice)
		}
		l.flush()
		l.record("family", nil, "overflow again")
		if l.notice || len(l.seen) != unknownPathLimit {
			t.Fatal("cap notice repeated or overflow was retained")
		}
	})
	t.Run("oversized and pending limit", func(t *testing.T) {
		var l unknownPathLog
		l.record("family", nil, strings.Repeat("x", unknownPathBytes+1))
		if len(l.seen) != 0 || !l.notice {
			t.Fatal("oversized path was retained or not reported")
		}
		l.flush()
		for i := 0; i < 100; i++ {
			l.record("family", nil, fmt.Sprintf("%03d%s", i, strings.Repeat("x", 900)))
		}
		if len(l.lines) > unknownLineLimit || len(l.seen) >= 100 || l.notice {
			t.Fatalf("pending cap failed: %d lines, %d paths, notice=%t", len(l.lines), len(l.seen), l.notice)
		}
		for _, line := range l.lines {
			if len(line) > unknownLineBytes {
				t.Fatalf("line contains %d bytes", len(line))
			}
		}
	})
	t.Run("repeated flood", func(t *testing.T) {
		var l unknownPathLog
		for scrape := 0; scrape < 4; scrape++ {
			for i := 0; i < 10000; i++ {
				l.record("commands", []string{"metrics", "commands"}, fmt.Sprintf("cmd%d\x00total", i))
			}
			if scrape == 0 {
				if len(l.lines) == 0 || len(l.lines) > unknownLineLimit || !l.notice {
					t.Fatal("first burst did not respect the log budget")
				}
			} else if len(l.lines) != 0 || l.notice {
				t.Fatal("repeated flood queued more warnings")
			}
			l.flush()
		}
	})
}
