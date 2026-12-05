package cli

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sudabon/subcli/internal/usage"
)

var (
	statusTestLoc = time.FixedZone("JST", 9*3600)
	statusTestNow = time.Date(2026, 12, 5, 9, 0, 0, 0, statusTestLoc)
)

func floatPtr(v float64) *float64     { return &v }
func stringPtr(v string) *string      { return &v }
func timePtr(t time.Time) *time.Time  { return &t }
func reasonPtr(r usage.Reason) *usage.Reason { return &r }

func TestWriteUsageTable_CoreLayoutAndFormatting(t *testing.T) {
	observed := time.Date(2026, 12, 5, 8, 57, 0, 0, statusTestLoc)
	in5h := statusTestNow.Add(5 * time.Hour)
	in2d15h := statusTestNow.Add(63 * time.Hour)
	in12m := statusTestNow.Add(12 * time.Minute)
	past := statusTestNow.Add(-10 * time.Minute)

	const wantHeader = "LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL"

	tests := []struct {
		name      string
		reports   map[string]usage.Report
		wantLines []string
	}{
		{
			name: "representative_all_three_providers",
			reports: map[string]usage.Report{
				"claude": {
					State:      usage.Available,
					Source:     usage.ClaudeStatusline,
					ObservedAt: timePtr(observed.UTC()),
					Windows: []usage.Window{
						// 逆順に入れても固定の窓順（5h -> weekly）で出力される。
						{Period: usage.Week, RemainingPercent: floatPtr(66), ResetsAt: timePtr(in2d15h.UTC())},
						{Period: usage.FiveHours, RemainingPercent: floatPtr(75), ResetsAt: timePtr(in5h.UTC())},
					},
				},
				"codex": {
					State:      usage.Available,
					Source:     usage.CodexAppServer,
					ObservedAt: timePtr(statusTestNow.UTC()),
					Windows: []usage.Window{
						{Period: usage.Week, RemainingPercent: floatPtr(5), ResetsAt: timePtr(in2d15h.UTC())},
						{Period: usage.FiveHours, RemainingPercent: floatPtr(25), ResetsAt: timePtr(in12m.UTC())},
					},
				},
				"agy": {
					State:      usage.Available,
					Source:     usage.AgyUsage,
					ObservedAt: timePtr(statusTestNow.UTC()),
					Windows: []usage.Window{
						// 逆順でも gemini 5h -> gemini wk -> 3p 5h -> 3p wk に並ぶ。
						{Period: usage.Week, Group: stringPtr("3p"), RemainingPercent: floatPtr(100), ResetsAt: nil},
						{Period: usage.FiveHours, Group: stringPtr("3p"), RemainingPercent: floatPtr(100), ResetsAt: nil},
						{Period: usage.Week, Group: stringPtr("gemini"), RemainingPercent: floatPtr(83), ResetsAt: timePtr(in2d15h.UTC())},
						{Period: usage.FiveHours, Group: stringPtr("gemini"), RemainingPercent: floatPtr(84), ResetsAt: timePtr(in5h.UTC())},
					},
				},
			},
			wantLines: []string{
				wantHeader,
				"claude  5h           ▒▒▒▒░░░░░░░░░░   25%   5h00m  ◐   12-05 08:57 受信",
				"claude  weekly       ▒▒▒▒▒░░░░░░░░░   34%   2d15h  ◐   12-05 08:57 受信",
				"codex   5h           ▓▓▓▓▓▓▓▓▓▓▓░░░   75%     12m  ●",
				"codex   weekly       █████████████░   95%   2d15h  ●",
				"agy     gemini 5h    ▒▒░░░░░░░░░░░░   16%   5h00m  ●",
				"agy     gemini wk    ▒▒░░░░░░░░░░░░   17%   2d15h  ●",
				"agy     3p 5h        ░░░░░░░░░░░░░░    0%      --  ●",
				"agy     3p wk        ░░░░░░░░░░░░░░    0%      --  ●",
			},
		},
		{
			name: "codex_weekly_only_100_percent_and_elapsed_reset",
			reports: map[string]usage.Report{
				"claude": usage.Unobserved(usage.ClaudeStatusline, usage.Waiting, usage.NoSnapshot),
				"codex": {
					State:      usage.Available,
					Source:     usage.CodexAppServer,
					ObservedAt: timePtr(statusTestNow.UTC()),
					Windows: []usage.Window{
						{Period: usage.Week, RemainingPercent: floatPtr(0), ResetsAt: timePtr(past.UTC())},
					},
				},
				"agy": {
					State:      usage.Available,
					Source:     usage.AgyUsage,
					ObservedAt: timePtr(statusTestNow.UTC()),
					Windows: []usage.Window{
						{Period: usage.FiveHours, Group: stringPtr("3p"), RemainingPercent: floatPtr(100), ResetsAt: nil},
					},
				},
			},
			wantLines: []string{
				wantHeader,
				"claude  --                             --      --  ✕   取得できません / 未受信",
				"codex   weekly       ██████████████  100%      0m  ●",
				"agy     3p 5h        ░░░░░░░░░░░░░░    0%      --  ●",
			},
		},
		{
			name: "gauge_threshold_boundaries_69_70_89_90",
			reports: map[string]usage.Report{
				"claude": {
					State:      usage.Available,
					Source:     usage.ClaudeStatusline,
					ObservedAt: timePtr(observed.UTC()),
					Windows: []usage.Window{
						{Period: usage.FiveHours, RemainingPercent: floatPtr(31), ResetsAt: timePtr(in5h.UTC())}, // 69%
						{Period: usage.Week, RemainingPercent: floatPtr(30), ResetsAt: timePtr(in2d15h.UTC())},    // 70%
					},
				},
				"codex": {
					State:      usage.Available,
					Source:     usage.CodexAppServer,
					ObservedAt: timePtr(statusTestNow.UTC()),
					Windows: []usage.Window{
						{Period: usage.FiveHours, RemainingPercent: floatPtr(11), ResetsAt: timePtr(in12m.UTC())}, // 89%
						{Period: usage.Week, RemainingPercent: floatPtr(10), ResetsAt: timePtr(in2d15h.UTC())},    // 90%
					},
				},
				"agy": {
					State:      usage.Available,
					Source:     usage.AgyUsage,
					ObservedAt: timePtr(statusTestNow.UTC()),
					Windows: []usage.Window{
						// わずかな使用率でも最低 1 桁は塗る。
						{Period: usage.FiveHours, Group: stringPtr("gemini"), RemainingPercent: floatPtr(99), ResetsAt: timePtr(in5h.UTC())}, // 1%
					},
				},
			},
			wantLines: []string{
				wantHeader,
				"claude  5h           ▒▒▒▒▒▒▒▒▒▒░░░░   69%   5h00m  ◐   12-05 08:57 受信",
				"claude  weekly       ▓▓▓▓▓▓▓▓▓▓░░░░   70%   2d15h  ◐   12-05 08:57 受信",
				"codex   5h           ▓▓▓▓▓▓▓▓▓▓▓▓░░   89%     12m  ●",
				"codex   weekly       █████████████░   90%   2d15h  ●",
				"agy     gemini 5h    ▒░░░░░░░░░░░░░    1%   5h00m  ●",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := writeUsageTable(&buf, tt.reports, statusTestNow, false); err != nil {
				t.Fatalf("writeUsageTable failed: %v", err)
			}
			got := buf.String()
			want := strings.Join(tt.wantLines, "\n") + "\n"
			if got != want {
				t.Errorf("table output mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
			}
			for i, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
				if strings.HasSuffix(line, " ") {
					t.Errorf("line %d has trailing whitespace: %q", i, line)
				}
			}
		})
	}
}

