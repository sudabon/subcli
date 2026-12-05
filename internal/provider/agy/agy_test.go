package agy_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/provider"
	"github.com/sudabon/subcli/internal/provider/agy"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found")
		}
		dir = parent
	}
}

func extractFlagValue(t *testing.T, args []string, flag string) (string, bool) {
	t.Helper()
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1], true
		}
		if strings.HasPrefix(arg, flag+"=") {
			return strings.TrimPrefix(arg, flag+"="), true
		}
	}
	return "", false
}

func TestInteractiveArgs(t *testing.T) {
	a := agy.New("")
	args := []string{"--continue", "--model", "test-model", "--add-dir=repo"}
	got, err := provider.InteractiveArgs(a, provider.AuthSubscription, args)
	if err != nil || !slices.Equal(got, args) {
		t.Fatalf("subscription args = %q, %v", got, err)
	}
	got, err = provider.InteractiveArgs(a, provider.AuthAPIKey, args)
	want := append([]string{"--settings", `{"modelProvider":"gemini"}`}, args...)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("api_key args = %q, %v; want %q", got, err, want)
	}

	for _, forwarded := range [][]string{
		{"-r", "conv-123"},
		{"--resume", "conv-123"},
		{"--remote-control"},
		{"--remote-agent"},
		{"-p", "hi", "--output-format", "stream-json"},
		{"acp"},
	} {
		got, err := provider.InteractiveArgs(a, provider.AuthSubscription, forwarded)
		if err != nil || !slices.Equal(got, forwarded) {
			t.Errorf("subscription InteractiveArgs(%q) = (%q, %v), want (%q, nil)", forwarded, got, err, forwarded)
		}
	}
	for _, dangerous := range [][]string{
		{"--dangerously-skip-permissions"},
		{"-dangerously-skip-permissions"},
		{"--yolo"},
	} {
		if _, err := provider.InteractiveArgs(a, provider.AuthSubscription, dangerous); err == nil {
			t.Errorf("subscription accepted dangerous flag %q", dangerous)
		}
	}
	for _, override := range [][]string{
		{"--settings", "file"}, {"-settings={}"}, {"--settings=file"},
	} {
		if _, err := provider.InteractiveArgs(a, provider.AuthAPIKey, override); err == nil {
			t.Errorf("api_key accepted settings override %q", override)
		}
	}
}

