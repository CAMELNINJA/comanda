package models

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtractClaudeCodeResult(t *testing.T) {
	// Realistic envelope from `claude --output-format json`. Includes a
	// `contextWindow` metadata field that previously triggered the loop's
	// context-exhaustion regex and caused premature exits.
	envelope := `{"type":"result","subtype":"success","is_error":false,"result":"## Iteration 2 Complete\n\nProgress made.","stop_reason":"end_turn","usage":{"contextWindow":200000,"input_tokens":44}}`

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "extracts result from JSON envelope",
			in:   envelope,
			want: "## Iteration 2 Complete\n\nProgress made.",
		},
		{
			name: "passes through plain text",
			in:   "just a plain reply",
			want: "just a plain reply",
		},
		{
			name: "passes through empty string",
			in:   "",
			want: "",
		},
		{
			name: "passes through malformed JSON",
			in:   `{"type":"result","result":`,
			want: `{"type":"result","result":`,
		},
		{
			name: "passes through envelope with empty result",
			in:   `{"type":"result","result":""}`,
			want: `{"type":"result","result":""}`,
		},
		{
			name: "tolerates leading whitespace",
			in:   "   " + envelope,
			want: "## Iteration 2 Complete\n\nProgress made.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractClaudeCodeResult(tt.in)
			if got != tt.want {
				t.Errorf("extractClaudeCodeResult(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestClaudeCodeProviderName(t *testing.T) {
	provider := NewClaudeCodeProvider()
	if provider.Name() != "claude-code" {
		t.Errorf("Expected provider name 'claude-code', got '%s'", provider.Name())
	}
}

func TestClaudeCodeSupportsModel(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name     string
		model    string
		expected bool
	}{
		{"base claude-code", "claude-code", true},
		{"claude-code-opus", "claude-code-opus", true},
		{"claude-code-sonnet", "claude-code-sonnet", true},
		{"claude-code-haiku", "claude-code-haiku", true},
		{"uppercase", "CLAUDE-CODE", true},
		{"mixed case", "Claude-Code", true},
		{"claude-code with custom model", "claude-code-custom", true},
		{"regular claude model", "claude-4-sonnet", false},
		{"openai model", "gpt-4o", false},
		{"empty string", "", false},
		{"partial match", "claude", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := provider.SupportsModel(tt.model)
			if result != tt.expected {
				t.Errorf("SupportsModel(%q) = %v, want %v", tt.model, result, tt.expected)
			}
		})
	}
}

func TestClaudeCodeBuildArgs(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name     string
		model    string
		contains []string
	}{
		{
			name:     "base model",
			model:    "claude-code",
			contains: []string{"--print"},
		},
		{
			name:     "opus variant",
			model:    "claude-code-opus",
			contains: []string{"--print", "--model", "opus"},
		},
		{
			name:     "sonnet variant",
			model:    "claude-code-sonnet",
			contains: []string{"--print", "--model", "sonnet"},
		},
		{
			name:     "haiku variant",
			model:    "claude-code-haiku",
			contains: []string{"--print", "--model", "haiku"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := provider.buildArgs(tt.model)
			for _, expected := range tt.contains {
				found := false
				for _, arg := range args {
					if arg == expected {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("buildArgs(%q) missing expected arg %q, got: %v", tt.model, expected, args)
				}
			}
		})
	}
}

func TestClaudeCodeSetVerbose(t *testing.T) {
	provider := NewClaudeCodeProvider()

	// Test setting verbose
	provider.SetVerbose(true)
	if !provider.verbose {
		t.Error("Expected verbose to be true")
	}

	provider.SetVerbose(false)
	if provider.verbose {
		t.Error("Expected verbose to be false")
	}
}

func TestClaudeCodeValidateModel(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name     string
		model    string
		expected bool
	}{
		{"claude-code", "claude-code", true},
		{"claude-code-opus", "claude-code-opus", true},
		{"claude-sonnet (not supported)", "claude-sonnet", false},
		{"gpt-4 (not supported)", "gpt-4", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := provider.ValidateModel(tt.model)
			if result != tt.expected {
				t.Errorf("ValidateModel(%q) = %v, want %v", tt.model, result, tt.expected)
			}
		})
	}
}

func TestIsClaudeCodeAvailable(t *testing.T) {
	// This test just ensures the function doesn't panic
	// The actual result depends on whether claude is installed
	available := IsClaudeCodeAvailable()
	t.Logf("Claude Code binary available: %v", available)
}

