package provider_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sudabon/subcli/internal/event"
	"github.com/sudabon/subcli/internal/provider"
	"github.com/sudabon/subcli/internal/provider/agy"
	"github.com/sudabon/subcli/internal/provider/claude"
	"github.com/sudabon/subcli/internal/provider/codex"
)

func TestProviders_ArgvAndHeadless(t *testing.T) {
	c := claude.New("MY_ANTHROPIC_KEY")
	x := codex.New("MY_OPENAI_KEY")
	a := agy.New("MY_GEMINI_KEY")

	if got := c.LoginArgv(); !reflect.DeepEqual(got, []string{"auth", "login"}) {
		t.Errorf("claude.LoginArgv() = %v, want [auth login]", got)
	}
	if got := c.StatusArgv(); !reflect.DeepEqual(got, []string{"auth", "status"}) {
		t.Errorf("claude.StatusArgv() = %v, want [auth status]", got)
	}
	if got := x.LoginArgv(); !reflect.DeepEqual(got, []string{"login"}) {
		t.Errorf("codex.LoginArgv() = %v, want [login]", got)
	}
	if got := x.StatusArgv(); !reflect.DeepEqual(got, []string{"login", "status"}) {
		t.Errorf("codex.StatusArgv() = %v, want [login status]", got)
	}
	if got := a.LoginArgv(); len(got) != 0 {
		t.Errorf("agy.LoginArgv() = %v, want empty", got)
	}
	if _, ok := provider.Provider(a).(provider.StatusChecker); ok {
		t.Errorf("agy should not implement StatusChecker when no official status subcommand exists")
	}

	extra := []string{"--model", "test-model"}
	for _, p := range []provider.Provider{c, x, a} {
		got := p.InteractiveArgv(extra)
		if !reflect.DeepEqual(got, extra) {
			t.Errorf("%s.InteractiveArgv() = %v, want %v", p.ID(), got, extra)
		}
	}
	for _, p := range []provider.Provider{c, x, a} {
		for _, auth := range []provider.AuthMode{provider.AuthSubscription, provider.AuthAPIKey} {
			if argv, err := p.HeadlessArgv(provider.RunRequest{Prompt: "hi", Perm: provider.PermReadOnly, Auth: auth}); err != nil || len(argv) == 0 {
				t.Errorf("%s.HeadlessArgv(auth=%s) = (%v, %v), want non-empty argv and nil error", p.ID(), auth, argv, err)
			}
		}
	}
	if _, err := a.HeadlessArgv(provider.RunRequest{Prompt: "hi"}); err == nil {
		t.Errorf("agy.HeadlessArgv() with empty Auth should fail")
	}
}

