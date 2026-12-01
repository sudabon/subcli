package runner

import (
	"strings"
	"testing"
)

func TestStderrMonitorDetectsNoticeAcrossWritesAndOnFinish(t *testing.T) {
	const notice = "permission was auto-denied"
	for _, tc := range []struct {
		name       string
		writes     []string
		wantBefore int
	}{
		{name: "split across writes", writes: []string{"permission was ", "auto-denied\n"}, wantBefore: 1},
		{name: "overlap after 8KB", writes: []string{strings.Repeat("x", maxStderrInspectLine) + " permission was ", "auto-denied\n"}, wantBefore: 1},
		{name: "no final newline", writes: []string{"unrelated line\n", notice}, wantBefore: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ring := NewRingBuffer(128)
			monitor := newStderrMonitor(ring, func(line string) bool { return strings.Contains(line, notice) })
			for _, chunk := range tc.writes {
				if n, err := monitor.Write([]byte(chunk)); err != nil || n != len(chunk) {
					t.Fatalf("Write = (%d, %v), want (%d, nil)", n, err, len(chunk))
				}
			}
			if got := monitor.SoftDenyCount(); got != tc.wantBefore {
				t.Errorf("count before Finish = %d, want %d", got, tc.wantBefore)
			}
			monitor.Finish()
			if got := monitor.SoftDenyCount(); got != 1 {
				t.Errorf("count after Finish = %d, want 1", got)
			}
			if !strings.HasSuffix(strings.TrimSpace(ring.String()), notice) {
				t.Errorf("ring buffer is missing the notice: %q", ring.String())
			}
		})
	}
}