func TestHeadlessArgv(t *testing.T) {
	a := agy.New("")

	type settingsPayload struct {
		ModelProvider           string `json:"modelProvider"`
		ToolPermission          string `json:"toolPermission"`
		AllowNonWorkspaceAccess bool   `json:"allowNonWorkspaceAccess"`
		Permissions             *struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}

	t.Run("subscription read-only with model and slash/dash prompt", func(t *testing.T) {
		for _, prompt := range []string{"--version is text", "/model summarize", "-"} {
			argv, err := a.HeadlessArgv(provider.RunRequest{
				Prompt: prompt,
				Model:  "Gemini 4 Neon (High)",
				Perm:   provider.PermReadOnly,
				Auth:   provider.AuthSubscription,
			})
			if err != nil {
				t.Fatalf("HeadlessArgv(%q) error: %v", prompt, err)
			}
			if !slices.Contains(argv, "--print="+prompt) {
				t.Errorf("argv missing --print=%q: %v", prompt, argv)
			}
			if fmtVal, ok := extractFlagValue(t, argv, "--output-format"); !ok || fmtVal != "stream-json" {
				t.Errorf("--output-format = (%q, %v), want stream-json", fmtVal, ok)
			}
			if mode, ok := extractFlagValue(t, argv, "--mode"); !ok || mode != "plan" {
				t.Errorf("--mode = (%q, %v), want plan", mode, ok)
			}
			if !slices.Contains(argv, "--disable-slash-commands") {
				t.Errorf("argv missing --disable-slash-commands: %v", argv)
			}
			if model, ok := extractFlagValue(t, argv, "--model"); !ok || model != "Gemini 4 Neon (High)" {
				t.Errorf("--model = (%q, %v), want Gemini 4 Neon (High)", model, ok)
			}
			if _, ok := extractFlagValue(t, argv, "--conversation"); ok {
				t.Errorf("unexpected --conversation in fresh run: %v", argv)
			}
			rawSettings, ok := extractFlagValue(t, argv, "--settings")
			if !ok {
				t.Fatalf("argv missing --settings: %v", argv)
			}
			var got settingsPayload
			if err := json.Unmarshal([]byte(rawSettings), &got); err != nil {
				t.Fatalf("unmarshal --settings %q: %v", rawSettings, err)
			}
			if !strings.Contains(rawSettings, `"modelProvider":""`) {
				t.Errorf("--settings JSON must explicitly include empty modelProvider for subscription: %s", rawSettings)
			}
			if got.ModelProvider != "" {
				t.Errorf("modelProvider = %q, want empty string for subscription", got.ModelProvider)
			}
			if got.ToolPermission != "request-review" || got.AllowNonWorkspaceAccess {
				t.Errorf("unexpected permission controls: %+v", got)
			}
			wantDeny := []string{"write_file(*)", "command(*)", "mcp(*)", "execute_url(*)"}
			if got.Permissions == nil || !reflect.DeepEqual(got.Permissions.Deny, wantDeny) {
				t.Errorf("permissions.deny = %v, want %v", got.Permissions, wantDeny)
			}
		}
	})

	t.Run("api_key edit with conversation resume", func(t *testing.T) {
		argv, err := a.HeadlessArgv(provider.RunRequest{
			Prompt:            "apply fix",
			Perm:              provider.PermEdit,
			Auth:              provider.AuthAPIKey,
			ProviderSessionID: "conv-12345",
		})
		if err != nil {
			t.Fatalf("HeadlessArgv error: %v", err)
		}
		if mode, ok := extractFlagValue(t, argv, "--mode"); !ok || mode != "accept-edits" {
			t.Errorf("--mode = (%q, %v), want accept-edits", mode, ok)
		}
		if conv, ok := extractFlagValue(t, argv, "--conversation"); !ok || conv != "conv-12345" {
			t.Errorf("--conversation = (%q, %v), want conv-12345", conv, ok)
		}
		rawSettings, ok := extractFlagValue(t, argv, "--settings")
		if !ok {
			t.Fatalf("argv missing --settings: %v", argv)
		}
		var got settingsPayload
		if err := json.Unmarshal([]byte(rawSettings), &got); err != nil {
			t.Fatalf("unmarshal --settings: %v", err)
		}
		if got.ModelProvider != "gemini" {
			t.Errorf("modelProvider = %q, want gemini", got.ModelProvider)
		}
		if got.ToolPermission != "request-review" || got.AllowNonWorkspaceAccess {
			t.Errorf("edit mode must still cap toolPermission and workspace access: %+v", got)
		}
		if got.Permissions != nil {
			t.Errorf("edit mode must not overwrite user permissions rules, got %+v", got.Permissions)
		}
	})

	t.Run("rejects empty or unknown auth and invalid perm", func(t *testing.T) {
		for _, auth := range []provider.AuthMode{"", provider.AuthMode("oauth")} {
			if _, err := a.HeadlessArgv(provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly, Auth: auth}); err == nil {
				t.Errorf("HeadlessArgv accepted invalid Auth=%q", auth)
			}
		}
		if _, err := a.HeadlessArgv(provider.RunRequest{Prompt: "hi", Perm: provider.Perm("auto"), Auth: provider.AuthSubscription}); err == nil {
			t.Errorf("HeadlessArgv accepted invalid Perm=auto")
		}
	})
}