func TestProviders_ChildEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"ANTHROPIC_API_KEY=sk-ant-existing",
		"ANTHROPIC_AUTH_TOKEN=tok-existing",
		"MY_ANTHROPIC_KEY=sk-ant-custom",
		"CODEX_API_KEY=sk-codex-existing",
		"OPENAI_API_KEY=sk-openai-existing",
		"MY_OPENAI_KEY=sk-openai-custom",
		"GEMINI_API_KEY=AIzaExisting",
		"GOOGLE_API_KEY=AIzaGoogleExisting",
		"GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:9999",
		"AGY_ADC_AUTH=true",
		"AGY_ACCOUNT=alt@example.com",
		"AGY_BUSINESS_PAYGO_TIER=1",
		"ANTIGRAVITY_CONVERSATION_ID=parent-conv",
		"MY_GEMINI_KEY=AIzaCustom",
	}

	t.Run("claude subscription strips API keys", func(t *testing.T) {
		env := claude.New("MY_ANTHROPIC_KEY").ChildEnv(base, provider.AuthSubscription)
		if _, ok := provider.LookupEnvSlice(env, "ANTHROPIC_API_KEY"); ok {
			t.Errorf("ANTHROPIC_API_KEY should be removed in subscription mode")
		}
		if _, ok := provider.LookupEnvSlice(env, "ANTHROPIC_AUTH_TOKEN"); ok {
			t.Errorf("ANTHROPIC_AUTH_TOKEN should be removed in subscription mode")
		}
		if val, ok := provider.LookupEnvSlice(env, "PATH"); !ok || val != "/usr/bin" {
			t.Errorf("PATH should be preserved, got %q (%v)", val, ok)
		}
	})

	t.Run("claude api_key maps configured env var", func(t *testing.T) {
		env := claude.New("MY_ANTHROPIC_KEY").ChildEnv(base, provider.AuthAPIKey)
		if val, ok := provider.LookupEnvSlice(env, "ANTHROPIC_API_KEY"); !ok || val != "sk-ant-custom" {
			t.Errorf("ANTHROPIC_API_KEY = %q (%v), want sk-ant-custom", val, ok)
		}
	})

	t.Run("codex subscription strips API keys", func(t *testing.T) {
		env := codex.New("MY_OPENAI_KEY").ChildEnv(base, provider.AuthSubscription)
		if _, ok := provider.LookupEnvSlice(env, "CODEX_API_KEY"); ok {
			t.Errorf("CODEX_API_KEY should be removed in subscription mode")
		}
		if _, ok := provider.LookupEnvSlice(env, "OPENAI_API_KEY"); ok {
			t.Errorf("OPENAI_API_KEY should be removed in subscription mode")
		}
	})

	t.Run("codex api_key maps configured env var to CODEX_API_KEY", func(t *testing.T) {
		env := codex.New("MY_OPENAI_KEY").ChildEnv(base, provider.AuthAPIKey)
		if val, ok := provider.LookupEnvSlice(env, "CODEX_API_KEY"); !ok || val != "sk-openai-custom" {
			t.Errorf("CODEX_API_KEY = %q (%v), want sk-openai-custom", val, ok)
		}
		if _, ok := provider.LookupEnvSlice(env, "OPENAI_API_KEY"); ok {
			t.Errorf("OPENAI_API_KEY should be stripped so only CODEX_API_KEY is passed")
		}
	})

	t.Run("agy headless subscription strips API keys and routing override env vars", func(t *testing.T) {
		env := provider.HeadlessChildEnv(agy.New("MY_GEMINI_KEY"), base, provider.AuthSubscription)
		for _, k := range []string{
			"GEMINI_API_KEY",
			"GOOGLE_API_KEY",
			"GOOGLE_GEMINI_BASE_URL",
			"AGY_ADC_AUTH",
			"AGY_ACCOUNT",
			"AGY_BUSINESS_PAYGO_TIER",
			"ANTIGRAVITY_CONVERSATION_ID",
		} {
			if _, ok := provider.LookupEnvSlice(env, k); ok {
				t.Errorf("%s should be removed in subscription mode", k)
			}
		}
	})

	t.Run("agy headless api_key maps configured env var to GEMINI_API_KEY and strips overrides", func(t *testing.T) {
		env := provider.HeadlessChildEnv(agy.New("MY_GEMINI_KEY"), base, provider.AuthAPIKey)
		if val, ok := provider.LookupEnvSlice(env, "GEMINI_API_KEY"); !ok || val != "AIzaCustom" {
			t.Errorf("GEMINI_API_KEY = %q (%v), want AIzaCustom", val, ok)
		}
		for _, k := range []string{
			"GOOGLE_API_KEY",
			"GOOGLE_GEMINI_BASE_URL",
			"AGY_ADC_AUTH",
			"AGY_ACCOUNT",
			"AGY_BUSINESS_PAYGO_TIER",
			"ANTIGRAVITY_CONVERSATION_ID",
		} {
			if _, ok := provider.LookupEnvSlice(env, k); ok {
				t.Errorf("%s should be removed in api_key mode", k)
			}
		}
	})
}

func TestProviders_InteractiveMemoryAdapter(t *testing.T) {
	mem := provider.MemoryContext{
		RepoRoot:      "/repo",
		MemoryDir:     "/repo/.subcli/memory",
		MemoryFile:    "/repo/.subcli/memory/MEMORY.md",
		ProjectionDir: "/repo/.subcli/projections/test",
		InlinePrompt:  "Line 1\nLine \"2\"",
	}

	t.Run("claude respects user --settings override", func(t *testing.T) {
		c := claude.New("")
		args := c.InteractiveMemoryArgs(mem, []string{"--settings", `{"model":"opus"}`})
		for _, a := range args {
			if a == "--settings" {
				t.Errorf("claude should not inject --settings when user already supplied one: %v", args)
			}
		}
		env := c.InteractiveMemoryEnv([]string{"PATH=/usr/bin"}, mem)
		if v, ok := provider.LookupEnvSlice(env, "CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD"); !ok || v != "1" {
			t.Errorf("expected CLAUDE_CODE_ADDITIONAL_DIRECTORIES_CLAUDE_MD=1, got (%q, %v)", v, ok)
		}
	})

	t.Run("codex respects user developer_instructions override", func(t *testing.T) {
		x := codex.New("")
		args := x.InteractiveMemoryArgs(mem, []string{"-c", `developer_instructions="custom"`})
		for _, a := range args {
			if a == "-c" {
				t.Errorf("codex should not inject -c developer_instructions when user already supplied one: %v", args)
			}
		}
	})

	t.Run("agy returns --add-dir for projection directory", func(t *testing.T) {
		a := agy.New("")
		args := a.InteractiveMemoryArgs(mem, nil)
		want := []string{"--add-dir", mem.ProjectionDir}
		if !reflect.DeepEqual(args, want) {
			t.Errorf("agy.InteractiveMemoryArgs = %v, want %v", args, want)
		}
	})
}

