package processor

import (
	"fmt"
	"sync"

	"github.com/kris-hansen/comanda/utils/models"
)

// fakeAgenticCall records one call made to fakeAgenticProvider.
type fakeAgenticCall struct {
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
	respond func(call fakeAgenticCall) (string, error)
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
	return f.SendPromptAgenticWithOptions(model, prompt, allowedPaths, tools, workDir, models.AgenticOptions{})
}

func (f *fakeAgenticProvider) SendPromptAgenticWithOptions(model, prompt string, allowedPaths, tools []string, workDir string, opts models.AgenticOptions) (string, error) {
	call := fakeAgenticCall{Model: model, Prompt: prompt, AllowedPaths: allowedPaths, Tools: tools, WorkDir: workDir, Opts: opts}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	respond := f.respond
	f.mu.Unlock()
	if respond == nil {
		return "ok", nil
	}
	return respond(call)
}

func (f *fakeAgenticProvider) Calls() []fakeAgenticCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeAgenticCall(nil), f.calls...)
}
