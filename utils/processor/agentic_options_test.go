package processor

import (
	"testing"
	"time"
)

func TestAgenticOptionsTimeout(t *testing.T) {
	p := &Processor{}
	tests := []struct {
		name string
		loop *AgenticLoopConfig
		step *StepConfig
		want time.Duration
	}{
		{"provider default", &AgenticLoopConfig{}, nil, 0},
		{"loop value", &AgenticLoopConfig{ClaudeTimeoutSeconds: 60}, &StepConfig{}, time.Minute},
		{"step overrides loop", &AgenticLoopConfig{ClaudeTimeoutSeconds: 60}, &StepConfig{ClaudeTimeoutSeconds: 5}, 5 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := p.agenticOptions(tt.loop, tt.step).Timeout; got != tt.want {
				t.Fatalf("Timeout = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSendAgenticPromptPassesStepTimeout(t *testing.T) {
	fake := newFakeAgenticProvider()
	p := &Processor{variables: map[string]string{}}
	loop := &AgenticLoopConfig{AllowedPaths: []string{t.TempDir()}, ClaudeTimeoutSeconds: 60}
	p.setCurrentLoopStep(&Step{Name: "work", Config: StepConfig{ClaudeTimeoutSeconds: 3}})

	if _, err := p.sendAgenticPrompt(fake, fake, "claude-code", "do it", loop); err != nil {
		t.Fatalf("sendAgenticPrompt() error: %v", err)
	}
	calls := fake.Calls()
	if len(calls) != 1 {
		t.Fatalf("got %d calls, want 1", len(calls))
	}
	if calls[0].Opts.Timeout != 3*time.Second {
		t.Fatalf("Timeout = %v, want 3s", calls[0].Opts.Timeout)
	}
}

func TestAgenticOptionsPermissions(t *testing.T) {
	p := &Processor{}
	loop := &AgenticLoopConfig{PermissionMode: "dontAsk", DisallowedTools: []string{"Bash(rm:*)"}}
	opts := p.agenticOptions(loop, &StepConfig{})
	if opts.PermissionMode != "dontAsk" {
		t.Errorf("PermissionMode = %q, want dontAsk", opts.PermissionMode)
	}
	if len(opts.DisallowedTools) == 0 || opts.DisallowedTools[0] != "Bash(rm:*)" {
		t.Errorf("DisallowedTools = %v", opts.DisallowedTools)
	}
}
