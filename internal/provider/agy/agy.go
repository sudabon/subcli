package agy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/provider"
)

const (
	defaultAPIKeyEnv = "GEMINI_API_KEY"

	minHeadlessMajor = 1
	minHeadlessMinor = 5
	minHeadlessPatch = 20
	minHeadlessVer   = "1.5.20"
)

var readOnlyDenyRules = []string{
	"write_file(*)",
	"command(*)",
	"mcp(*)",
	"execute_url(*)",
}

var headlessEnvOverrides = []string{
	"GOOGLE_GEMINI_BASE_URL",
	"AGY_ADC_AUTH",
	"AGY_ACCOUNT",
	"AGY_BUSINESS_PAYGO_TIER",
}

// Adapter implements provider.Provider for the official Antigravity CLI.
type Adapter struct {
	apiKeyEnv string
	now       func() time.Time
}

// New creates an Antigravity CLI provider adapter.
func New(apiKeyEnv string) *Adapter {
	if strings.TrimSpace(apiKeyEnv) == "" {
		apiKeyEnv = defaultAPIKeyEnv
	}
	return &Adapter{
		apiKeyEnv: apiKeyEnv,
		now:       time.Now,
	}
}

func (a *Adapter) ID() string     { return "agy" }
func (a *Adapter) Binary() string { return "agy" }

func (a *Adapter) Version(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, a.Binary(), "--version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// MinHeadlessVersion returns the minimum official agy CLI version required for headless execution.
func (a *Adapter) MinHeadlessVersion() string {
	return minHeadlessVer
}

// CheckHeadlessVersion verifies that the output of `agy --version` represents 1.5.20 or newer.
func (a *Adapter) CheckHeadlessVersion(versionOutput string) error {
	return ValidateHeadlessVersion(versionOutput)
}

// ValidateHeadlessVersion parses an `agy --version` output string and checks
// that it is at least 1.5.20.
func ValidateHeadlessVersion(versionOutput string) error {
	major, minor, patch, raw, ok := parseSemver(versionOutput)
	if !ok {
		return fmt.Errorf("agy のバージョンを判定できませんでした（出力: %q、%s 以上が必要です）", strings.TrimSpace(versionOutput), minHeadlessVer)
	}
	if compareSemver(major, minor, patch, minHeadlessMajor, minHeadlessMinor, minHeadlessPatch) < 0 {
		return fmt.Errorf("agy のバージョン %s はヘッドレス実行に未対応です（%s 以上が必要です）", raw, minHeadlessVer)
	}
	return nil
}

func parseSemver(output string) (major, minor, patch int, token string, ok bool) {
	firstLine := ""
	for _, line := range strings.Split(output, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			firstLine = t
			break
		}
	}
	if firstLine == "" {
		return 0, 0, 0, "", false
	}
	for _, field := range strings.Fields(firstLine) {
		cand := strings.TrimPrefix(field, "v")
		core := cand
		if idx := strings.IndexAny(core, "-+"); idx >= 0 {
			core = core[:idx]
		}
		parts := strings.Split(core, ".")
		if len(parts) != 3 {
			continue
		}
		maj, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		pat, err3 := strconv.Atoi(parts[2])
		if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
			continue
		}
		return maj, min, pat, cand, true
	}
	return 0, 0, 0, "", false
}

func compareSemver(aMaj, aMin, aPat, bMaj, bMin, bPat int) int {
	if aMaj != bMaj {
		if aMaj < bMaj {
			return -1
		}
		return 1
	}
	if aMin != bMin {
		if aMin < bMin {
			return -1
		}
		return 1
	}
	if aPat != bPat {
		if aPat < bPat {
			return -1
		}
		return 1
	}
	return 0
}

// RequireTerminalResult enforces that headless agy runs emit a terminal SUCCESS result and conversation ID.
func (a *Adapter) RequireTerminalResult() bool { return true }

// IsSoftDenyNotice reports whether a stderr diagnostic line from agy indicates
// that a tool permission request was automatically soft-denied in headless mode.
func (a *Adapter) IsSoftDenyNotice(stderrLine string) bool {
	lower := strings.ToLower(stderrLine)
	return strings.Contains(lower, "headless mode cannot prompt for") &&
		strings.Contains(lower, "auto-denied")
}