func TestClaudeCodeGetModelFlag(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name     string
		model    string
		expected string
	}{
		{"base claude-code", "claude-code", ""},
		{"opus", "claude-code-opus", "opus"},
		{"sonnet", "claude-code-sonnet", "sonnet"},
		{"haiku", "claude-code-haiku", "haiku"},
		{"pinned benchmark model", "claude-code-claude-sonnet-5-5", "claude-sonnet-5-5"},
		{"custom full model name", "claude-code-custom-model-123", "custom-model-123"},
		{"single word variant", "claude-code-test", ""},
		{"not claude-code model", "gpt-4", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := provider.getModelFlag(tt.model)
			if result != tt.expected {
				t.Errorf("getModelFlag(%q) = %q, want %q", tt.model, result, tt.expected)
			}
		})
	}
}

func TestClaudeCodeBuildArgsAgentic(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name            string
		model           string
		allowedPaths    []string
		tools           []string
		contains        []string
		notContains     []string
		checkAbsPaths   bool // Check that paths are resolved to absolute
		expectedPathCnt int  // Expected number of --add-dir flags
	}{
		{
			name:            "basic agentic call",
			model:           "claude-code-sonnet",
			allowedPaths:    []string{"./"},
			tools:           nil,
			contains:        []string{"-p", "--add-dir", "--permission-mode", "acceptEdits", "--allowedTools", "Read,Write,Edit,Glob,Grep,Bash", "--output-format", "json", "--model", "sonnet"},
			notContains:     []string{"--print", "--dangerously-skip-permissions"},
			checkAbsPaths:   true,
			expectedPathCnt: 1,
		},
		{
			name:            "with tool restrictions",
			model:           "claude-code",
			allowedPaths:    []string{"/tmp"},
			tools:           []string{"Read", "Bash"},
			contains:        []string{"-p", "--add-dir", "/tmp", "--permission-mode", "acceptEdits", "--allowedTools", "Read,Bash", "--output-format", "json"},
			notContains:     []string{"--print", "--model", "--dangerously-skip-permissions"},
			checkAbsPaths:   false, // /tmp is already absolute
			expectedPathCnt: 1,
		},
		{
			name:            "multiple paths",
			model:           "claude-code-opus",
			allowedPaths:    []string{"./src", "./tests"},
			tools:           nil,
			contains:        []string{"-p", "--add-dir", "--permission-mode", "acceptEdits", "--allowedTools", "Read,Write,Edit,Glob,Grep,Bash", "--output-format", "json"},
			notContains:     []string{"--print", "--dangerously-skip-permissions"},
			checkAbsPaths:   true,
			expectedPathCnt: 2,
		},
		{
			name:            "no allowed paths skips permission mode",
			model:           "claude-code",
			allowedPaths:    []string{},
			tools:           nil,
			contains:        []string{"-p", "--output-format", "json"},
			notContains:     []string{"--print", "--add-dir", "--dangerously-skip-permissions", "--permission-mode", "--allowedTools"},
			checkAbsPaths:   false,
			expectedPathCnt: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := provider.buildArgsAgentic(tt.model, tt.allowedPaths, tt.tools, AgenticOptions{})

			for _, expected := range tt.contains {
				found := false
				for _, arg := range args {
					if arg == expected {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("buildArgsAgentic() missing expected arg %q, got: %v", expected, args)
				}
			}

			for _, notExpected := range tt.notContains {
				for _, arg := range args {
					if arg == notExpected {
						t.Errorf("buildArgsAgentic() should not contain %q, got: %v", notExpected, args)
					}
				}
			}

			// Check that paths are resolved to absolute paths
			if tt.checkAbsPaths {
				addDirCount := 0
				for i, arg := range args {
					if arg == "--add-dir" && i+1 < len(args) {
						addDirCount++
						path := args[i+1]
						if !strings.HasPrefix(path, "/") {
							t.Errorf("buildArgsAgentic() path should be absolute, got: %q", path)
						}
					}
				}
				if addDirCount != tt.expectedPathCnt {
					t.Errorf("buildArgsAgentic() expected %d --add-dir flags, got %d", tt.expectedPathCnt, addDirCount)
				}
			}
		})
	}
}