func TestWriteUsageTable_BadgesAndDetails(t *testing.T) {
	observed := time.Date(2026, 12, 5, 8, 57, 0, 0, statusTestLoc)
	in2d15h := statusTestNow.Add(63 * time.Hour)
	past := statusTestNow.Add(-5 * time.Minute)
	const wantHeader = "LANE    WINDOW       GAUGE           USED   RESET  FR  DETAIL"

	t.Run("claude_partial_waiting_and_snapshot_expired", func(t *testing.T) {
		reports := map[string]usage.Report{
			"claude": {
				State:      usage.Available,
				Source:     usage.ClaudeStatusline,
				ObservedAt: timePtr(observed.UTC()),
				Windows: []usage.Window{
					{Period: usage.FiveHours, RemainingPercent: nil, ResetsAt: timePtr(past.UTC())},
					{Period: usage.Week, RemainingPercent: floatPtr(66), ResetsAt: timePtr(in2d15h.UTC())},
				},
			},
			"codex": usage.Unobserved(usage.CodexAppServer, usage.NotApplicable, usage.APIKeyMode),
			"agy": {
				State:      usage.Available,
				Source:     usage.AgyUsage,
				ObservedAt: timePtr(statusTestNow.UTC()),
				Windows:    []usage.Window{},
			},
		}
		var buf bytes.Buffer
		if err := writeUsageTable(&buf, reports, statusTestNow, false); err != nil {
			t.Fatal(err)
		}
		want := strings.Join([]string{
			wantHeader,
			"claude  5h                             --      0m  ◐   更新待ち",
			"claude  weekly       ▒▒▒▒▒░░░░░░░░░   34%   2d15h  ◐   12-05 08:57 受信",
			"codex   --                             --      --  ✕   対象外 / APIキーモード",
			"agy     --                             --      --  ●   窓がありません",
		}, "\n") + "\n"
		if got := buf.String(); got != want {
			t.Errorf("mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
		}
	})

	t.Run("claude_all_snapshot_expired", func(t *testing.T) {
		reports := map[string]usage.Report{
			"claude": {
				State:      usage.Waiting,
				Source:     usage.ClaudeStatusline,
				ObservedAt: timePtr(observed.UTC()),
				Reason:     reasonPtr(usage.SnapshotExpired),
				Windows: []usage.Window{
					{Period: usage.FiveHours, RemainingPercent: nil, ResetsAt: timePtr(past.UTC())},
					{Period: usage.Week, RemainingPercent: nil, ResetsAt: nil},
				},
			},
			"codex": usage.Unobserved(usage.CodexAppServer, usage.Unavailable, usage.Reason("unknown_reason")),
			"agy":   usage.Unobserved(usage.AgyUsage, usage.Unavailable, usage.LoginRequired),
		}
		var buf bytes.Buffer
		if err := writeUsageTable(&buf, reports, statusTestNow, false); err != nil {
			t.Fatal(err)
		}
		want := strings.Join([]string{
			wantHeader,
			"claude  5h                             --      0m  ◐   更新待ち",
			"claude  weekly                         --      --  ◐   更新待ち",
			"codex   --                             --      --  ✕   取得できません",
			"agy     --                             --      --  ✕   取得できません / 要再認証",
		}, "\n") + "\n"
		if got := buf.String(); got != want {
			t.Errorf("mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
		}
	})

	t.Run("all_unavailable_reason_labels", func(t *testing.T) {
		cases := []struct {
			state  usage.State
			reason usage.Reason
			want   string
		}{
			{usage.Unavailable, usage.LoginRequired, "取得できません / 要再認証"},
			{usage.Unavailable, usage.CLIMissing, "取得できません / CLI不在"},
			{usage.Unavailable, usage.UnsupportedCLI, "取得できません / CLI未対応"},
			{usage.Unavailable, usage.Timeout, "取得できません / タイムアウト"},
			{usage.Unavailable, usage.InvalidResponse, "取得できません / 応答形式変化"},
			{usage.Unavailable, usage.RequestFailed, "取得できません / 照会失敗"},
			{usage.Unavailable, usage.CacheError, "取得できません / 保存値エラー"},
			{usage.Unavailable, usage.PolicyDenied, "取得できません / ポリシー拒否"},
			{usage.Waiting, usage.NoSnapshot, "取得できません / 未受信"},
			{usage.Unavailable, usage.Reason("mystery"), "取得できません"},
		}
		for _, tc := range cases {
			t.Run(string(tc.reason), func(t *testing.T) {
				reports := map[string]usage.Report{
					"claude": usage.Unobserved(usage.ClaudeStatusline, tc.state, tc.reason),
					"codex":  usage.Unobserved(usage.CodexAppServer, usage.NotApplicable, usage.APIKeyMode),
					"agy":    usage.Unobserved(usage.AgyUsage, usage.NotApplicable, usage.APIKeyMode),
				}
				var buf bytes.Buffer
				if err := writeUsageTable(&buf, reports, statusTestNow, false); err != nil {
					t.Fatal(err)
				}
				lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
				wantLine := "claude  --                             --      --  ✕   " + tc.want
				if lines[1] != wantLine {
					t.Errorf("got  %q\nwant %q", lines[1], wantLine)
				}
			})
		}
	})
}

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func TestWriteUsageTable_ColoringAndColumnAlignment(t *testing.T) {
	observed := time.Date(2026, 12, 5, 8, 57, 0, 0, statusTestLoc)
	in5h := statusTestNow.Add(5 * time.Hour)
	in2d15h := statusTestNow.Add(63 * time.Hour)

	reports := map[string]usage.Report{
		"claude": {
			State:      usage.Available,
			Source:     usage.ClaudeStatusline,
			ObservedAt: timePtr(observed.UTC()),
			Windows: []usage.Window{
				{Period: usage.FiveHours, RemainingPercent: floatPtr(50), ResetsAt: timePtr(in5h.UTC())}, // 50% green
			},
		},
		"codex": {
			State:      usage.Available,
			Source:     usage.CodexAppServer,
			ObservedAt: timePtr(statusTestNow.UTC()),
			Windows: []usage.Window{
				{Period: usage.FiveHours, RemainingPercent: floatPtr(25), ResetsAt: timePtr(in5h.UTC())},    // 75% yellow
				{Period: usage.Week, RemainingPercent: floatPtr(5), ResetsAt: timePtr(in2d15h.UTC())},        // 95% red
			},
		},
		"agy": usage.Unobserved(usage.AgyUsage, usage.Unavailable, usage.LoginRequired),
	}

	var plainBuf, colorBuf bytes.Buffer
	if err := writeUsageTable(&plainBuf, reports, statusTestNow, false); err != nil {
		t.Fatal(err)
	}
	if err := writeUsageTable(&colorBuf, reports, statusTestNow, true); err != nil {
		t.Fatal(err)
	}

	plain := plainBuf.String()
	colored := colorBuf.String()

	if strings.Contains(plain, "\x1b") {
		t.Errorf("color=false output must not contain escape sequences:\n%q", plain)
	}

	lines := strings.Split(strings.TrimSuffix(colored, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 lines, got %d:\n%s", len(lines), colored)
	}

	// Header is dim.
	if !strings.HasPrefix(lines[0], ansiDim) || !strings.HasSuffix(lines[0], ansiReset) {
		t.Errorf("expected header to be dim, got %q", lines[0])
	}
	// 50% row: green gauge and USED, dim reset/badge/detail.
	if !strings.Contains(lines[1], ansiGreen+"▒▒▒▒▒▒▒░░░░░░░"+ansiReset) || !strings.Contains(lines[1], ansiGreen+"50%"+ansiReset) {
		t.Errorf("expected 50%% row gauge and USED to be green, got %q", lines[1])
	}
	// 75% row: yellow gauge and USED.
	if !strings.Contains(lines[2], ansiYellow+"▓▓▓▓▓▓▓▓▓▓▓░░░"+ansiReset) || !strings.Contains(lines[2], ansiYellow+"75%"+ansiReset) {
		t.Errorf("expected 75%% row gauge and USED to be yellow, got %q", lines[2])
	}
	// 95% row: red gauge and USED.
	if !strings.Contains(lines[3], ansiRed+"█████████████░"+ansiReset) || !strings.Contains(lines[3], ansiRed+"95%"+ansiReset) {
		t.Errorf("expected 95%% row gauge and USED to be red, got %q", lines[3])
	}
	// Unavailable row: USED (--), RESET (--), FR (✕), DETAIL are dim (not green/yellow/red).
	if strings.Contains(lines[4], ansiGreen) || strings.Contains(lines[4], ansiYellow) || strings.Contains(lines[4], ansiRed) {
		t.Errorf("expected unavailable row to avoid level colors, got %q", lines[4])
	}
	for _, part := range []string{ansiDim + "--" + ansiReset, ansiDim + "✕" + ansiReset, ansiDim + "取得できません / 要再認証" + ansiReset} {
		if !strings.Contains(lines[4], part) {
			t.Errorf("expected unavailable row to contain %q, got %q", part, lines[4])
		}
	}

	// Stripping ANSI escapes must produce byte-for-byte identical output to color=false.
	if stripped := ansiEscapePattern.ReplaceAllString(colored, ""); stripped != plain {
		t.Errorf("stripped colored output differs from plain output\n--- stripped ---\n%s--- plain ---\n%s", stripped, plain)
	}
}
