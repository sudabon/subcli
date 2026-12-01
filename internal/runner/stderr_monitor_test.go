package runner

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestStderrMonitorDetectsNoticeAcrossWritesAndOnFinish(t *testing.T) {
	const notice = "permission was auto-denied"
	for _, tc := range []struct {
		name       string
		writes     []string
		wantBefore int
		wantAfter  int
	}{
		{name: "split across writes", writes: []string{"permission was ", "auto-denied\n"}, wantBefore: 1, wantAfter: 1},
		{name: "overlap after 8KB", writes: []string{strings.Repeat("x", maxStderrInspectLine) + " permission was ", "auto-denied\n"}, wantBefore: 1, wantAfter: 1},
		{name: "no double count when notice sits in 8KB overlap before newline", writes: []string{strings.Repeat("x", maxStderrInspectLine) + notice, "\n"}, wantBefore: 1, wantAfter: 1},
		{name: "no double count when notice sits in 8KB overlap without newline", writes: []string{strings.Repeat("x", maxStderrInspectLine) + notice}, wantBefore: 1, wantAfter: 1},
		{name: "counts second line after matched 8KB line", writes: []string{strings.Repeat("x", maxStderrInspectLine) + notice, "\n" + notice + "\n"}, wantBefore: 2, wantAfter: 2},
		{name: "no final newline", writes: []string{"unrelated line\n", notice}, wantBefore: 0, wantAfter: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ring := NewRingBuffer(128)
			monitor := newStderrMonitor(ring, func(line string) bool { return strings.Contains(line, notice) }, nil)
			for _, chunk := range tc.writes {
				if n, err := monitor.Write([]byte(chunk)); err != nil || n != len(chunk) {
					t.Fatalf("Write = (%d, %v), want (%d, nil)", n, err, len(chunk))
				}
			}
			if got := monitor.SoftDenyCount(); got != tc.wantBefore {
				t.Errorf("count before Finish = %d, want %d", got, tc.wantBefore)
			}
			monitor.Finish()
			if got := monitor.SoftDenyCount(); got != tc.wantAfter {
				t.Errorf("count after Finish = %d, want %d", got, tc.wantAfter)
			}
			if !strings.HasSuffix(strings.TrimSpace(ring.String()), notice) {
				t.Errorf("ring buffer is missing the notice: %q", ring.String())
			}
		})
	}
}

func TestStderrMonitorCollectsUniqueBoundedActions(t *testing.T) {
	ring := NewRingBuffer(256)
	monitor := newStderrMonitor(
		ring,
		func(line string) bool { return strings.HasPrefix(line, "DENY:") },
		func(line string) string { return strings.TrimPrefix(line, "DENY:") },
	)

	var b strings.Builder
	b.WriteString("DENY:command\n")
	b.WriteString("DENY:write_file\n")
	b.WriteString("DENY:command\n")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&b, "DENY:action_%d\n", i)
	}
	if _, err := monitor.Write([]byte(b.String())); err != nil {
		t.Fatalf("Write error: %v", err)
	}
	monitor.Finish()

	if got := monitor.SoftDenyCount(); got != 15 {
		t.Errorf("SoftDenyCount = %d, want 15", got)
	}
	want := []string{"command", "write_file", "action_0", "action_1", "action_2", "action_3", "action_4", "action_5"}
	if got := monitor.SoftDenyActions(); !slices.Equal(got, want) {
		t.Errorf("SoftDenyActions = %q, want %q", got, want)
	}
}
