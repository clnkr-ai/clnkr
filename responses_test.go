package clnkr_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clnkr-ai/clnkr"
)

const completed = `{"turn":{"type":"done","summary":"ok","verification":{"status":"verified","checks":[{"command":"ls","outcome":"ok","evidence":"files"}]},"known_risks":[],"reasoning":null,"question":null,"bash":null}}`

func respond(w http.ResponseWriter, turn string) {
	_, _ = fmt.Fprintf(
		w,
		`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}`,
		turn,
	)
}

func TestNewResponsesModelInvalidOptions(t *testing.T) {
	for _, opts := range []clnkr.ResponsesOptions{
		{BaseURL: "/relative", Model: "gpt-5"},
		{BaseURL: "https://:443", Model: "gpt-5"},
		{BaseURL: "file://host", Model: "gpt-5"},
		{BaseURL: "https://host", Model: " "},
		{BaseURL: "https://host", Model: "gpt-5.4-pro"},
		{BaseURL: "https://host", Model: "gpt-5", ReasoningEffort: "invalid"},
		{BaseURL: "https://host", Model: "gpt-4.1", ReasoningEffort: "high"},
	} {
		opts.APIKey = "private"
		if m, e := clnkr.NewResponsesModel(
			opts,
		); m != nil || e == nil || strings.Contains(e.Error(), "private") ||
			strings.Contains(e.Error(), opts.BaseURL) {
			t.Fatalf("invalid configuration: %v %v", m, e)
		}
	}
}

func TestNewResponsesModel(t *testing.T) {
	for _, effort := range []string{"", "auto", " HIGH "} {
		t.Run(effort, func(t *testing.T) {
			requests := make(chan string, 3)
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/v1/responses" ||
						r.Header.Get("Authorization") != "Bearer key" {
						t.Error("endpoint or credential")
					}
					data, _ := io.ReadAll(r.Body)
					requests <- string(data)
					if strings.Contains(string(data), `"tools"`) {
						_, _ = io.WriteString(
							w,
							`{"output":[{"type":"reasoning","id":"rs","summary":[],"encrypted_content":"opaque"},{"type":"function_call","call_id":"call_1","name":"bash","arguments":"{\"command\":\"pwd\",\"workdir\":null}","status":"completed"}]}`,
						)
					} else {
						respond(w, completed)
					}
				}),
			)
			defer server.Close()
			m, err := clnkr.NewResponsesModel(
				clnkr.ResponsesOptions{
					BaseURL:         server.URL + "/v1",
					APIKey:          "key",
					Model:           "gpt-5",
					SystemPrompt:    "prompt",
					ReasoningEffort: effort,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			res, err := m.Query(t.Context(), nil)
			if err != nil || len(res.BashToolCalls) != 1 || res.BashToolCalls[0].ID != "call_1" {
				t.Fatalf("%+v %v", res, err)
			}
			_, err = m.Query(
				t.Context(),
				[]clnkr.Message{
					{
						Role:           "assistant",
						BashToolCalls:  res.BashToolCalls,
						ProviderReplay: res.ProviderReplay,
					},
					{
						Role:           "user",
						BashToolResult: &clnkr.BashToolResult{ID: "call_1", Content: "output"},
					},
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			final, err := m.(clnkr.FinalSummaryModel).QueryFinal(t.Context(), nil)
			if err != nil || final.Turn == nil {
				t.Fatalf("%+v %v", final, err)
			}
			for i := range 3 {
				body := <-requests
				checkResponsesRequest(t, body, i, effort)
			}
		})
	}
}

func TestNewResponsesModelCancellation(t *testing.T) {
	for _, status := range []int{200, 429} {
		ctx, cancel := context.WithCancel(t.Context())
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(status)
			w.(http.Flusher).Flush()
			time.AfterFunc(50*time.Millisecond, cancel)
			if status == 200 {
				<-r.Context().Done()
			}
		}))
		m, e := clnkr.NewResponsesModel(clnkr.ResponsesOptions{BaseURL: server.URL, Model: "gpt-5"})
		if e != nil {
			t.Fatal(e)
		}
		_, e = m.Query(ctx, nil)
		cancel()
		server.Close()
		if !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	}
}

