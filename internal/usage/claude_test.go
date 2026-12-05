package usage

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClaudeSnapshotExpiresEachWindowSeparately(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "claude-usage.json")
	profile := filepath.Join(root, "profile")
	received := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	sample, err := os.ReadFile(usageFixture(t, "claude", "both.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordClaude(path, profile, received, bytes.NewReader(sample)); err != nil {
		t.Fatal(err)
	}
	report := ReadClaude(path, profile, received)
	if report.State != Available || report.ObservedAt == nil || !report.ObservedAt.Equal(received) || len(report.Windows) != 2 {
		t.Fatalf("unexpected snapshot: %+v", report)
	}
	checkUsageWindow(t, report.Windows[0], FiveHours, "", 74.5, "2026-12-05T15:00:00Z")
	checkUsageWindow(t, report.Windows[1], Week, "", 100, "2026-12-09T12:00:00Z")

	report = ReadClaude(path, profile, received.Add(3*time.Hour))
	if report.State != Available || len(report.Windows) != 2 || report.Windows[0].RemainingPercent != nil {
		t.Fatalf("expected an expired 5h-only window: %+v", report)
	}
	checkUsageWindow(t, report.Windows[1], Week, "", 100, "2026-12-09T12:00:00Z")
	report = ReadClaude(path, profile, received.Add(4*24*time.Hour))
	if report.State != Waiting || report.Reason == nil || *report.Reason != SnapshotExpired {
		t.Fatalf("expected an expired snapshot: %+v", report)
	}
	mismatched := ReadClaude(path, profile+"-other", received)
	if mismatched.State != Waiting || mismatched.Reason == nil || *mismatched.Reason != NoSnapshot || len(mismatched.Windows) != 0 {
		t.Fatalf("unexpected report from another profile: %+v", mismatched)
	}
}

