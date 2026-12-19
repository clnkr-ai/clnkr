package providerfactory_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/clnkr-ai/clnkr"
	"github.com/clnkr-ai/clnkr/internal/providerfactory"
	"github.com/clnkr-ai/clnkr/internal/providers/providerconfig"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

type countingExecutor int

func (c *countingExecutor) Execute(context.Context, string, string) clnkr.CommandResult {
	(*c)++
	return clnkr.CommandResult{}
}

const limit = 1 << 20
const partialRead = -1

type providerCase struct {
	provider providerconfig.Provider
	api      providerconfig.ProviderAPI
	format   string
}

func (p providerCase) model(url string) providerfactory.Model {
	return providerfactory.NewModel(providerfactory.Config{
		Provider: p.provider, ProviderAPI: p.api, Model: "fixture", APIKey: "key", BaseURL: url,
	}, "sys")
}

func TestResponseSize(t *testing.T) {
	for _, p := range []providerCase{
		{
			provider: providerconfig.ProviderOpenAI,
			api:      providerconfig.ProviderAPIOpenAIChatCompletions,
			format:   `{"choices":[{"message":{"content":%q}}]}`,
		},
		{
			provider: providerconfig.ProviderOpenAI,
			api:      providerconfig.ProviderAPIOpenAIResponses,
			format:   `{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}`,
		},
		{
			provider: providerconfig.ProviderAnthropic,
			api:      providerconfig.ProviderAPIAuto,
			format:   `{"content":[{"type":"text","text":%q}],"stop_reason":"end_turn"}`,
		},
	} {
		t.Run(string(p.provider)+"/"+string(p.api), func(t *testing.T) {
			t.Run("oversized-command", p.checkCommand)
			for name, q := range queries(t, p.model("https://example.invalid")) {
				for _, status := range []int{200, 400, 429, 503} {
					for _, size := range []int{limit - 1, limit, limit + 1, partialRead} {
						t.Run(fmt.Sprintf("%s/%d/%d", name, status, size), func(t *testing.T) {
							p.checkResponse(t, q, status, size)
						})
					}
				}
			}
		})
	}
}

func (p providerCase) checkCommand(t *testing.T) {
	const act = `{"turn":{"type":"act","bash":{"commands":[{"command":"ls","workdir":null}]},"question":null,"summary":null,"reasoning":null}}`
	command := fmt.Sprintf(p.format, act)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, command+strings.Repeat(" ", limit-len(command))+"!")
	}))
	defer server.Close()
	var calls countingExecutor
	a := clnkr.NewAgent(p.model(server.URL), &calls, t.TempDir())
	a.MaxSteps = 1
	err := a.Run(t.Context(), "test")
	if err == nil || !strings.Contains(err.Error(), "exceeds") || calls != 0 {
		t.Fatalf("Run: %v, executions %d", err, calls)
	}
}

func queries(t *testing.T, m providerfactory.Model) map[string]func() error {
	msgs := []clnkr.Message{{Role: "user", Content: "hi"}}
	tests := map[string]func() error{"text": func() error {
		value, err := m.QueryText(t.Context(), msgs)
		if err != nil && value != "" {
			t.Error("partial text")
		}
		return err
	}}
	add := func(name string, query func(context.Context, []clnkr.Message) (clnkr.Response, error)) {
		tests[name] = func() error {
			r, err := query(t.Context(), msgs)
			if err != nil && (r.Turn != nil || r.Raw != "") {
				t.Error("partial response")
			}
			if err == nil && r.Turn == nil {
				t.Errorf("missing turn: %v", r.ProtocolErr)
			}
			return err
		}
	}
	add("query", m.Query)
	if f, ok := m.(clnkr.FinalSummaryModel); ok {
		add("final", f.QueryFinal)
	}
	return tests
}

func (p providerCase) checkResponse(t *testing.T, query func() error, status, size int) {
	const done = `{"turn":{"type":"done","summary":"ok","verification":{"status":"verified","checks":[{"command":"ls","outcome":"ok","evidence":"files"}]},"known_risks":[],"reasoning":null,"question":null,"bash":null}}`
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var bodies []*trackedBody
	http.DefaultTransport = transport(func(*http.Request) (*http.Response, error) {
		code := status
		if len(bodies) > 0 {
			code = 200
		}
		data := fmt.Sprintf(p.format, done)
		if code != 200 {
			data = `{"error":{"message":"PRIVATE"}}`
		}
		b := &trackedBody{
			Reader: strings.NewReader(data + strings.Repeat(" ", max(0, size-len(data)))),
		}
		if size == partialRead {
			b.Reader = io.MultiReader(b.Reader, iotest.ErrReader(io.ErrUnexpectedEOF))
		}
		bodies = append(bodies, b)
		return &http.Response{
			StatusCode:    code,
			Body:          b,
			ContentLength: 1,
			Header:        http.Header{"Retry-After": {"0"}},
		}, nil
	})
	err := query()
	retries := p.provider == providerconfig.ProviderOpenAI && (status == 429 || status == 503)
	want := 1
	if retries && size > 0 && size <= limit {
		want = 2
	}
	if len(bodies) != want {
		t.Fatalf("got %d attempts, want %d: %v", len(bodies), want, err)
	}
	for i, b := range bodies {
		if !b.closed {
			t.Errorf("body %d left open", i)
		}
	}
	switch {
	case size == partialRead:
		requireFailure(t, err, "unexpected EOF")
	case size > limit:
		requireFailure(t, err, "exceeds")
	case status != 200 && !retries:
		if err == nil || !strings.Contains(err.Error(), "PRIVATE") {
			t.Fatalf("missing status error: %v", err)
		}
	default:
		if err != nil {
			t.Fatal(err)
		}
	}
}

func requireFailure(t *testing.T, err error, reason string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), reason) ||
		strings.Contains(err.Error(), "PRIVATE") {
		t.Fatalf("want %q without excerpt, got %v", reason, err)
	}
}