func TestValidateHeadlessVersion(t *testing.T) {
	valid := []string{
		"1.5.20",
		"1.5.21\n",
		"v1.5.20",
		"1.5.20+build.1",
		"1.5.21-fake",
		"agy 1.5.21",
		"agy v1.5.21-fake",
		"1.6.0",
		"2.0.0",
	}
	for _, v := range valid {
		if err := agy.ValidateHeadlessVersion(v); err != nil {
			t.Errorf("ValidateHeadlessVersion(%q) unexpected error: %v", v, err)
		}
	}

	invalid := []string{
		"1.5.19",
		"1.5.14",
		"1.4.99",
		"0.9.0",
		"1.5.20-rc.1",
		"1.5.20-alpha.1+build.2",
		"v1.5.20-rc.1",
		"Update available: 1.6.0 (you have 1.5.10)",
		"warning: check update\n1.5.21",
		"1.5.21\nextra line",
		"agy 1.5.21 (commit abc)",
		"1.5.20-",
		"1.5.20+",
		"1.+5.20",
		"",
		"agy dev",
		"unknown",
		"1.5",
	}
	for _, v := range invalid {
		err := agy.ValidateHeadlessVersion(v)
		if err == nil {
			t.Errorf("ValidateHeadlessVersion(%q) = nil, want error", v)
			continue
		}
		if !strings.Contains(err.Error(), "1.5.20") {
			t.Errorf("ValidateHeadlessVersion(%q) err = %q, want mention of 1.5.20", v, err.Error())
		}
	}
}

func TestHeadlessChildEnv_StripsOverridesAndRoutesAPIKey(t *testing.T) {
	a := agy.New("CUSTOM_GEMINI_KEY")
	base := []string{
		"PATH=/usr/bin",
		"CUSTOM_GEMINI_KEY=AIzaCustomKey",
		"GEMINI_API_KEY=AIzaAmbient",
		"GOOGLE_API_KEY=AIzaGoogleAmbient",
		"GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:8080",
		"AGY_ADC_AUTH=true",
		"AGY_ACCOUNT=alt@example.com",
		"AGY_BUSINESS_PAYGO_TIER=1",
		"ANTIGRAVITY_AGENT=1",
		"ANTIGRAVITY_CONVERSATION_ID=parent-1",
		"ANTIGRAVITY_LS_ADDRESS=127.0.0.1:1234",
	}

	alwaysStripped := []string{
		"GOOGLE_API_KEY",
		"GOOGLE_GEMINI_BASE_URL",
		"AGY_ADC_AUTH",
		"AGY_ACCOUNT",
		"AGY_BUSINESS_PAYGO_TIER",
		"ANTIGRAVITY_AGENT",
		"ANTIGRAVITY_CONVERSATION_ID",
		"ANTIGRAVITY_LS_ADDRESS",
	}

	subEnv := a.HeadlessChildEnv(base, provider.AuthSubscription)
	for _, k := range append(alwaysStripped, "GEMINI_API_KEY") {
		if val, ok := provider.LookupEnvSlice(subEnv, k); ok {
			t.Errorf("subscription env kept %s=%q", k, val)
		}
	}
	if val, ok := provider.LookupEnvSlice(subEnv, "PATH"); !ok || val != "/usr/bin" {
		t.Errorf("subscription env PATH = (%q, %v)", val, ok)
	}

	apiEnv := a.HeadlessChildEnv(base, provider.AuthAPIKey)
	for _, k := range alwaysStripped {
		if val, ok := provider.LookupEnvSlice(apiEnv, k); ok {
			t.Errorf("api_key env kept %s=%q", k, val)
		}
	}
	if val, ok := provider.LookupEnvSlice(apiEnv, "GEMINI_API_KEY"); !ok || val != "AIzaCustomKey" {
		t.Errorf("api_key env GEMINI_API_KEY = (%q, %v), want AIzaCustomKey", val, ok)
	}
}

