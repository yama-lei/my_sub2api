package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/qoder"
)

func TestQoderForwardQueueReturns429BeforeStreamStarts(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			s := NewQoderService(nil, nil, nil)
			account := &Account{Platform: PlatformQoder, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "test", "user_id": "test"}}
			s.clientFactory = func(string) (*qoder.Client, error) {
				return &qoder.Client{GatewayURL: qoder.Gateway, HTTP: qoderMockDoer(func(req *http.Request) (*http.Response, error) {
					body := `{"chat":[{"key":"qfmodel","display_name":"Qwen3.8-Flash","enable":true}]}`
					if req.Method == http.MethodPost {
						body = "data: " + `{"statusCodeValue":403,"headers":{"Retry-After":["30"]},"body":"{\"code\":\"10605\",\"message\":\"queued\"}"}` + "\n\n"
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}, nil
			}
			resp, err := s.Forward(context.Background(), account, []byte(`{"model":"qwen3.8-flash","messages":[{"role":"user","content":"OK"}]}`), stream)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			var body map[string]map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "30" || body["error"]["code"] != "10605" || body["error"]["type"] != "rate_limit_error" {
				t.Fatalf("queue response lost: %d %v %v", resp.StatusCode, resp.Header, body)
			}
		})
	}
}

func TestQoderForwardRefreshesModelsOnMissAndSetsResolvedModelHeader(t *testing.T) {
	s := NewQoderService(nil, nil, nil)
	account := &Account{Platform: PlatformQoder, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "test", "user_id": "test"}}
	modelCalls := 0
	s.clientFactory = func(string) (*qoder.Client, error) {
		return &qoder.Client{GatewayURL: qoder.Gateway, HTTP: qoderMockDoer(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodGet {
				modelCalls++
				if modelCalls == 1 {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"app":[{"key":"qfmodel","display_name":"Qwen3.8-Flash","enable":true}]}`))}, nil
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"app":[{"key":"qfmodel","display_name":"Qwen3.8-Flash","enable":true},{"key":"mmodel","display_name":"MiniMax-M4","enable":true}]}`))}, nil
			}
			sse := `data: {"statusCodeValue":200,"body":"{\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}"}` + "\n\n" +
				`data: {"statusCodeValue":200,"body":"[DONE]"}` + "\n\n"
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sse))}, nil
		})}, nil
	}
	// 先预热旧缓存（不含 MiniMax-M4）
	if _, err := s.Models(context.Background(), account); err != nil {
		t.Fatal(err)
	}
	// 使用内部 key mmodel 请求新上线模型，应自动强制刷新目录并把解析后的标准名写入 X-Qoder-Resolved-Model
	resp, err := s.Forward(context.Background(), account, []byte(`{"model":"mmodel","messages":[{"role":"user","content":"hi"}]}`), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if modelCalls != 2 {
		t.Fatalf("expected 2 model list calls (cache miss refresh), got %d", modelCalls)
	}
	if got := resp.Header.Get(qoderResolvedModelHeader); got != "minimax-m4" {
		t.Fatalf("expected resolved model header minimax-m4, got %q", got)
	}
}
