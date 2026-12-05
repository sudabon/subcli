package cli

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sudabon/subcli/internal/usage"
)

const (
	colLane   = 6
	colWindow = 11
	colGauge  = 14
	colUsed   = 4
	colReset  = 6
	colBadge  = 2
	colSep    = "  "

	noValue           = "--"
	unavailableDetail = "取得できません"
	notApplicableText = "対象外 / APIキーモード"
	noWindowsDetail   = "窓がありません"
	waitingDetail     = "更新待ち"

	badgeLive        = "●"
	badgeStale       = "◐"
	badgeUnavailable = "✕"

	fillOK     = '▒'
	fillWarn   = '▓'
	fillDanger = '█'
	emptyRune  = '░'

	warnThreshold   = 0.70
	dangerThreshold = 0.90

	ansiReset  = "\x1b[0m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiRed    = "\x1b[31m"
	ansiDim    = "\x1b[2m"
)

type statusPalette struct{ enabled bool }

func (p statusPalette) wrap(code, s string) string {
	if !p.enabled || s == "" {
		return s
	}
	return code + s + ansiReset
}

func (p statusPalette) level(l usageLevel, s string) string {
	switch l {
	case usageLevelWarn:
		return p.wrap(ansiYellow, s)
	case usageLevelDanger:
		return p.wrap(ansiRed, s)
	default:
		return p.wrap(ansiGreen, s)
	}
}

func (p statusPalette) dim(s string) string {
	return p.wrap(ansiDim, s)
}

type usageLevel int

const (
	usageLevelOK usageLevel = iota
	usageLevelWarn
	usageLevelDanger
)

type statusWindowSpec struct {
	period usage.Period
	group  string
	label  string
}

var statusWindowOrder = []statusWindowSpec{
	{period: usage.FiveHours, group: "", label: "5h"},
	{period: usage.Week, group: "", label: "weekly"},
	{period: usage.FiveHours, group: "gemini", label: "gemini 5h"},
	{period: usage.Week, group: "gemini", label: "gemini wk"},
	{period: usage.FiveHours, group: "3p", label: "3p 5h"},
	{period: usage.Week, group: "3p", label: "3p wk"},
}

type statusTableRow struct {
	lane   string
	window string
	gauge  string
	used   string
	reset  string
	badge  string
	detail string
	level  usageLevel
	dim    bool
}

func writeUsageTable(w io.Writer, reports map[string]usage.Report, now time.Time, color bool) error {
	p := statusPalette{enabled: color}
	var b strings.Builder
	b.WriteString(p.dim(statusTableHeader()) + "\n")
	for _, endpoint := range usageEndpoints {
		for _, row := range statusTableRows(endpoint.id, reports[endpoint.id], now) {
			b.WriteString(formatStatusTableRow(row, p) + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func statusTableHeader() string {
	cols := []string{
		padRight("LANE", colLane),
		padRight("WINDOW", colWindow),
		padRight("GAUGE", colGauge),
		padLeft("USED", colUsed),
		padLeft("RESET", colReset),
		padRight("FR", colBadge),
		"DETAIL",
	}
	return strings.TrimRight(strings.Join(cols, colSep), " ")
}

func statusTableRows(name string, report usage.Report, now time.Time) []statusTableRow {
	if report.State == usage.NotApplicable {
		return []statusTableRow{{
			lane:   name,
			window: noValue,
			used:   noValue,
			reset:  noValue,
			badge:  badgeUnavailable,
			detail: notApplicableText,
			dim:    true,
		}}
	}

	isExpired := report.State == usage.Waiting && report.Reason != nil && *report.Reason == usage.SnapshotExpired
	if report.State == "" || report.State == usage.Unavailable || (report.State == usage.Waiting && !isExpired) {
		detail := unavailableDetail
		if report.Reason != nil {
			if label := statusFailLabel(*report.Reason); label != "" {
				detail += " / " + label
			}
		}
		return []statusTableRow{{
			lane:   name,
			window: noValue,
			used:   noValue,
			reset:  noValue,
			badge:  badgeUnavailable,
			detail: detail,
			dim:    true,
		}}
	}

	badge := badgeLive
	if report.Source == usage.ClaudeStatusline || isExpired {
		badge = badgeStale
	}

	var rows []statusTableRow
	for _, spec := range statusWindowOrder {
		win, ok := findUsageWindow(report.Windows, spec.period, spec.group)
		if !ok {
			continue
		}
		row := statusTableRow{
			lane:   name,
			window: spec.label,
			reset:  formatRemaining(win.ResetsAt, now),
			badge:  badge,
		}
		if isExpired || win.RemainingPercent == nil {
			row.used = noValue
			row.dim = true
			if isExpired || report.Source == usage.ClaudeStatusline {
				row.detail = waitingDetail
			}
		} else {
			used := remainingToUsed(*win.RemainingPercent)
			row.level = usageLevelOf(used)
			row.gauge = formatUsageGauge(used, colGauge)
			row.used = formatUsagePercent(used)
			if report.Source == usage.ClaudeStatusline && report.ObservedAt != nil {
				row.detail = report.ObservedAt.In(now.Location()).Format("01-02 15:04") + " 受信"
			}
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		detail := noWindowsDetail
		if isExpired {
			detail = waitingDetail
		}
		return []statusTableRow{{
			lane:   name,
			window: noValue,
			used:   noValue,
			reset:  noValue,
			badge:  badge,
			detail: detail,
			dim:    true,
		}}
	}
	return rows
}

func findUsageWindow(windows []usage.Window, period usage.Period, group string) (usage.Window, bool) {
	for _, win := range windows {
		winGroup := ""
		if win.Group != nil {
			winGroup = *win.Group
		}
		if win.Period == period && winGroup == group {
			return win, true
		}
	}
	return usage.Window{}, false
}

func formatStatusTableRow(r statusTableRow, p statusPalette) string {
	gauge := p.level(r.level, r.gauge)
	used := p.level(r.level, r.used)
	if r.dim {
		gauge = p.dim(r.gauge)
		used = p.dim(r.used)
	}
	cols := []string{
		padRight(r.lane, colLane),
		padRight(r.window, colWindow),
		padCellRight(r.gauge, gauge, colGauge),
		padCellLeft(r.used, used, colUsed),
		padCellLeft(r.reset, p.dim(r.reset), colReset),
		padCellRight(r.badge, p.dim(r.badge), colBadge),
		p.dim(r.detail),
	}
	return strings.TrimRight(strings.Join(cols, colSep), " ")
}

func remainingToUsed(remainingPercent float64) float64 {
	return clamp01((100 - remainingPercent) / 100)
}

func clamp01(v float64) float64 {
	switch {
	case math.IsNaN(v) || v < 0:
		return 0
	case v > 1:
		return 1
	}
	return v
}

func usageLevelOf(used float64) usageLevel {
	switch {
	case used >= dangerThreshold:
		return usageLevelDanger
	case used >= warnThreshold:
		return usageLevelWarn
	default:
		return usageLevelOK
	}
}

func usageFillRune(l usageLevel) rune {
	switch l {
	case usageLevelWarn:
		return fillWarn
	case usageLevelDanger:
		return fillDanger
	default:
		return fillOK
	}
}

func formatUsageGauge(used float64, width int) string {
	if width <= 0 {
		return ""
	}
	used = clamp01(used)
	filled := int(math.Round(used * float64(width)))
	if filled == 0 && used > 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	fill := usageFillRune(usageLevelOf(used))
	cells := make([]rune, width)
	for i := range cells {
		if i < filled {
			cells[i] = fill
		} else {
			cells[i] = emptyRune
		}
	}
	return string(cells)
}

func formatUsagePercent(used float64) string {
	return fmt.Sprintf("%d%%", int(math.Round(clamp01(used)*100)))
}

func formatRemaining(resetsAt *time.Time, now time.Time) string {
	if resetsAt == nil {
		return noValue
	}
	d := resetsAt.Sub(now)
	if d <= 0 {
		return "0m"
	}
	days := int(d / (24 * time.Hour))
	hours := int(d/time.Hour) % 24
	minutes := int(d/time.Minute) % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd%dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}

func statusFailLabel(reason usage.Reason) string {
	switch reason {
	case usage.LoginRequired:
		return "要再認証"
	case usage.CLIMissing:
		return "CLI不在"
	case usage.UnsupportedCLI:
		return "CLI未対応"
	case usage.Timeout:
		return "タイムアウト"
	case usage.InvalidResponse:
		return "応答形式変化"
	case usage.RequestFailed:
		return "照会失敗"
	case usage.CacheError:
		return "保存値エラー"
	case usage.PolicyDenied:
		return "ポリシー拒否"
	case usage.NoSnapshot:
		return "未受信"
	default:
		return ""
	}
}

func padRight(s string, width int) string {
	return padCellRight(s, s, width)
}

func padLeft(s string, width int) string {
	return padCellLeft(s, s, width)
}

func padCellRight(plain, styled string, width int) string {
	if n := width - utf8.RuneCountInString(plain); n > 0 {
		return styled + strings.Repeat(" ", n)
	}
	return styled
}

func padCellLeft(plain, styled string, width int) string {
	if n := width - utf8.RuneCountInString(plain); n > 0 {
		return strings.Repeat(" ", n) + styled
	}
	return styled
}