func TestIsSoftDenyNotice(t *testing.T) {
	a := agy.New("")
	notice := `jetski: no output produced — a tool required the "command" permission that headless mode cannot prompt for, so it was auto-denied. Add an allow-rule under permissions.allow in settings.json (e.g. command(<target>)). Alternatively, re-run with --dangerously-skip-permissions to auto-approve all tools.`
	if !a.IsSoftDenyNotice(notice) {
		t.Errorf("expected IsSoftDenyNotice to detect real agy soft-deny message")
	}
	if got := a.ExtractSoftDenyAction(notice); got != "command" {
		t.Errorf("ExtractSoftDenyAction = %q, want command", got)
	}

	writeNotice := `jetski: no output produced — a tool required the "write_file" permission that headless mode cannot prompt for, so it was auto-denied.`
	if got := a.ExtractSoftDenyAction(writeNotice); got != "write_file" {
		t.Errorf("ExtractSoftDenyAction(write_file) = %q, want write_file", got)
	}

	unsafeNotice := `a tool required the "--dangerously-skip-permissions" permission that headless mode cannot prompt for, so it was auto-denied.`
	if got := a.ExtractSoftDenyAction(unsafeNotice); got != "" {
		t.Errorf("ExtractSoftDenyAction(unsafe) = %q, want empty", got)
	}

	if a.IsSoftDenyNotice("warning: --mode plan has no effect while slash command expansion is disabled.") {
		t.Errorf("unexpected soft-deny match on unrelated warning")
	}
	if got := a.ExtractSoftDenyAction("warning: --mode plan has no effect while slash command expansion is disabled."); got != "" {
		t.Errorf("unexpected action extracted from unrelated warning: %q", got)
	}

	// Regression tests for UTF-8 case-folding byte-length expansion (Ⱥ U+023A -> ⱥ, İ U+0130 -> i̇)
	// and invalid UTF-8 sequences that previously caused slice-bounds panics.
	for _, tc := range []struct {
		name string
		line string
		want string
	}{
		{
			name: "multi-byte case expansion U+023A",
			line: strings.Repeat("Ⱥ", 16) + ` a tool required the "command" permission that headless mode cannot prompt for, so it was auto-denied.`,
			want: "command",
		},
		{
			name: "multi-byte case expansion U+0130",
			line: strings.Repeat("İ", 16) + ` a tool REQUIRED THE "write_file" PERMISSION that headless mode cannot prompt for, so it was auto-denied.`,
			want: "write_file",
		},
		{
			name: "invalid UTF-8 prefix",
			line: "\xff\xfe\xfd" + ` a tool required the "mcp" permission that headless mode cannot prompt for, so it was auto-denied.`,
			want: "mcp",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := a.ExtractSoftDenyAction(tc.line); got != tc.want {
				t.Errorf("ExtractSoftDenyAction = %q, want %q", got, tc.want)
			}
		})
	}
}

func FuzzExtractSoftDenyAction(f *testing.F) {
	f.Add(`jetski: no output produced — a tool required the "command" permission that headless mode cannot prompt for, so it was auto-denied.`)
	f.Add(strings.Repeat("Ⱥ", 20) + ` required the "command" permission headless mode cannot prompt for auto-denied`)
	f.Add(strings.Repeat("İ", 20) + ` REQUIRED THE "write_file" PERMISSION headless mode cannot prompt for auto-denied`)
	f.Add("\xff\xfe" + ` required the "command" permission headless mode cannot prompt for auto-denied`)
	f.Add(`required the "--evil" permission headless mode cannot prompt for auto-denied`)

	a := agy.New("")
	f.Fuzz(func(t *testing.T, line string) {
		got := a.ExtractSoftDenyAction(line)
		if got != "" {
			if !strings.Contains(line, got) {
				t.Fatalf("extracted action %q is not a substring of input %q", got, line)
			}
			if len(got) > 64 || strings.HasPrefix(got, "-") {
				t.Fatalf("extracted unsafe action %q", got)
			}
		}
	})
}

func TestSoftDenyFromEvent(t *testing.T) {
	a := agy.New("")

	action, denied := a.SoftDenyFromEvent(event.Event{
		Kind:      event.ToolResult,
		ToolName:  "run_command",
		ToolError: "TOOL_ERROR: tool execution failed: user denied permission",
	})
	if !denied || action != "run_command" {
		t.Errorf("SoftDenyFromEvent(soft-deny) = (%q, %v), want (run_command, true)", action, denied)
	}

	if action, denied := a.SoftDenyFromEvent(event.Event{
		Kind:      event.ToolResult,
		ToolName:  "write_file",
		ToolError: "TOOL_ERROR: Matches user-configured deny rule.",
	}); denied || action != "" {
		t.Errorf("SoftDenyFromEvent(hard deny rule) = (%q, %v), want (\"\", false)", action, denied)
	}

	if action, denied := a.SoftDenyFromEvent(event.Event{
		Kind:      event.Text,
		ToolName:  "run_command",
		ToolError: "user denied permission",
	}); denied || action != "" {
		t.Errorf("SoftDenyFromEvent(non-tool event) = (%q, %v), want (\"\", false)", action, denied)
	}
}