func TestClaudeRecorderPreservesRedactedSnapshotOnMissingOrInvalidInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "claude-usage.json")
	received := time.Now().UTC()
	input := `{"rate_limits":{"five_hour":{"used_percentage":100}},"transcript_path":"private-content-marker"}`
	if err := RecordClaude(path, "", received, strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(original), "private-content-marker") || strings.Contains(string(original), "transcript_path") {
		t.Fatal("snapshot contains unrelated statusline input")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("snapshot mode = %v, want owner-only access", info.Mode().Perm())
		}
	}
	noRate, err := os.ReadFile(usageFixture(t, "claude", "unreported.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordClaude(path, "", received.Add(time.Hour), bytes.NewReader(noRate)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"private-content-marker"`, `{} {}`, "null", strings.Repeat(" ", (1<<20)+1)} {
		if err := RecordClaude(path, "", received.Add(time.Hour), strings.NewReader(bad)); err == nil || strings.Contains(err.Error(), "private-content-marker") {
			t.Fatalf("expected a sanitized input error, got %v", err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, after) {
		t.Fatal("snapshot was overwritten by inputs without a valid window")
	}
	report := ReadClaude(path, "", received.Add(time.Hour))
	if report.State != Available || len(report.Windows) != 1 {
		t.Fatalf("missing zero remaining: %+v", report)
	}
	checkUsageWindow(t, report.Windows[0], FiveHours, "", 0, "")
	report = ReadClaude(path, "", received.Add(5*time.Hour))
	if report.State != Waiting || len(report.Windows) != 1 || report.Windows[0].RemainingPercent != nil {
		t.Fatalf("expected an expired 5h window without a reset time: %+v", report)
	}
}

func TestClaudeSnapshotIsNotPartiallyReadDuringReplacements(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude-usage.json")
	now := time.Now().UTC()
	first := `{"rate_limits":{"five_hour":{"used_percentage":25},"seven_day":{"used_percentage":40}}}`
	second := `{"rate_limits":{"five_hour":{"used_percentage":75},"seven_day":{"used_percentage":60}}}`
	if err := RecordClaude(path, "", now, strings.NewReader(first)); err != nil {
		t.Fatal(err)
	}
	var writers sync.WaitGroup
	for _, input := range []string{first, second} {
		writers.Go(func() {
			for range 8 {
				if err := RecordClaude(path, "", now, strings.NewReader(input)); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	defer writers.Wait()
	for range 24 {
		report := ReadClaude(path, "", now)
		if report.State != Available || len(report.Windows) != 2 {
			t.Fatalf("expected a complete snapshot: %+v", report)
		}
		a, b := report.Windows[0].RemainingPercent, report.Windows[1].RemainingPercent
		if a == nil || b == nil || (*a != 75 || *b != 60) && (*a != 25 || *b != 40) {
			t.Fatalf("observed a mixed snapshot: %+v", report)
		}
	}
	if err := RecordClaude(dir, "", now, strings.NewReader(first)); err == nil {
		t.Fatal("expected replacement of a directory to fail")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("failed replacement affected the existing snapshot: %v", err)
	}
}

func TestClaudeRecorderHandlesFloatResetsAtOvershootAndRejectsMalformedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude-usage.json")
	received := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	input := `{"rate_limits":{"five_hour":{"used_percentage":100.4,"resets_at":1796482800.0},"seven_day":{"used_percentage":14.3,"resets_at":1796817600}}}`
	if err := RecordClaude(path, "", received, strings.NewReader(input)); err != nil {
		t.Fatalf("RecordClaude(float resets_at & clamped used) failed: %v", err)
	}
	report, err := ReadClaudeDetail(path, "", received)
	if err != nil || report.State != Available || len(report.Windows) != 2 {
		t.Fatalf("unexpected report: %+v err=%v", report, err)
	}
	checkUsageWindow(t, report.Windows[0], FiveHours, "", 0, "2026-12-05T15:00:00Z")
	if *report.Windows[1].RemainingPercent != 85.7 {
		t.Fatalf("seven_day remaining = %.17g, want exact 85.7", *report.Windows[1].RemainingPercent)
	}

	// After the float resets_at passes, the 5h window must expire rather than falling back to received+5h.
	expiredReport := ReadClaude(path, "", received.Add(3*time.Hour))
	if expiredReport.Windows[0].RemainingPercent != nil {
		t.Fatalf("expected 5h window with float resets_at to expire at 15:00Z: %+v", expiredReport.Windows[0])
	}

	for _, bad := range []string{
		`{"rate_limits":{"five_hour":{"used_percentage":25,"resets_at":"not-a-number"}}}`,
		`{"rate_limits":{"five_hour":{"used_percentage":500,"resets_at":1796482800}}}`,
		`{"rate_limits":{"five_hour":{"used_percentage":"bad","resets_at":1796482800}}}`,
	} {
		if err := RecordClaude(path, "", received.Add(time.Minute), strings.NewReader(bad)); err == nil {
			t.Errorf("RecordClaude(%s) = nil, want error", bad)
		}
	}
}

func TestClaudeReadReportsCacheErrors(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	t.Run("directory instead of file", func(t *testing.T) {
		report, err := ReadClaudeDetail(t.TempDir(), "", now)
		if report.State != Unavailable || report.Reason == nil || *report.Reason != CacheError || err == nil {
			t.Fatalf("got (%+v, %v), want Unavailable/CacheError", report, err)
		}
	})

	cases := []struct {
		name    string
		content string
	}{
		{"corrupted json", "{not json"},
		{"wrong version", `{"version":2,"profile":"default","received_at":"2026-12-05T12:00:00Z","windows":[{"period":"5h","used_percentage":10}]}`},
		{"zero received_at", `{"version":1,"profile":"default","windows":[{"period":"5h","used_percentage":10}]}`},
		{"unknown period", `{"version":1,"profile":"default","received_at":"2026-12-05T12:00:00Z","windows":[{"period":"1d","used_percentage":10}]}`},
		{"out of range percentage", `{"version":1,"profile":"default","received_at":"2026-12-05T12:00:00Z","windows":[{"period":"5h","used_percentage":150}]}`},
		{"empty windows", `{"version":1,"profile":"default","received_at":"2026-12-05T12:00:00Z","windows":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "claude-usage.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			report, err := ReadClaudeDetail(path, "", now)
			if report.State != Unavailable || report.Reason == nil || *report.Reason != CacheError || err == nil {
				t.Fatalf("%s: got (%+v, %v), want Unavailable/CacheError", tc.name, report, err)
			}
		})
	}
}
