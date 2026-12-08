package qoder

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type testDoer func(*http.Request) (*http.Response, error)

func (f testDoer) Do(req *http.Request) (*http.Response, error) { return f(req) }

func TestQoderPKCEAndVerifierIsNotSerialized(t *testing.T) {
	session, err := BeginDeviceSession()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(session.AuthURL)
	hash := sha256.Sum256([]byte(session.Verifier))
	if u.Query().Get("challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) {
		t.Fatal("PKCE 校验串不匹配")
	}
	raw, _ := json.Marshal(session)
	if strings.Contains(string(raw), session.Verifier) {
		t.Fatal("秘密校验串进入了公开响应")
	}
}
func TestQoderSignatureBindsEncodedBodyAndPath(t *testing.T) {
	credentials := Credentials{AccessToken: "测试访问令牌", RefreshToken: "测试续期令牌", UserID: "测试用户", MachineID: "测试实例", MachineType: "测试类型", MachineToken: "测试机器令牌"}
	body := Encode([]byte(`{"messages":[{"role":"user","content":"你好"}]}`))
	h, err := SignHeaders(credentials, ChatPath, body)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(strings.TrimPrefix(h.Get("Authorization"), "Bearer COSY."), ".")
	if len(parts) != 2 {
		t.Fatal("认证格式错误")
	}
	digest := md5.Sum([]byte(strings.Join([]string{parts[0], h.Get("cosy-key"), h.Get("cosy-date"), body, strings.TrimPrefix(ChatPath, "/algo")}, "\n")))
	if parts[1] != hex.EncodeToString(digest[:]) {
		t.Fatal("签名没有使用实际编码正文")
	}
	key, err := base64.StdEncoding.DecodeString(h.Get("cosy-key"))
	if err != nil || len(key) != 128 {
		t.Fatal("RSA 包裹格式错误")
	}
}
func TestQoderRefreshAcceptsActualDeviceTokenField(t *testing.T) {
	client := &Client{OpenAPIURL: OpenAPI, HTTP: testDoer(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/v1/deviceToken/refresh" {
			t.Fatalf("续期路径错误：%s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"device_token":"新访问令牌","refresh_token":"新续期令牌","expires_at":"2027-01-01T00:00:00Z"}`))}, nil
	})}
	updated, err := client.Refresh(context.Background(), Credentials{AccessToken: "旧访问令牌", RefreshToken: "旧续期令牌", UserID: "保持身份"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.AccessToken != "新访问令牌" || updated.RefreshToken != "新续期令牌" || updated.UserID != "保持身份" {
		t.Fatal("续期字段或身份被覆盖")
	}
}
func TestQoderStreamDetectsBusinessErrorsAndTruncation(t *testing.T) {
	cases := []string{"data: {\"statusCodeValue\":401,\"body\":\"{}\"}\n\n", "data: {\"body\":\"{\\\"choices\\\":[{\\\"delta\\\":{\\\"content\\\":\\\"未结束\\\"}}]}\"}\n\n"}
	for _, input := range cases {
		if err := ReadChunks(strings.NewReader(input), func(map[string]any) error { return nil }); err == nil {
			t.Fatal("错误流被当成成功")
		}
	}
}
func TestQoderToolArgumentsMergeAcrossInterleavedIndices(t *testing.T) {
	var first, second map[string]any
	_ = json.Unmarshal([]byte(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":2,"id":"第二个","function":{"name":"clock","arguments":"{"}},{"index":0,"id":"第一个","function":{"name":"weather","arguments":"{\"city\":"}}]}}]}`), &first)
	_ = json.Unmarshal([]byte(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"南京\"}"}},{"index":2,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}`), &second)
	collector := &Collector{}
	if err := collector.Add(first); err != nil {
		t.Fatal(err)
	}
	if err := collector.Add(second); err != nil {
		t.Fatal(err)
	}
	result := collector.Completion("qwen3.8-flash")
	choices, ok := result["choices"].([]any)
	if !ok || len(choices) == 0 {
		t.Fatalf("unexpected choices payload: %T", result["choices"])
	}
	firstChoice, ok := choices[0].(map[string]any)
	if !ok {
		t.Fatalf("unexpected choice payload: %T", choices[0])
	}
	message, ok := firstChoice["message"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected message payload: %T", firstChoice["message"])
	}
	calls, ok := message["tool_calls"].([]any)
	if !ok {
		t.Fatalf("unexpected tool_calls payload: %T", message["tool_calls"])
	}
	if len(calls) != 2 {
		t.Fatal("非连续索引的工具调用被丢弃")
	}
	firstCall, ok := calls[0].(map[string]any)
	if !ok {
		t.Fatalf("unexpected call payload: %T", calls[0])
	}
	firstFunction, ok := firstCall["function"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected function payload: %T", firstCall["function"])
	}
	if firstFunction["arguments"] != `{"city":"南京"}` {
		t.Fatal("分段参数合并错误")
	}
	if (ToolConstraint{Single: true}).Validate(collector) == nil {
		t.Fatal("禁止并行约束没有执行")
	}
}
func TestQoderZeroSeedIsExplicitlyRejected(t *testing.T) {
	_, err := PrepareChat([]byte(`{"messages":[{"role":"user","content":"你好"}],"seed":0}`), Model{Key: "qfmodel"})
	if err == nil {
		t.Fatal("seed=0 被静默丢弃")
	}
}