func parseFixture(t *testing.T, name string) []event.Event {
	t.Helper()
	path := filepath.Join(repoRoot(t), "testdata", "agy", name)
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open fixture %s: %v", name, err)
	}
	defer f.Close()

	a := agy.New("")
	var all []event.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		evs, err := a.Parse(sc.Bytes())
		if err != nil {
			t.Fatalf("Parse(%s) unexpected error: %v (line=%s)", name, err, sc.Text())
		}
		all = append(all, evs...)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", name, err)
	}
	return all
}

func TestParse_Fixtures(t *testing.T) {
	t.Run("success.ndjson", func(t *testing.T) {
		evs := parseFixture(t, "success.ndjson")
		var sessionID, text, completedID string
		var textCount, usageCount, completedCount, unknownCount int
		var inTok, outTok int64
		for _, ev := range evs {
			switch ev.Kind {
			case event.SessionStarted:
				sessionID = ev.SessionID
			case event.Text:
				textCount++
				text = ev.Text
			case event.Usage:
				usageCount++
				if ev.Usage != nil {
					inTok = ev.Usage.InputTokens
					outTok = ev.Usage.OutputTokens
				}
			case event.Completed:
				completedCount++
				completedID = ev.SessionID
			case event.Unknown:
				unknownCount++
			}
		}
		if sessionID != "00000000-0000-4000-8000-000000000001" {
			t.Errorf("SessionStarted ID = %q", sessionID)
		}
		if textCount != 1 || text != "hello\n" {
			t.Errorf("Text events = (%d, %q), want (1, \"hello\\n\")", textCount, text)
		}
		if usageCount != 1 || inTok != 6772 || outTok != 56 {
			t.Errorf("Usage = (count=%d, in=%d, out=%d), want (1, 6772, 56)", usageCount, inTok, outTok)
		}
		if completedCount != 1 || completedID != "00000000-0000-4000-8000-000000000001" {
			t.Errorf("Completed = (count=%d, id=%q)", completedCount, completedID)
		}
		if unknownCount != 3 {
			t.Errorf("Unknown count = %d, want 3 (user_input + 2 agent_response)", unknownCount)
		}
	})

	t.Run("tool_use.ndjson", func(t *testing.T) {
		evs := parseFixture(t, "tool_use.ndjson")
		var toolCalls, toolResults []event.Event
		var texts []string
		for _, ev := range evs {
			switch ev.Kind {
			case event.ToolCall:
				toolCalls = append(toolCalls, ev)
			case event.ToolResult:
				toolResults = append(toolResults, ev)
			case event.Text:
				texts = append(texts, ev.Text)
			}
		}
		if len(toolCalls) != 1 || toolCalls[0].ToolName != "read_file" {
			t.Fatalf("toolCalls = %+v, want 1 read_file call", toolCalls)
		}
		if !strings.Contains(string(toolCalls[0].ToolInput), "/workspace/example/hello.txt") {
			t.Errorf("ToolInput = %s, want path", string(toolCalls[0].ToolInput))
		}
		if len(toolResults) != 1 || toolResults[0].Text != "1 lines, 26 bytes" {
			t.Fatalf("toolResults = %+v, want 1 result", toolResults)
		}
		if !reflect.DeepEqual(texts, []string{"subcli agy fixture sample\n"}) {
			t.Errorf("texts = %q, want single final response", texts)
		}
	})

	t.Run("error.ndjson", func(t *testing.T) {
		evs := parseFixture(t, "error.ndjson")
		var errEv *event.Event
		for i := range evs {
			if evs[i].Kind == event.Error {
				errEv = &evs[i]
			}
		}
		if errEv == nil {
			t.Fatalf("expected Error event, got %+v", evs)
		}
		if !errEv.TerminalError {
			t.Errorf("expected TerminalError=true")
		}
		if !strings.Contains(errEv.Text, "invalid model selection") {
			t.Errorf("error text = %q, want invalid model selection", errEv.Text)
		}
	})
}