// LoginArgv returns nil because agy launches its interactive sign-in flow directly
// without a dedicated login subcommand (verified in Phase 0).
func (a *Adapter) LoginArgv() []string {
	return nil
}

func (a *Adapter) InteractiveArgv(extra []string) []string {
	if len(extra) == 0 {
		return nil
	}
	out := make([]string, len(extra))
	copy(out, extra)
	return out
}

// InteractiveAuthArgs pins API-key sessions to the Gemini backend and checks
// subscription settings for permission bypasses.
func (a *Adapter) InteractiveAuthArgs(auth provider.AuthMode, extra []string) ([]string, error) {
	switch auth {
	case provider.AuthAPIKey:
		for _, arg := range extra {
			name, _, _ := strings.Cut(arg, "=")
			if name == "--settings" || name == "-settings" {
				return nil, fmt.Errorf("agy の API キーモードでは --settings は subcli が設定します")
			}
		}
		return append([]string{"--settings", `{"modelProvider":"gemini"}`}, extra...), nil
	case provider.AuthSubscription:
		for i := 0; i < len(extra); i++ {
			name, value, inline := strings.Cut(extra[i], "=")
			if name != "--settings" && name != "-settings" {
				continue
			}
			if !inline {
				i++
				if i == len(extra) {
					return nil, errors.New("agy の --settings に値を指定してください")
				}
				value = extra[i]
			}
			if err := validateSubscriptionSettings(value); err != nil {
				return nil, err
			}
		}
		return a.InteractiveArgv(extra), nil
	default:
		return nil, fmt.Errorf("agy の認証モード %q は未対応です", auth)
	}
}

func validateSubscriptionSettings(value string) error {
	if value == "" {
		return nil
	}
	data := []byte(value)
	if !strings.HasPrefix(strings.TrimSpace(value), "{") {
		info, err := os.Stat(value)
		if err != nil {
			return fmt.Errorf("agy の --settings ファイルを確認できませんでした: %w", err)
		}
		if !info.Mode().IsRegular() {
			return errors.New("agy の --settings には JSON または通常のファイルを指定してください")
		}
		data, err = os.ReadFile(value)
		if err != nil {
			return fmt.Errorf("agy の --settings ファイルを読み込めませんでした: %w", err)
		}
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("agy の --settings は JSON オブジェクトを指定してください: %w", err)
	}
	for key, value := range settings {
		permission, ok := value.(string)
		if ok && strings.EqualFold(key, "toolPermission") && strings.EqualFold(permission, "always-proceed") {
			return errors.New("権限確認をバイパスする agy の設定 (toolPermission=always-proceed) は subcli から渡せません")
		}
	}
	return nil
}

// InteractiveMemoryArgs attaches the generated Antigravity rule projection
// directory via --add-dir so AGENTS.md is discovered at interactive startup.
func (a *Adapter) InteractiveMemoryArgs(mem provider.MemoryContext, _ []string) []string {
	if projDir := strings.TrimSpace(mem.ProjectionDir); projDir != "" {
		return []string{"--add-dir", projDir}
	}
	return nil
}

// InteractiveMemoryEnv returns env unchanged for Antigravity CLI.
func (a *Adapter) InteractiveMemoryEnv(env []string, _ provider.MemoryContext) []string {
	return env
}

type headlessSettings struct {
	ModelProvider           string               `json:"modelProvider"`
	ToolPermission          string               `json:"toolPermission"`
	AllowNonWorkspaceAccess bool                 `json:"allowNonWorkspaceAccess"`
	Permissions             *headlessPermissions `json:"permissions,omitempty"`
}

type headlessPermissions struct {
	Deny []string `json:"deny"`
}