func TestClaudeCodeBuildArgsAgenticPermissionMode(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name        string
		mode        string
		wantPair    []string
		notContains string
	}{
		{"default is acceptEdits", "", []string{"--permission-mode", "acceptEdits"}, "--dangerously-skip-permissions"},
		{"dontAsk", "dontAsk", []string{"--permission-mode", "dontAsk"}, "--dangerously-skip-permissions"},
		{"auto", "auto", []string{"--permission-mode", "auto"}, "--dangerously-skip-permissions"},
		{"explicit bypass", "bypassPermissions", []string{"--dangerously-skip-permissions"}, "--permission-mode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := provider.buildArgsAgentic("claude-code", []string{"/tmp"}, nil, AgenticOptions{PermissionMode: tt.mode})
			if !containsSequence(args, tt.wantPair) {
				t.Errorf("args %v missing %v", args, tt.wantPair)
			}
			for _, arg := range args {
				if arg == tt.notContains {
					t.Errorf("args %v must not contain %q", args, tt.notContains)
				}
			}
		})
	}
}

func TestClaudeCodeBuildArgsAgenticDisallowedToolsLast(t *testing.T) {
	provider := NewClaudeCodeProvider()
	deny := []string{"Bash(git push:*)", "Bash(git commit:*)"}
	args := provider.buildArgsAgentic("claude-code-sonnet", []string{"/tmp"}, nil, AgenticOptions{DisallowedTools: deny})

	tail := append([]string{"--disallowedTools"}, deny...)
	if len(args) < len(tail) {
		t.Fatalf("args too short: %v", args)
	}
	got := args[len(args)-len(tail):]
	for i := range tail {
		if got[i] != tail[i] {
			t.Fatalf("variadic --disallowedTools must be last; args = %v", args)
		}
	}
}

func TestClaudeCodeRejectsUnknownPermissionMode(t *testing.T) {
	provider := NewClaudeCodeProvider()
	provider.binaryPath = "/nonexistent/claude"
	dir := t.TempDir()
	_, err := provider.SendPromptAgenticWithOptions("claude-code", "x", []string{dir}, nil, dir, AgenticOptions{PermissionMode: "plan"})
	if err == nil || !strings.Contains(err.Error(), "invalid permission_mode") {
		t.Fatalf("error = %v, want invalid permission_mode", err)
	}
}