func TestParse_StatelessEdgeCases(t *testing.T) {
	a := agy.New("")

	t.Run("result without text_delta and with intermediate text_delta both emit final response once", func(t *testing.T) {
		cases := [][]string{
			{
				`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"final-only"}}`,
			},
			{
				`{"event":"step_update","step_update":{"conversation_id":"c1","step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"draft-1"}}`,
				`{"event":"step_update","step_update":{"conversation_id":"c1","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"draft-2","usage":{"input_tokens":99,"output_tokens":99}}}`,
				`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"final-only","usage":{"input_tokens":10,"output_tokens":5}}}`,
			},
		}
		for i, lines := range cases {
			var texts []string
			var usages []*event.UsageInfo
			for _, line := range lines {
				evs, err := a.Parse([]byte(line))
				if err != nil {
					t.Fatalf("case %d parse err: %v", i, err)
				}
				for _, ev := range evs {
					if ev.Kind == event.Text {
						texts = append(texts, ev.Text)
					}
					if ev.Kind == event.Usage {
						usages = append(usages, ev.Usage)
					}
				}
			}
			if !reflect.DeepEqual(texts, []string{"final-only"}) {
				t.Errorf("case %d texts = %q, want [final-only]", i, texts)
			}
			if i == 1 && (len(usages) != 1 || usages[0].InputTokens != 10 || usages[0].OutputTokens != 5) {
				t.Errorf("case %d usages = %+v, want single result usage (10, 5)", i, usages)
			}
		}
	})

	t.Run("tool error includes error type and message in ToolResult", func(t *testing.T) {
		line := `{"event":"step_update","step_update":{"conversation_id":"c1","step_index":2,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"rm -rf /"},"error":{"type":"TOOL_ERROR","message":"Matches user-configured deny rule."}}}}`
		evs, err := a.Parse([]byte(line))
		if err != nil {
			t.Fatalf("Parse error: %v", err)
		}
		if len(evs) != 2 || evs[0].Kind != event.ToolCall || evs[1].Kind != event.ToolResult {
			t.Fatalf("events = %+v, want [ToolCall, ToolResult]", evs)
		}
		if !strings.Contains(evs[1].Text, "TOOL_ERROR") || !strings.Contains(evs[1].Text, "Matches user-configured deny rule.") {
			t.Errorf("ToolResult text = %q, want error type and message", evs[1].Text)
		}
	})

	t.Run("non-SUCCESS result statuses produce TerminalError", func(t *testing.T) {
		for _, status := range []string{"ERROR", "CANCELED", "INTERRUPTED", "INVALID", "WAITING", "RUNNING"} {
			line := `{"event":"result","result":{"conversation_id":"c1","status":"` + status + `"}}`
			evs, err := a.Parse([]byte(line))
			if err != nil || len(evs) != 1 || evs[0].Kind != event.Error || !evs[0].TerminalError || evs[0].Text != status {
				t.Errorf("status %s -> (%+v, %v), want TerminalError with text %q", status, evs, err, status)
			}
		}
	})

	t.Run("unknown event and extra fields preserve Raw", func(t *testing.T) {
		unknownLine := `{"event":"checkpoint","checkpoint":{"id":"cp-1"}}`
		evs, err := a.Parse([]byte(unknownLine))
		if err != nil || len(evs) != 1 || evs[0].Kind != event.Unknown || !strings.Contains(string(evs[0].Raw), `"cp-1"`) {
			t.Errorf("unknown event = (%+v, %v)", evs, err)
		}

		extraFieldLine := `{"event":"init","conversation_id":"c9","future_field":"keep-me","init":{"cwd":"/repo"}}`
		evs, err = a.Parse([]byte(extraFieldLine))
		if err != nil || len(evs) != 1 || evs[0].Kind != event.SessionStarted || evs[0].SessionID != "c9" || !strings.Contains(string(evs[0].Raw), `"keep-me"`) {
			t.Errorf("extra field init = (%+v, %v)", evs, err)
		}
	})

	t.Run("malformed JSON and invalid payloads return Unknown and error", func(t *testing.T) {
		for _, bad := range []string{
			`not-json`,
			`{"event":"result"}`,
			`{"event":"result","result":"wrong"}`,
			`{"event":"step_update"}`,
			`{"event":"step_update","step_update":"wrong"}`,
		} {
			evs, err := a.Parse([]byte(bad))
			if err == nil || len(evs) != 1 || evs[0].Kind != event.Unknown {
				t.Errorf("Parse(%q) = (%+v, %v), want Unknown + error", bad, evs, err)
			}
		}
	})
}