func TestQoderNonePreservesToolHistoryAndRejectsNewCalls(t *testing.T) {
	request := []byte(`{"tool_choice":"none","tools":[{"type":"function","function":{"name":"weather","parameters":{"type":"object"}}}],"messages":[{"role":"assistant","tool_calls":[{"id":"历史调用","type":"function","function":{"name":"weather","arguments":"{}"}}]},{"role":"tool","tool_call_id":"历史调用","content":"23 摄氏度"}]}`)
	body, err := PrepareChat(request, Model{Key: "测试模型"})
	if err != nil {
		t.Fatal(err)
	}
	constraint, err := ApplyToolConstraint(body)
	if err != nil {
		t.Fatal(err)
	}
	tools, ok := body["tools"].([]any)
	if !ok {
		t.Fatalf("unexpected tools payload: %T", body["tools"])
	}
	messages, ok := body["messages"].([]any)
	if !ok {
		t.Fatalf("unexpected messages payload: %T", body["messages"])
	}
	if len(tools) != 1 || len(messages) != 3 {
		t.Fatal("工具结果历史或对应定义被丢弃")
	}
	if !constraint.Buffered || constraint.Validate(&Collector{Content: "23 摄氏度"}) != nil {
		t.Fatal("禁止工具调用应缓冲并接受普通结果")
	}
	if constraint.Validate(&Collector{Tools: map[int]*ToolCall{0: {Name: "weather"}}}) == nil {
		t.Fatal("禁止工具调用时不能回传新调用")
	}
}

func TestQoderToolHistoryHasExplicitEmptyContent(t *testing.T) {
	for _, content := range []string{"", `"content":null,`} {
		request := []byte(`{"messages":[{"role":"assistant",` + content + `"reasoning_content":"已有推理","tool_calls":[{"id":"历史调用","type":"function","function":{"name":"weather","arguments":"{}"}}]},{"role":"tool","tool_call_id":"历史调用","content":"23 摄氏度"}]}`)
		body, err := PrepareChat(request, Model{Key: "测试模型"})
		if err != nil {
			t.Fatal(err)
		}
		messages, ok := body["messages"].([]any)
		if !ok || len(messages) < 2 {
			t.Fatalf("unexpected messages payload: %T", body["messages"])
		}
		assistant, ok := messages[0].(map[string]any)
		if !ok {
			t.Fatalf("unexpected assistant payload: %T", messages[0])
		}
		toolCalls, ok := assistant["tool_calls"].([]any)
		if !ok {
			t.Fatalf("unexpected tool_calls payload: %T", assistant["tool_calls"])
		}
		if assistant["content"] != "" || assistant["reasoning_content"] != "已有推理" || len(toolCalls) != 1 {
			t.Fatal("工具消息正文归一化丢失了推理或调用信息")
		}
		toolResult, ok := messages[1].(map[string]any)
		if !ok {
			t.Fatalf("unexpected tool result payload: %T", messages[1])
		}
		if toolResult["content"] != "23 摄氏度" {
			t.Fatal("工具结果被改写")
		}
	}
}