// containsSequence reports whether want appears in args as consecutive items.
func containsSequence(args, want []string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		match := true
		for j := range want {
			if args[i+j] != want[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func TestClaudeCodeExecuteCommandSendsLargePromptOnStdin(t *testing.T) {
	dir := t.TempDir()
	binaryPath := filepath.Join(dir, "fake-claude")
	if err := os.WriteFile(binaryPath, []byte("#!/bin/sh\n[ \"$#\" -eq 1 ] && [ \"$1\" = \"-p\" ] || exit 2\ncat\n"), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	provider := NewClaudeCodeProvider()
	provider.binaryPath = binaryPath
	prompt := strings.Repeat("x", 300_000)

	got, err := provider.executeCommand([]string{"-p"}, prompt, "", 0)
	if err != nil {
		t.Fatalf("executeCommand() error: %v", err)
	}
	if got != prompt {
		t.Fatalf("executeCommand() returned %d bytes, want %d", len(got), len(prompt))
	}
}

func TestClaudeCodeExecuteCommandTimeout(t *testing.T) {
	// The fake claude forks a child that keeps the output pipes open, as real
	// claude does with tool subprocesses. Killing only the parent must not let
	// Wait block on those pipes.
	dir := t.TempDir()
	binaryPath := filepath.Join(dir, "fake-claude")
	if err := os.WriteFile(binaryPath, []byte("#!/bin/sh\nsleep 120\n"), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	oldDelay := claudeCodeWaitDelay
	claudeCodeWaitDelay = 500 * time.Millisecond
	t.Cleanup(func() { claudeCodeWaitDelay = oldDelay })

	provider := NewClaudeCodeProvider()
	provider.binaryPath = binaryPath

	start := time.Now()
	_, err := provider.executeCommand([]string{"-p"}, "prompt", "", time.Second)
	elapsed := time.Since(start)

	if !errors.Is(err, ErrClaudeCodeTimeout) {
		t.Fatalf("executeCommand() error = %v, want ErrClaudeCodeTimeout", err)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("executeCommand() returned after %v, want about 1s", elapsed)
	}
	if isRetryableClaudeError(err) {
		t.Fatalf("timeout error must not be retried: %v", err)
	}
}

func TestClaudeCodeAgenticTimeoutIsNotRetried(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "calls")
	binaryPath := filepath.Join(dir, "fake-claude")
	script := "#!/bin/sh\necho x >> '" + counter + "'\nexec sleep 120\n"
	if err := os.WriteFile(binaryPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	provider := NewClaudeCodeProvider()
	provider.binaryPath = binaryPath

	_, err := provider.SendPromptAgenticWithOptions("claude-code", "prompt", []string{dir}, nil, dir,
		AgenticOptions{Timeout: time.Second})
	if !errors.Is(err, ErrClaudeCodeTimeout) {
		t.Fatalf("SendPromptAgenticWithOptions() error = %v, want ErrClaudeCodeTimeout", err)
	}
	data, readErr := os.ReadFile(counter)
	if readErr != nil {
		t.Fatalf("read call counter: %v", readErr)
	}
	if calls := strings.Count(string(data), "x"); calls != 1 {
		t.Fatalf("claude invoked %d times, want 1 (timeouts must not be retried)", calls)
	}
}

func TestFormatClaudeCommandErrorUsesJSONStdout(t *testing.T) {
	err := formatClaudeCommandError(
		fmt.Errorf("exit status 1"),
		`{"type":"result","is_error":true,"api_error_status":401,"result":"Failed to authenticate"}`,
		"",
	)
	if got, want := err.Error(), "claude command failed: exit status 1: API error 401: Failed to authenticate"; got != want {
		t.Fatalf("formatClaudeCommandError() = %q, want %q", got, want)
	}
}

func TestFormatClaudeCommandErrorFallsBackToStderr(t *testing.T) {
	err := formatClaudeCommandError(fmt.Errorf("exit status 1"), "", "permission denied\n")
	if got, want := err.Error(), "claude command failed: exit status 1: permission denied"; got != want {
		t.Fatalf("formatClaudeCommandError() = %q, want %q", got, want)
	}
}

func TestClaudeCodeSendPromptAgenticPathValidation(t *testing.T) {
	provider := NewClaudeCodeProvider()

	tests := []struct {
		name          string
		allowedPaths  []string
		expectError   bool
		errorContains string
	}{
		{
			name:         "valid path",
			allowedPaths: []string{"."},
			expectError:  false,
		},
		{
			name:          "invalid path",
			allowedPaths:  []string{"/nonexistent/path/that/does/not/exist"},
			expectError:   true,
			errorContains: "do not exist",
		},
		{
			name:          "mixed valid and invalid",
			allowedPaths:  []string{".", "/nonexistent/path"},
			expectError:   true,
			errorContains: "do not exist",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := provider.SendPromptAgentic("claude-code", "test", tt.allowedPaths, nil, "")
			if tt.expectError {
				if err == nil {
					t.Errorf("SendPromptAgentic() expected error, got nil")
				} else if tt.errorContains != "" && !strings.Contains(err.Error(), tt.errorContains) {
					t.Errorf("SendPromptAgentic() error = %v, want error containing %q", err, tt.errorContains)
				}
			}
			// Note: valid paths may still fail if claude binary not found, that's ok
		})
	}
}

func TestResolvePath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantAbs  bool
		wantHome bool // Should start with home directory
	}{
		{
			name:     "tilde expansion",
			input:    "~/test",
			wantAbs:  true,
			wantHome: true,
		},
		{
			name:     "tilde only",
			input:    "~",
			wantAbs:  true,
			wantHome: true,
		},
		{
			name:     "relative path",
			input:    "./src",
			wantAbs:  true,
			wantHome: false,
		},
		{
			name:     "dot only",
			input:    ".",
			wantAbs:  true,
			wantHome: false,
		},
		{
			name:     "absolute path",
			input:    "/tmp/test",
			wantAbs:  true,
			wantHome: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := resolvePath(tt.input)

			if tt.wantAbs && !strings.HasPrefix(result, "/") {
				t.Errorf("resolvePath(%q) = %q, want absolute path", tt.input, result)
			}

			if tt.wantHome {
				home, _ := os.UserHomeDir()
				if !strings.HasPrefix(result, home) {
					t.Errorf("resolvePath(%q) = %q, want path starting with %q", tt.input, result, home)
				}
			}
		})
	}
}

func TestAgenticResultFromStdout(t *testing.T) {
	// Real shape of `claude -p --output-format json --json-schema ...`.
	stdout := `{"type":"result","subtype":"success","is_error":false,"result":"done","session_id":"bbc8",` +
		`"total_cost_usd":0.0064,"structured_output":{"gaps":[]},"num_turns":2,"permission_denials":[{"tool_name":"Bash"}]}`
	got := agenticResultFromStdout(stdout)
	if got.Text != "done" || got.SessionID != "bbc8" || got.CostUSD != 0.0064 || got.NumTurns != 2 || got.IsError {
		t.Fatalf("unexpected result: %+v", got)
	}
	if got.PermissionDenials != 1 || got.Subtype != "success" {
		t.Fatalf("denials/subtype = %d/%q", got.PermissionDenials, got.Subtype)
	}
	if string(got.StructuredOutput) != `{"gaps":[]}` {
		t.Fatalf("StructuredOutput = %s", got.StructuredOutput)
	}

	plain := agenticResultFromStdout("plain text")
	if plain.Text != "plain text" || plain.CostUSD != 0 || plain.StructuredOutput != nil {
		t.Fatalf("plain output: %+v", plain)
	}
}

func TestClaudeCodeAgenticReportsCostOfFailedCall(t *testing.T) {
	dir := t.TempDir()
	binaryPath := filepath.Join(dir, "fake-claude")
	script := "#!/bin/sh\ncat >/dev/null\n" +
		`echo '{"type":"result","subtype":"error_max_budget_usd","is_error":true,"result":"","session_id":"s1","total_cost_usd":0.05}'` +
		"\nexit 1\n"
	if err := os.WriteFile(binaryPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	provider := NewClaudeCodeProvider()
	provider.binaryPath = binaryPath

	result, err := provider.SendPromptAgenticWithOptions("claude-code", "x", []string{dir}, nil, dir, AgenticOptions{})
	if err == nil {
		t.Fatal("expected error")
	}
	if result == nil || result.CostUSD != 0.05 || result.SessionID != "s1" || result.Subtype != "error_max_budget_usd" {
		t.Fatalf("result = %+v, want cost 0.05, session s1", result)
	}
}

func TestClaudeCodeAgenticIsErrorWithZeroExit(t *testing.T) {
	dir := t.TempDir()
	binaryPath := filepath.Join(dir, "fake-claude")
	script := "#!/bin/sh\ncat >/dev/null\n" +
		`echo '{"type":"result","subtype":"error_during_execution","is_error":true,"result":"boom","session_id":"s2","total_cost_usd":0.01}'` + "\n"
	if err := os.WriteFile(binaryPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	provider := NewClaudeCodeProvider()
	provider.binaryPath = binaryPath

	result, err := provider.SendPromptAgenticWithOptions("claude-code", "x", []string{dir}, nil, dir, AgenticOptions{})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error = %v, want claude reported error with boom", err)
	}
	if result == nil || result.CostUSD != 0.01 || !result.IsError {
		t.Fatalf("result = %+v", result)
	}
}

func TestClaudeCodeBuildArgsAgenticMaxBudget(t *testing.T) {
	provider := NewClaudeCodeProvider()
	args := provider.buildArgsAgentic("claude-code", []string{"/tmp"}, nil, AgenticOptions{MaxBudgetUSD: 0.0249999})
	if !containsSequence(args, []string{"--max-budget-usd", "0.0249"}) {
		t.Fatalf("args %v missing --max-budget-usd 0.0249", args)
	}
	args = provider.buildArgsAgentic("claude-code", []string{"/tmp"}, nil, AgenticOptions{})
	for _, arg := range args {
		if arg == "--max-budget-usd" {
			t.Fatalf("no budget set but args contain --max-budget-usd: %v", args)
		}
	}
}

func TestClaudeCodeBuildArgsAgenticJSONSchema(t *testing.T) {
	provider := NewClaudeCodeProvider()
	schema := `{"type":"object"}`
	args := provider.buildArgsAgentic("claude-code", []string{"/tmp"}, nil, AgenticOptions{JSONSchema: schema, DisallowedTools: []string{"Edit"}})
	if !containsSequence(args, []string{"--json-schema", schema}) {
		t.Fatalf("args %v missing --json-schema", args)
	}
	if args[len(args)-2] != "--disallowedTools" {
		t.Fatalf("--disallowedTools must stay last: %v", args)
	}
}

func TestClaudeCodeBuildArgsAgenticAgent(t *testing.T) {
	provider := NewClaudeCodeProvider()
	args := provider.buildArgsAgentic("claude-code", []string{"/tmp"}, nil, AgenticOptions{Agent: "reviewer"})
	if !containsSequence(args, []string{"--agent", "reviewer"}) {
		t.Fatalf("args %v missing --agent reviewer", args)
	}
	for _, arg := range args {
		if arg == "--model" {
			t.Fatalf("plain claude-code with an agent must not pass --model: %v", args)
		}
	}
	args = provider.buildArgsAgentic("claude-code-sonnet", []string{"/tmp"}, nil, AgenticOptions{Agent: "reviewer"})
	if !containsSequence(args, []string{"--model", "sonnet"}) {
		t.Fatalf("an explicit model variant still overrides the agent's: %v", args)
	}
}
