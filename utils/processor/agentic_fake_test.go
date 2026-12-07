package processor

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/kris-hansen/comanda/utils/config"
	"github.com/kris-hansen/comanda/utils/models"
)

// fakeAgenticCall records one call made to fakeAgenticProvider.
type fakeAgenticCall struct {
	Index        int // 0-based call number
	Model        string
	Prompt       string
	AllowedPaths []string
	Tools        []string
	WorkDir      string
	Opts         models.AgenticOptions
}

// fakeAgenticProvider is an AgenticOptionsProvider for processor tests. Each
// call is recorded; respond (if set) produces the reply.
type fakeAgenticProvider struct {
	mu      sync.Mutex
	name    string
	calls   []fakeAgenticCall
	respond func(call fakeAgenticCall) (*models.AgenticResult, error)
}

var (
	_ models.AgenticProvider        = (*fakeAgenticProvider)(nil)
	_ models.AgenticOptionsProvider = (*fakeAgenticProvider)(nil)
)

func newFakeAgenticProvider() *fakeAgenticProvider {
	return &fakeAgenticProvider{name: "claude-code"}
}

func (f *fakeAgenticProvider) Name() string                    { return f.name }
func (f *fakeAgenticProvider) SupportsModel(model string) bool { return true }
func (f *fakeAgenticProvider) Configure(apiKey string) error   { return nil }
func (f *fakeAgenticProvider) SetVerbose(verbose bool)         {}
func (f *fakeAgenticProvider) ValidateModel(model string) bool { return true }
func (f *fakeAgenticProvider) SendPrompt(model, prompt string) (string, error) {
	return "", fmt.Errorf("fakeAgenticProvider: SendPrompt not expected")
}
func (f *fakeAgenticProvider) SendPromptWithFile(model, prompt string, file models.FileInput) (string, error) {
	return "", fmt.Errorf("fakeAgenticProvider: SendPromptWithFile not expected")
}

func (f *fakeAgenticProvider) SendPromptAgentic(model, prompt string, allowedPaths, tools []string, workDir string) (string, error) {
	result, err := f.SendPromptAgenticWithOptions(model, prompt, allowedPaths, tools, workDir, models.AgenticOptions{})
	if err != nil {
		return "", err
	}
	return result.Text, nil
}

func (f *fakeAgenticProvider) SendPromptAgenticWithOptions(model, prompt string, allowedPaths, tools []string, workDir string, opts models.AgenticOptions) (*models.AgenticResult, error) {
	f.mu.Lock()
	call := fakeAgenticCall{Index: len(f.calls), Model: model, Prompt: prompt, AllowedPaths: allowedPaths, Tools: tools, WorkDir: workDir, Opts: opts}
	f.calls = append(f.calls, call)
	respond := f.respond
	f.mu.Unlock()
	if respond == nil {
		return &models.AgenticResult{Text: "ok"}, nil
	}
	return respond(call)
}

// useFakeAgenticProvider routes claude-code* models to fake for the test.
func useFakeAgenticProvider(t *testing.T, fake *fakeAgenticProvider) {
	t.Helper()
	original := models.DetectProvider
	models.DetectProvider = func(modelName string) models.Provider {
		if strings.HasPrefix(modelName, "claude-code") {
			return fake
		}
		return original(modelName)
	}
	t.Cleanup(func() { models.DetectProvider = original })
}

// newLoopTestProcessor returns a processor able to run agentic loops in dir.
func newLoopTestProcessor(t *testing.T, fake *fakeAgenticProvider) *Processor {
	t.Helper()
	useFakeAgenticProvider(t, fake)
	t.Setenv("HOME", t.TempDir()) // loop state lives under ~/.comanda
	p := NewProcessor(&DSLConfig{}, createTestEnvConfig(), &config.ServerConfig{}, false, "")
	p.providers["claude-code"] = fake
	return p
}

func (f *fakeAgenticProvider) Calls() []fakeAgenticCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeAgenticCall(nil), f.calls...)
}