type answerPolicy struct{ clnkr.FullSendPolicy }

func (answerPolicy) Clarify(_ context.Context, q string) (string, error) {
	if q != "How many?" {
		return "", fmt.Errorf("unexpected question %q", q)
	}
	return "Two adults", nil
}

func TestSuggestedReplies(t *testing.T) {
	requests := make(chan string, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		requests <- string(data)
		if strings.Contains(string(data), "Two adults") {
			respond(w, completed)
			return
		}
		respond(
			w,
			`{"turn":{"type":"clarify","question":"How many?","choices":[" Two ",23,"Two",null,"Four"],"bash":null,"summary":null,"reasoning":null}}`,
		)
	}))
	defer server.Close()
	m, e := clnkr.NewResponsesModel(
		clnkr.ResponsesOptions{BaseURL: server.URL, Model: "gpt-5", SuggestedReplies: true},
	)
	if e != nil {
		t.Fatal(e)
	}
	a := clnkr.NewAgent(m, nil, t.TempDir())
	a.ActProtocol = clnkr.ActProtocolToolCalls
	var choices []string
	a.Notify = func(event clnkr.Event) {
		if r, ok := event.(clnkr.EventResponse); ok {
			if q, ok := r.Turn.(*clnkr.ClarifyTurn); ok {
				choices = q.Choices
			}
		}
	}
	if e := a.RunWithPolicy(t.Context(), "book", answerPolicy{}); e != nil {
		t.Fatal(e)
	}
	first, second := <-requests, <-requests
	if strings.Join(choices, ",") != "Two,Four" || strings.Count(first, `"choices"`) != 2 ||
		strings.Count(second, "Two adults") != 1 ||
		!strings.Contains(second, `\"choices\":[\"Two\",\"Four\"]`) {
		t.Fatalf("%v %s %s", choices, first, second)
	}
}

func TestModelQueryEventsDuringRetry(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		respond(w, completed)
	}))
	defer server.Close()
	m, e := clnkr.NewResponsesModel(clnkr.ResponsesOptions{BaseURL: server.URL, Model: "gpt-5"})
	if e != nil {
		t.Fatal(e)
	}
	a := clnkr.NewAgent(m, nil, t.TempDir())
	var events string
	a.Notify = func(event clnkr.Event) {
		switch event.(type) {
		case clnkr.EventModelQueryStart:
			events += "start "
		case clnkr.EventModelQueryDone:
			events += "done "
		case clnkr.EventResponse:
			events += "response"
		}
	}
	if _, e := a.Step(
		t.Context(),
	); e != nil || attempts.Load() != 2 ||
		events != "start done response" {
		t.Fatal(e, attempts.Load(), events)
	}
}

func checkResponsesRequest(t *testing.T, body string, i int, effort string) {
	t.Helper()
	if strings.Contains(body, `"choices"`) ||
		!strings.Contains(body, `"instructions":"prompt"`) ||
		strings.Contains(body, `"name":"bash"`) != (i < 2) ||
		strings.Contains(body, `"clarify"`) != (i < 2) ||
		strings.Contains(body, `"reasoning":{"effort"`) != (effort == " HIGH ") ||
		effort == " HIGH " && !strings.Contains(body, `"effort":"high"`) {
		t.Fatal(body)
	}
	if i == 1 &&
		(!strings.Contains(body, "opaque") || !strings.Contains(body, "function_call_output") || strings.Count(body, `"call_id":"call_1"`) != 2) {
		t.Fatal(body)
	}
}

func TestResponsesTransportErrorOmitsURL(t *testing.T) {
	model, err := clnkr.NewResponsesModel(clnkr.ResponsesOptions{
		BaseURL: "https://example.invalid/v1?token=PRIVATE",
		Model:   "gpt-5",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = model.Query(ctx, nil)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "PRIVATE") ||
		strings.Contains(err.Error(), "example.invalid") {
		t.Fatalf("expected cancellation without the endpoint or token, got %v", err)
	}
}