// HeadlessArgv builds verified official CLI arguments for headless and resumed
// agy execution, combining auth routing and per-invocation permission controls
// into a single session-scoped --settings JSON override.
func (a *Adapter) HeadlessArgv(req provider.RunRequest) ([]string, error) {
	var modelProvider string
	switch req.Auth {
	case provider.AuthSubscription:
		modelProvider = ""
	case provider.AuthAPIKey:
		modelProvider = "gemini"
	case "":
		return nil, errors.New("agy のヘッドレス実行には認証モード（subscription または api_key）の指定が必要です")
	default:
		return nil, fmt.Errorf("agy の認証モード %q は未対応です", req.Auth)
	}

	mode, readOnly, err := mapExecutionMode(req.Perm)
	if err != nil {
		return nil, err
	}

	cfg := headlessSettings{
		ModelProvider:           modelProvider,
		ToolPermission:          "request-review",
		AllowNonWorkspaceAccess: false,
	}
	if readOnly {
		deny := make([]string, len(readOnlyDenyRules))
		copy(deny, readOnlyDenyRules)
		cfg.Permissions = &headlessPermissions{Deny: deny}
	}

	settingsJSON, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("agy の呼び出し設定を構築できませんでした: %w", err)
	}

	args := []string{
		"--print=" + req.Prompt,
		"--output-format", "stream-json",
		"--mode", mode,
		"--disable-slash-commands",
		"--settings", string(settingsJSON),
	}
	if model := strings.TrimSpace(req.Model); model != "" {
		args = append(args, "--model", model)
	}
	if sessID := strings.TrimSpace(req.ProviderSessionID); sessID != "" {
		args = append(args, "--conversation", sessID)
	}
	return args, nil
}

func mapExecutionMode(perm provider.Perm) (mode string, readOnly bool, err error) {
	switch perm {
	case "", provider.PermReadOnly:
		return "plan", true, nil
	case provider.PermEdit:
		return "accept-edits", false, nil
	default:
		return "", false, fmt.Errorf("不正な権限モード --perm=%q です（%q または %q を指定してください）", perm, provider.PermReadOnly, provider.PermEdit)
	}
}

func (a *Adapter) ChildEnv(base []string, auth provider.AuthMode) []string {
	apiKeyVal, hasAPIKey := provider.LookupEnvSlice(base, a.apiKeyEnv)
	cleaned := provider.FilterEnv(base, "GEMINI_API_KEY", "GOOGLE_API_KEY")

	if auth == provider.AuthAPIKey && hasAPIKey && apiKeyVal != "" {
		return provider.SetEnv(cleaned, "GEMINI_API_KEY", apiKeyVal)
	}
	return cleaned
}

// HeadlessChildEnv also removes authentication, endpoint, and parent-session overrides.
func (a *Adapter) HeadlessChildEnv(base []string, auth provider.AuthMode) []string {
	cleaned := provider.FilterEnv(a.ChildEnv(base, auth), headlessEnvOverrides...)
	return provider.FilterEnvPrefix(cleaned, "ANTIGRAVITY_")
}

func (a *Adapter) NeedsPTY() bool { return false }

type agyEnvelope struct {
	Event          string          `json:"event"`
	ConversationID string          `json:"conversation_id"`
	StepUpdate     json.RawMessage `json:"step_update"`
	Result         json.RawMessage `json:"result"`
}

type agyStepUpdate struct {
	ConversationID string       `json:"conversation_id"`
	StepIndex      int          `json:"step_index"`
	State          string       `json:"state"`
	StepType       string       `json:"step_type"`
	ToolName       string       `json:"tool_name"`
	TextDelta      string       `json:"text_delta"`
	ToolInfo       *agyToolInfo `json:"tool_info"`
}

type agyToolInfo struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
	Output     string          `json:"output"`
	Error      *agyToolError   `json:"error"`
}

type agyToolError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type agyResult struct {
	ConversationID string    `json:"conversation_id"`
	Status         string    `json:"status"`
	Response       string    `json:"response"`
	Error          string    `json:"error"`
	Usage          *agyUsage `json:"usage"`
}

type agyUsage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