func TestHeadlessPromptIsPositional(t *testing.T) {
	for _, p := range []provider.Provider{claude.New(""), codex.New("")} {
		for _, prompt := range []string{"- item", "--dangerously-skip-permissions", "review", "-"} {
			for _, session := range []string{"", "session-id"} {
				args, err := p.HeadlessArgv(provider.RunRequest{Prompt: prompt, ProviderSessionID: session})
				if err != nil {
					t.Fatal(err)
				}
				want := []string{prompt}
				if p.ID() == "codex" && session != "" {
					want = []string{session, prompt}
				}
				i := slices.Index(args, "--")
				if i < 0 || !slices.Equal(args[i+1:], want) {
					t.Errorf("%s args %q, want positional args %q after --", p.ID(), args, want)
				}
			}
		}
	}
}

func TestParseReportsMalformedLines(t *testing.T) {
	for _, tc := range []struct {
		p    provider.Provider
		line string
	}{
		{claude.New(""), "malformed"},
		{claude.New(""), `{"type":"result","usage":"wrong type"}`},
		{codex.New(""), "malformed"},
		{codex.New(""), `{"type":"turn.completed","usage":"wrong type"}`},
		{codex.New(""), `{"type":"item.completed","item":"wrong type"}`},
		{agy.New(""), "malformed"},
		{agy.New(""), `{"event":"result","result":"wrong type"}`},
		{agy.New(""), `{"event":"step_update","step_update":"wrong type"}`},
	} {
		evs, err := tc.p.Parse([]byte(tc.line))
		if err == nil || len(evs) != 1 || evs[0].Kind != event.Unknown || len(evs[0].Raw) == 0 {
			t.Errorf("%s.Parse(%q) = %v, %v; want unknown event and parse error", tc.p.ID(), tc.line, evs, err)
		}
	}
}

func TestValidateExtraArgsPermissionModes(t *testing.T) {
	for _, args := range [][]string{
		{"-a", "never"}, {"--ask-for-approval", "never"}, {"--ask-for-approval=never"},
		{"-anever"}, {"-a=never"}, {"--permission-mode", "dontAsk"}, {"--permission-mode=dontAsk"},
		{"--config", "approval_policy=never"}, {"-c", `approval_policy = "never"`},
		{"--config=approval_policy='never'"}, {"-capproval_policy=never"},
		{"-c", `approval_policy = "never" # policy`},
		{"-dangerously-skip-permissions"},
	} {
		if err := provider.ValidateExtraArgs(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	for _, args := range [][]string{{"-a", "on-request"}, {"--permission-mode", "plan"}, {"--model", "never"}} {
		if err := provider.ValidateExtraArgs(args); err != nil {
			t.Errorf("rejected %q: %v", args, err)
		}
	}
}

func TestTerminalProviderErrors(t *testing.T) {
	for _, tc := range []struct {
		p     provider.Provider
		line  string
		fatal bool
	}{
		{claude.New(""), `{"type":"result","subtype":"success","is_error":true}`, true},
		{codex.New(""), `{"type":"turn.failed","error":{"message":"failed"}}`, true},
		{codex.New(""), `{"type":"error","message":"retrying"}`, false},
		{codex.New(""), `{"type":"item.completed","item":{"type":"error","message":"warning"}}`, false},
		{agy.New(""), `{"event":"result","result":{"conversation_id":"c1","status":"ERROR","error":"failed"}}`, true},
	} {
		events, err := tc.p.Parse([]byte(tc.line))
		if err != nil || len(events) != 1 || events[0].Kind != event.Error || events[0].TerminalError != tc.fatal {
			t.Errorf("%s.Parse(%s) = %v, %v; want Error with TerminalError=%v", tc.p.ID(), tc.line, events, err, tc.fatal)
		}
	}
}