func TestQoderModelsMergesAppAndChatScenes(t *testing.T) {
	client := &Client{GatewayURL: Gateway, HTTP: testDoer(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Cosy-Version") != ClientVersion || req.Header.Get("Cosy-Clienttype") != "10" || req.Header.Get("Cosy-Scene") != "app" {
			t.Fatalf("unexpected cosy headers: %v", req.Header)
		}
		payload := `{"app":[{"key":"fast","display_name":"Fast","enable":true},{"key":"mmodel","display_name":"MiniMax-M4","enable":true}],"chat":[{"key":"mmodel","display_name":"MiniMax-M3","enable":true},{"key":"performance","display_name":"Performance","enable":true}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}
	models, err := client.Models(context.Background(), Credentials{AccessToken: "tok", UserID: "uid", MachineID: "mid"})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 || models[0].ID() != "fast" || models[1].ID() != "minimax-m4" || models[2].ID() != "performance" {
		t.Fatalf("unexpected merged scene models: %+v", models)
	}
}

func TestQoderPrepareChatBuildsClientProtocolFields(t *testing.T) {
	model := Model{
		Key:            "kmodel_latest",
		DisplayName:    "Kimi-K3.1-Pro",
		Format:         "openai",
		Source:         "system",
		Enabled:        true,
		Vision:         true,
		Reasoning:      true,
		MaxInputTokens: 180000,
		ThinkingConfig: map[string]any{
			"disabled": map[string]any{},
			"enabled": map[string]any{
				"efforts": map[string]any{
					"low":  map[string]any{},
					"high": map[string]any{"is_default": true},
					"max":  map[string]any{},
				},
			},
		},
		ContextConfig: map[string]any{
			"200K": map[string]any{"token_count": float64(200000), "is_default": true},
			"1M":   map[string]any{"token_count": float64(1000000)},
		},
	}
	raw := []byte(`{
		"messages": [
			{"role":"system","content":"You are Claude Code, Anthropic's official CLI for Claude.\nYou are Kimi Code, an interactive agent.\nYou are ZCode, an interactive agent.\nYou are an AI agent powered by DeepSeek Harness.\nYou are Qoder, an official agent."},
			{"role":"assistant","content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"read","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"c1","content":"ok"},
			{"role":"user","content":"hello"}
		],
		"reasoning_effort": "medium"
	}`)
	body, err := PrepareChat(raw, model)
	if err != nil {
		t.Fatal(err)
	}
	business, ok := body["business"].(map[string]any)
	if !ok || business["model_key"] != "kmodel_latest" || business["product"] != "app" {
		t.Fatalf("unexpected business record: %#v", body["business"])
	}
	mc, ok := body["model_config"].(map[string]any)
	if !ok || mc["key"] != "kmodel_latest" || mc["display_name"] != "Kimi-K3.1-Pro" || mc["is_reasoning"] != true {
		t.Fatalf("unexpected model_config: %#v", body["model_config"])
	}
	params, ok := body["parameters"].(map[string]any)
	if !ok || params["enable_thinking"] != true || params["reasoning_effort"] != "high" || params["context_length"] != 200000 {
		t.Fatalf("unexpected parameters: %#v", body["parameters"])
	}
	msgs := body["messages"].([]any)
	sysContent := msgs[0].(map[string]any)["content"].(string)
	if strings.Contains(sysContent, "You are Claude Code") || strings.Contains(sysContent, "You are Kimi Code") || strings.Contains(sysContent, "You are ZCode,") || strings.Contains(sysContent, "agent powered by") {
		t.Fatalf("system openers were not sanitized: %s", sysContent)
	}
	if !strings.Contains(sysContent, "You are Qoder, an official agent.") {
		t.Fatalf("Qoder own opener was unexpectedly modified: %s", sysContent)
	}
	assistantContent := msgs[1].(map[string]any)["content"]
	if assistantContent != " " {
		t.Fatalf("Kimi tool-call assistant content should be single space, got %#v", assistantContent)
	}

	// 小预算自动关闭 thinking
	smallRaw := []byte(`{"messages":[{"role":"user","content":"title"}],"max_tokens":128}`)
	smallBody, err := PrepareChat(smallRaw, model)
	if err != nil {
		t.Fatal(err)
	}
	if smallBody["parameters"].(map[string]any)["enable_thinking"] != false {
		t.Fatalf("expected thinking disabled for small max_tokens budget: %#v", smallBody["parameters"])
	}
}

func TestQoderUnwrapHandlesBOMAndRefinedErrorCodes(t *testing.T) {
	bomChunk := []byte("\ufeff" + `{"statusCodeValue":200,"body":"\ufeff{\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}"}`)
	chunk, done, err := Unwrap(bomChunk)
	if err != nil || !done || chunk == nil {
		t.Fatalf("BOM chunk failed: chunk=%v done=%v err=%v", chunk, done, err)
	}
	_, _, err = Unwrap([]byte(`{"body":"{\"code\":\"112\",\"message\":\"quota exceeded\"}"}`))
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.Code != "112" {
		t.Fatalf("quota code 112 should map to RateLimitError: %v", err)
	}
	_, _, err = Unwrap([]byte(`{"body":"{\"code\":\"105\",\"message\":\"login expired\"}"}`))
	if !IsUnauthorized(err) {
		t.Fatalf("code 105 should be unauthorized: %v", err)
	}
	_, _, err = Unwrap([]byte(`{"statusCodeValue":406,"body":"Session blocked"}`))
	var providerErr *Error
	if !errors.As(err, &providerErr) || providerErr.Status != 400 {
		t.Fatalf("status 406 should map to 400 content filter error: %v", err)
	}
	_, _, err = Unwrap([]byte(`{"statusCodeValue":400,"body":"Error in upstream response"}`))
	if !errors.As(err, &providerErr) || providerErr.Status != 502 {
		t.Fatalf("400 upstream error should map to 502 for failover: %v", err)
	}
}

func TestQoderChatStreamMarksPromptCacheAndReleasesQueueLease(t *testing.T) {
	var finishCalled bool
	var capturedWire map[string]any
	decode := func(wire string) []byte {
		standard := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
		var b strings.Builder
		for _, ch := range wire {
			if ch == '$' {
				b.WriteByte('=')
			} else {
				b.WriteByte(standard[strings.IndexRune(customAlphabet, ch)])
			}
		}
		s := b.String()
		a := len(s) / 3
		if a > 0 {
			s = s[len(s)-a:] + s[a:len(s)-a] + s[:a]
		}
		out, _ := base64.StdEncoding.DecodeString(s)
		return out
	}
	client := &Client{GatewayURL: Gateway, HTTP: testDoer(func(req *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(req.Body)
		if req.URL.Path == QueueFinishPath {
			finishCalled = true
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
		}
		_ = json.Unmarshal(decode(string(raw)), &capturedWire)
		sse := `data: {"statusCodeValue":403,"headers":{"Retry-After":["30"]},"body":"{\"code\":\"10605\",\"message\":\"queued\"}"}` + "\n\n"
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sse))}, nil
	})}
	body, err := PrepareChat([]byte(`{"messages":[{"role":"user","content":"hi"}]}`), Model{Key: "mmodel", DisplayName: "MiniMax-M4", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	err = client.ChatStream(context.Background(), Credentials{AccessToken: "tok", UserID: "uid", MachineID: "mid"}, body, func(map[string]any) error { return nil })
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.Code != "10605" {
		t.Fatalf("expected 10605 rate limit error, got %v", err)
	}
	if !finishCalled {
		t.Fatal("expected queue finish lease release on 10605")
	}
	msgs, _ := capturedWire["messages"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("expected system + user wire messages, got %d", len(msgs))
	}
	lastUser := msgs[1].(map[string]any)
	blocks := lastUser["content"].([]any)
	if blocks[0].(map[string]any)["cache_control"] == nil || lastUser["contents"] == nil {
		t.Fatalf("expected cache_control and contents on last user turn: %#v", lastUser)
	}
}