// Parse normalizes a single stream-json NDJSON line from the official agy CLI
// into zero or more provider-agnostic events without maintaining cross-line state.
func (a *Adapter) Parse(line []byte) ([]event.Event, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return nil, nil
	}

	at := a.now()
	raw := event.SafeRaw(trimmed)

	var env agyEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, err
	}

	switch env.Event {
	case "init":
		return []event.Event{{
			Provider:  a.ID(),
			Kind:      event.SessionStarted,
			SessionID: env.ConversationID,
			Raw:       raw,
			At:        at,
		}}, nil

	case "step_update":
		if isEmptyJSON(env.StepUpdate) {
			return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, errors.New("agy step_update payload is missing")
		}
		var su agyStepUpdate
		if err := json.Unmarshal(env.StepUpdate, &su); err != nil {
			return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, err
		}
		if su.StepType == "tool" && (su.State == "DONE" || su.State == "ERROR") && su.ToolInfo != nil {
			toolName := su.ToolInfo.Name
			if toolName == "" {
				toolName = su.ToolName
			}
			resultText, toolError := formatToolResult(su.ToolInfo.Output, su.ToolInfo.Error)
			if toolError == "" && su.State == "ERROR" {
				toolError = strings.TrimSpace(resultText)
				if toolError == "" {
					toolError = "詳細なし"
				}
			}
			return []event.Event{
				{
					Provider:  a.ID(),
					Kind:      event.ToolCall,
					SessionID: su.ConversationID,
					ToolName:  toolName,
					ToolInput: copyRaw(su.ToolInfo.Parameters),
					Raw:       raw,
					At:        at,
				},
				{
					Provider:  a.ID(),
					Kind:      event.ToolResult,
					SessionID: su.ConversationID,
					ToolName:  toolName,
					Text:      resultText,
					ToolError: toolError,
					Raw:       raw,
					At:        at,
				},
			}, nil
		}
		return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, nil

	case "result":
		if isEmptyJSON(env.Result) {
			return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, errors.New("agy result payload is missing")
		}
		var res agyResult
		if err := json.Unmarshal(env.Result, &res); err != nil {
			return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, err
		}

		var events []event.Event
		if res.Status == "SUCCESS" {
			if res.Response != "" {
				events = append(events, event.Event{
					Provider:  a.ID(),
					Kind:      event.Text,
					SessionID: res.ConversationID,
					Text:      res.Response,
					Raw:       raw,
					At:        at,
				})
			}
			if res.Usage != nil {
				events = append(events, event.Event{
					Provider:  a.ID(),
					Kind:      event.Usage,
					SessionID: res.ConversationID,
					Usage: &event.UsageInfo{
						InputTokens:  res.Usage.InputTokens,
						OutputTokens: res.Usage.OutputTokens,
					},
					Raw: raw,
					At:  at,
				})
			}
			events = append(events, event.Event{
				Provider:  a.ID(),
				Kind:      event.Completed,
				SessionID: res.ConversationID,
				Text:      res.Response,
				Raw:       raw,
				At:        at,
			})
		} else {
			if res.Usage != nil {
				events = append(events, event.Event{
					Provider:  a.ID(),
					Kind:      event.Usage,
					SessionID: res.ConversationID,
					Usage: &event.UsageInfo{
						InputTokens:  res.Usage.InputTokens,
						OutputTokens: res.Usage.OutputTokens,
					},
					Raw: raw,
					At:  at,
				})
			}
			errText := strings.TrimSpace(res.Error)
			if errText == "" {
				errText = strings.TrimSpace(res.Status)
			}
			if errText == "" {
				errText = "unknown error"
			}
			events = append(events, event.Event{
				Provider:      a.ID(),
				Kind:          event.Error,
				TerminalError: true,
				SessionID:     res.ConversationID,
				Text:          errText,
				Raw:           raw,
				At:            at,
			})
		}
		return events, nil

	default:
		return []event.Event{event.NewUnknown(a.ID(), trimmed, at)}, nil
	}
}

func isEmptyJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func formatToolResult(output string, toolErr *agyToolError) (text, errorText string) {
	if toolErr == nil {
		return output, ""
	}
	errStr := ""
	switch {
	case toolErr.Type != "" && toolErr.Message != "":
		errStr = toolErr.Type + ": " + toolErr.Message
	case toolErr.Message != "":
		errStr = toolErr.Message
	case toolErr.Type != "":
		errStr = toolErr.Type
	}
	if errStr == "" {
		return output, ""
	}
	if output == "" {
		return errStr, errStr
	}
	return output + "\n" + errStr, errStr
}

func copyRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return json.RawMessage(cp)
}
