// Package qoder 实现国内版设备授权、COSY 认证及聊天补全协议。
package qoder

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	Website         = "https://qoder.com.cn"
	OpenAPI         = "https://openapi.qoder.com.cn"
	Gateway         = "https://gateway.qoder.com.cn"
	ClientID        = "e883ade2-e6e3-4d6d-adf7-f92ceff5fdcb"
	ClientVersion   = "1.1.102-hotfix.6"
	ChatPath        = "/algo/api/v2/service/pro/sse/agent_chat_generation"
	ModelPath       = "/algo/api/v2/model/list"
	QueueFinishPath = "/algo/api/v2/service/ask/finish"
	qoderSysPrompt  = "You are a Qoder agent. Use the instructions below and the tools available to you to assist the user."
	smallBudget     = 1024
	defaultMaxOut   = 32000
	customAlphabet  = "_doRTgHZBKcGVjlvpC,@aFSx#DPuNJme&i*MzLOEn)sUrthbf%Y^w.(kIQyXqWA!"
	publicKey       = `-----BEGIN PUBLIC KEY-----
MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQDA8iMH5c02LilrsERw9t6Pv5Nc
4k6Pz1EaDicBMpdpxKduSZu5OANqUq8er4GM95omAGIOPOh+Nx0spthYA2BqGz+l
6HRkPJ7S236FZz73In/KVuLnwI8JJ2CbuJap8kvheCCZpmAWpb/cPx/3Vr/J6I17
XcW+ML9FoCI6AOvOzwIDAQAB
-----END PUBLIC KEY-----`
)

var (
	// Qoder 服务端会拒绝或永久排队（10605）带有第三方 Agent 身份开场白的 system prompt，
	// 仅改写发往上游的系统指令，不修改用户消息与响应。
	claudeCodeLineRe = regexp.MustCompile(`You\s+are\s+Claude\s+Code,\s+Anthropic's\s+official\s+CLI\s+for\s+Claude(?:,\s+running\s+within\s+the\s+Claude\s+Agent\s+SDK)?\.`)
	harnessOpenerRe  = regexp.MustCompile(`(?i)(\bYou are (?:an?|the)\s[^\n.,]{0,60}?\b(?:agent|assistant))\s+(powered by|running on|running in|built on|based on)\b`)
	kimiCodeOpenerRe = regexp.MustCompile(`(?i)(^|\n)([ \t]*)You\s+are\s+Kimi(?:\s+Code)?\b`)
	agentNamedRe     = regexp.MustCompile(`\bYou are ([A-Z][\w.+-]*(?:[ \t][A-Z][\w.+-]*){0,2}),[ \t]*(an?|the|based|built|powered|running|made|created|developed|trained)\b`)
	hostSafeRe       = regexp.MustCompile(`^[\x21-\x7e](?:[\x20-\x7e]*[\x21-\x7e])?$`)
	effortRankOrder  = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}
	quotaCodes       = map[string]bool{
		"110": true, "112": true, "113": true, "114": true, "115": true,
		"116": true, "117": true, "118": true, "119": true, "122": true,
	}
	requestRefusalCodes = map[string]bool{
		"416": true, "430": true, "80411": true, "80412": true,
		"100400": true, "100401": true, "100403": true,
	}
)

var ErrPending = errors.New("正在等待官方授权")

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }
func IsUnauthorized(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

type Credentials struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresAt        string `json:"expires_at"`
	UserID           string `json:"user_id"`
	Name             string `json:"name"`
	Email            string `json:"email"`
	OrganizationID   string `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	UserType         string `json:"user_type"`
	MachineID        string `json:"machine_id"`
	MachineType      string `json:"machine_type"`
	MachineToken     string `json:"machine_token"`
}

func CredentialsFromMap(value map[string]any) Credentials {
	raw, _ := json.Marshal(value)
	var c Credentials
	_ = json.Unmarshal(raw, &c)
	return c
}
func (c Credentials) Map() map[string]any {
	raw, _ := json.Marshal(c)
	var result map[string]any
	_ = json.Unmarshal(raw, &result)
	return result
}
func (c Credentials) Expiry() time.Time { t, _ := time.Parse(time.RFC3339Nano, c.ExpiresAt); return t }
func RandomHex(size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

type DeviceSession struct {
	Verifier string `json:"-"`
	Nonce    string `json:"-"`
	AuthURL  string `json:"auth_url"`
}

func BeginDeviceSession() (DeviceSession, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return DeviceSession{}, err
	}
	v := base64.RawURLEncoding.EncodeToString(b)
	challenge := sha256.Sum256([]byte(v))
	nonce, err := RandomHex(16)
	if err != nil {
		return DeviceSession{}, err
	}
	query := url.Values{"nonce": {nonce}, "client_id": {ClientID}, "challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "challenge_method": {"S256"}}
	return DeviceSession{Verifier: v, Nonce: nonce, AuthURL: Website + "/device/selectAccounts?" + query.Encode()}, nil
}

type Model struct {
	Key                 string         `json:"key"`
	DisplayName         string         `json:"display_name"`
	Format              string         `json:"format,omitempty"`
	Source              string         `json:"source,omitempty"`
	OuterProvider       string         `json:"outer_provider,omitempty"`
	Enabled             bool           `json:"enable"`
	Vision              bool           `json:"is_vl"`
	Reasoning           bool           `json:"is_reasoning"`
	IsFree              bool           `json:"is_free,omitempty"`
	PriceFactor         *float64       `json:"price_factor,omitempty"`
	OriginalPriceFactor *float64       `json:"original_price_factor,omitempty"`
	MaxInputTokens      int            `json:"max_input_tokens"`
	MaxOutputTokens     int            `json:"max_output_tokens,omitempty"`
	ReasoningEfforts    []string       `json:"reasoning_efforts,omitempty"`
	ThinkingConfig      map[string]any `json:"thinking_config,omitempty"`
	ContextConfig       map[string]any `json:"context_config,omitempty"`
}

func (m Model) ID() string {
	if m.DisplayName != "" {
		return strings.ToLower(m.DisplayName)
	}
	return m.Key
}
func ResolveModel(models []Model, name string) (Model, error) {
	norm := func(v string) string {
		return strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "qoder/"), "_", "-")
	}
	for _, m := range models {
		if norm(name) == norm(m.Key) || norm(name) == norm(m.DisplayName) {
			if !m.Enabled {
				return Model{}, &Error{400, "该模型当前未对账号开放"}
			}
			return m, nil
		}
	}
	return Model{}, &Error{400, "模型不可用，请同步账号模型目录后重试"}
}

// mergeSceneModels 优先取 Qoder 桌面端 "app" 场景的模型（与 Cosy-Scene: app 一致），
// 再合并 "chat" 场景中独有的模型；若两者皆空再回退 assistant / developer。
func mergeSceneModels(catalog map[string][]Model) []Model {
	app := catalog["app"]
	chat := catalog["chat"]
	if len(app) == 0 && len(chat) == 0 {
		for _, key := range []string{"assistant", "developer"} {
			if len(catalog[key]) > 0 {
				return catalog[key]
			}
		}
		return nil
	}
	if len(app) == 0 {
		return chat
	}
	out := make([]Model, len(app), len(app)+len(chat))
	copy(out, app)
	after := -1
	for _, m := range chat {
		found := -1
		for i, existing := range out {
			if existing.Key == m.Key {
				found = i
				break
			}
		}
		if found >= 0 {
			after = found
			continue
		}
		after++
		if after >= len(out) {
			out = append(out, m)
		} else {
			out = append(out, Model{})
			copy(out[after+1:], out[after:])
			out[after] = m
		}
	}
	return out
}

func machineOS() string {
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}
	platform := runtime.GOOS
	if platform == "windows" {
		platform = "win32"
	}
	return arch + "_" + platform
}

func machineHostname() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if !hostSafeRe.MatchString(name) {
		var b strings.Builder
		for _, r := range name {
			if r >= 0x21 && r <= 0x7e {
				b.WriteRune(r)
			} else {
				b.WriteByte('-')
			}
		}
		name = strings.Trim(b.String(), "-")
		if name == "" {
			sum := sha256.Sum256([]byte(name))
			return "unknown-" + hex.EncodeToString(sum[:4])
		}
	}
	if len(name) > 96 {
		sum := sha256.Sum256([]byte(name))
		head := strings.TrimRight(name[:96-9], "- ")
		if head == "" {
			return "unknown-" + hex.EncodeToString(sum[:4])
		}
		return head + "-" + hex.EncodeToString(sum[:4])
	}
	return name
}

func randomUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func deterministicUUID(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	h := hex.EncodeToString(sum[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// sanitizeSystemPrompt 仅改写发往 Qoder 上游的 system prompt 第三方 Agent 身份开场白，
// 避免触发 Qoder 的 400 "Cannot find model" 或永不前进的 10605 排队。
func sanitizeSystemPrompt(text string) string {
	if text == "" {
		return text
	}
	text = kimiCodeOpenerRe.ReplaceAllString(text, `${1}${2}You are a coding agent`)
	text = claudeCodeLineRe.ReplaceAllString(text, "You are a Claude agent, built on Anthropic's Claude Agent SDK.")
	text = harnessOpenerRe.ReplaceAllString(text, `${1}, ${2}`)
	text = agentNamedRe.ReplaceAllStringFunc(text, func(match string) string {
		parts := agentNamedRe.FindStringSubmatch(match)
		if len(parts) < 3 {
			return match
		}
		name := parts[1]
		if name == "Qoder" || name == "Lingma" || name == "QwenWork" {
			return match
		}
		return "You are " + name + ". You are " + parts[2]
	})
	return text
}

func isKimiModel(m Model) bool {
	key := strings.ToLower(m.Key)
	if strings.HasPrefix(key, "kmodel") {
		return true
	}
	return strings.Contains(strings.ToLower(m.Key+" "+m.DisplayName), "kimi")
}

func extractContentText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var sb strings.Builder
		for _, item := range v {
			block, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if block["type"] == "text" {
				if text, ok := block["text"].(string); ok {
					sb.WriteString(text)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

func modelThinkingPlan(m Model, asked string, budget int) (bool, string) {
	want := strings.ToLower(strings.TrimSpace(asked))
	validWant := false
	for _, r := range effortRankOrder {
		if want == r {
			validWant = true
			break
		}
	}
	if !validWant {
		want = ""
	}
	if want == "" && budget > 0 && budget <= smallBudget {
		want = "none"
	}

	thinks := m.Reasoning
	alwaysThinks := false
	efforts := append([]string(nil), m.ReasoningEfforts...)
	defaultEffort := ""

	if len(m.ThinkingConfig) > 0 {
		enabledRaw, hasEnabled := m.ThinkingConfig["enabled"]
		disabledRaw, hasDisabled := m.ThinkingConfig["disabled"]
		thinks = hasEnabled && enabledRaw != nil
		alwaysThinks = thinks && (!hasDisabled || disabledRaw == nil)
		efforts = nil
		if enabledMap, ok := enabledRaw.(map[string]any); ok {
			if effortsMap, ok := enabledMap["efforts"].(map[string]any); ok {
				for name, raw := range effortsMap {
					efforts = append(efforts, name)
					if entry, ok := raw.(map[string]any); ok {
						if isDef, _ := entry["is_default"].(bool); isDef {
							defaultEffort = name
						}
					}
				}
				rank := func(s string) int {
					for i, r := range effortRankOrder {
						if r == s {
							return i
						}
					}
					return len(effortRankOrder)
				}
				sort.Slice(efforts, func(i, j int) bool {
					ri, rj := rank(efforts[i]), rank(efforts[j])
					if ri != rj {
						return ri < rj
					}
					return efforts[i] < efforts[j]
				})
			}
		}
	}

	if !thinks || (want == "none" && !alwaysThinks) {
		return false, ""
	}
	if len(efforts) == 0 {
		return true, ""
	}
	if want == "" {
		return true, defaultEffort
	}
	if want == "none" {
		return true, efforts[0]
	}
	if want == "ultra" {
		hasUltra := false
		for _, e := range efforts {
			if e == "ultra" {
				hasUltra = true
				break
			}
		}
		if !hasUltra {
			want = "max"
		}
	}
	for _, e := range efforts {
		if e == want {
			return true, want
		}
	}
	wantIdx := -1
	for i, r := range effortRankOrder {
		if r == want {
			wantIdx = i
			break
		}
	}
	if wantIdx < 0 {
		return true, want
	}
	best := want
	bestDist := len(effortRankOrder)
	for _, l := range efforts {
		if l == "none" {
			continue
		}
		lIdx := -1
		for i, r := range effortRankOrder {
			if r == l {
				lIdx = i
				break
			}
		}
		if lIdx < 0 {
			continue
		}
		d := lIdx - wantIdx
		if d < 0 {
			d = -d
		}
		if d < bestDist || (d == bestDist && lIdx > wantIdx) {
			best, bestDist = l, d
		}
	}
	return true, best
}

func modelContextWindow(m Model, payloadBytes int, maxOut int) int {
	var windows []int
	defaultWin := 0
	for _, raw := range m.ContextConfig {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		var tc int
		switch v := entry["token_count"].(type) {
		case float64:
			tc = int(v)
		case int:
			tc = v
		}
		if tc <= 0 {
			continue
		}
		exists := false
		for _, w := range windows {
			if w == tc {
				exists = true
				break
			}
		}
		if !exists {
			windows = append(windows, tc)
		}
		if def, ok := entry["is_default"].(bool); ok && def {
			defaultWin = tc
		}
	}
	sort.Ints(windows)
	if len(windows) == 0 {
		return m.MaxInputTokens
	}
	base := defaultWin
	if base <= 0 {
		base = m.MaxInputTokens
	}
	if base <= 0 {
		base = windows[len(windows)-1]
	}
	need := (payloadBytes+2)/3 + max(maxOut, 0)
	if base > 0 && need <= base {
		return base
	}
	for _, w := range windows {
		if w >= need {
			return w
		}
	}
	return windows[len(windows)-1]
}

func buildModelConfig(m Model, thinking bool) map[string]any {
	format := m.Format
	if format == "" {
		format = "openai"
	}
	source := m.Source
	if source == "" {
		source = "system"
	}
	maxIn := m.MaxInputTokens
	if maxIn <= 0 {
		maxIn = 200000
	}
	displayName := m.DisplayName
	if displayName == "" {
		displayName = m.Key
	}
	cfg := map[string]any{
		"key":              m.Key,
		"display_name":     displayName,
		"format":           format,
		"is_vl":            m.Vision,
		"is_reasoning":     m.Reasoning && thinking,
		"api_key":          "",
		"url":              "",
		"source":           source,
		"max_input_tokens": maxIn,
	}
	if m.OuterProvider != "" {
		cfg["outer_provider"] = m.OuterProvider
	} else {
		cfg["model"] = ""
	}
	return cfg
}

type Doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Client struct {
	HTTP                   Doer
	OpenAPIURL, GatewayURL string
}

func NewClient(proxyURL string) (*Client, error) {
	defaultTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("unexpected default HTTP transport type")
	}
	transport := defaultTransport.Clone()
	transport.ResponseHeaderTimeout = 120 * time.Second
	if proxyURL != "" {
		u, err := url.Parse(proxyURL)
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(u)
	}
	return &Client{HTTP: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, OpenAPIURL: OpenAPI, GatewayURL: Gateway}, nil
}
func (c *Client) jsonCall(ctx context.Context, path string, body any, token string, out any) error {
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(data)
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, c.OpenAPIURL+path, input)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Qoder")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.HTTP.Do(req)
	if err != nil {
		return &Error{502, "Qoder 业务接口连接失败"}
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == 404 && strings.HasPrefix(path, "/api/v1/deviceToken/poll") {
		return ErrPending
	}
	if response.StatusCode != 200 {
		return &Error{response.StatusCode, fmt.Sprintf("Qoder 接口返回 HTTP %d", response.StatusCode)}
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4<<20))
	decoder.UseNumber()
	return decoder.Decode(out)
}
func tokenFromResult(data map[string]any) (Credentials, error) {
	get := func(k string) string { v, _ := data[k].(string); return v }
	token := get("device_token")
	if token == "" {
		token = get("token")
	}
	if token == "" {
		return Credentials{}, &Error{401, "授权接口没有返回访问令牌"}
	}
	expires := get("expires_at")
	if expires == "" {
		if n, ok := data["expires_in"].(json.Number); ok {
			milliseconds, _ := n.Int64()
			expires = time.Now().Add(time.Duration(milliseconds) * time.Millisecond).UTC().Format(time.RFC3339)
		}
	}
	return Credentials{AccessToken: token, RefreshToken: get("refresh_token"), ExpiresAt: expires}, nil
}
func (c *Client) Poll(ctx context.Context, session DeviceSession) (Credentials, error) {
	query := url.Values{"nonce": {session.Nonce}, "verifier": {session.Verifier}, "challenge_method": {"S256"}}
	var result map[string]any
	if err := c.jsonCall(ctx, "/api/v1/deviceToken/poll?"+query.Encode(), nil, "", &result); err != nil {
		return Credentials{}, err
	}
	credentials, err := tokenFromResult(result)
	if err != nil {
		return Credentials{}, err
	}
	var user map[string]any
	if err := c.jsonCall(ctx, "/api/v1/userinfo", nil, credentials.AccessToken, &user); err != nil {
		return Credentials{}, err
	}
	str := func(k string) string {
		if v := user[k]; v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	credentials.UserID = str("id")
	if credentials.UserID == "" {
		credentials.UserID = str("userId")
	}
	if credentials.UserID == "" {
		return Credentials{}, &Error{502, "用户信息缺少账号标识"}
	}
	credentials.Name = str("name")
	credentials.Email = str("email")
	credentials.OrganizationID = str("organization_id")
	credentials.OrganizationName = str("organization_name")
	credentials.UserType = str("userType")
	if credentials.UserType == "" {
		credentials.UserType = "personal_standard"
	}
	credentials.MachineID, err = RandomHex(16)
	if err != nil {
		return Credentials{}, err
	}
	machineType := sha256.Sum256([]byte("linux-x86_64-qoder-native"))
	credentials.MachineType = hex.EncodeToString(machineType[:])[:18]
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return Credentials{}, err
	}
	credentials.MachineToken = base64.RawURLEncoding.EncodeToString(b)
	return credentials, nil
}
func (c *Client) Refresh(ctx context.Context, old Credentials) (Credentials, error) {
	if old.RefreshToken == "" {
		return Credentials{}, &Error{401, "账号缺少续期令牌，请重新授权"}
	}
	var result map[string]any
	if err := c.jsonCall(ctx, "/api/v1/deviceToken/refresh", map[string]string{"refresh_token": old.RefreshToken}, "", &result); err != nil {
		return Credentials{}, err
	}
	updated, err := tokenFromResult(result)
	if err != nil {
		return Credentials{}, err
	}
	old.AccessToken = updated.AccessToken
	if updated.RefreshToken != "" {
		old.RefreshToken = updated.RefreshToken
	}
	if updated.ExpiresAt != "" {
		old.ExpiresAt = updated.ExpiresAt
	}
	return old, nil
}

func Encode(data []byte) string {
	encoded := base64.StdEncoding.EncodeToString(data)
	a := len(encoded) / 3
	if a > 0 {
		encoded = encoded[len(encoded)-a:] + encoded[a:len(encoded)-a] + encoded[:a]
	}
	standard := "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out strings.Builder
	for _, ch := range encoded {
		if ch == '=' {
			_ = out.WriteByte('$')
		} else {
			_ = out.WriteByte(customAlphabet[strings.IndexRune(standard, ch)])
		}
	}
	return out.String()
}
func SignHeaders(credentials Credentials, path, body string) (http.Header, error) {
	if credentials.AccessToken == "" || credentials.UserID == "" {
		return nil, &Error{401, "账号凭证不完整，请重新授权"}
	}
	keyHex, err := RandomHex(8)
	if err != nil {
		return nil, err
	}
	key := []byte(keyHex)
	block, _ := pem.Decode([]byte(publicKey))
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	rsaKey, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("invalid Qoder public key type")
	}
	// Qoder 上游客户端协议固定使用 PKCS#1 v1.5 加密设备密钥，无法切换到 OAEP。
	wrapped, err := rsa.EncryptPKCS1v15(rand.Reader, rsaKey, key) //nolint:staticcheck // SA1019: 协议由 Qoder 服务端规定
	if err != nil {
		return nil, err
	}
	cosyKey := base64.StdEncoding.EncodeToString(wrapped)
	identity := map[string]string{"uid": credentials.UserID, "aid": credentials.UserID, "name": credentials.Name, "yx_uid": "", "organization_id": credentials.OrganizationID, "organization_name": credentials.OrganizationName, "user_type": credentials.UserType, "security_oauth_token": credentials.AccessToken, "refresh_token": credentials.RefreshToken}
	plain, err := json.Marshal(identity)
	if err != nil {
		return nil, err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	aesBlock, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	encrypted := make([]byte, len(plain))
	cipher.NewCBCEncrypter(aesBlock, key).CryptBlocks(encrypted, plain)
	requestID := randomUUID()
	payload, _ := json.Marshal(map[string]string{"version": "v1", "cosyVersion": ClientVersion, "ideVersion": "", "requestId": requestID, "info": base64.StdEncoding.EncodeToString(encrypted)})
	payloadB64 := base64.StdEncoding.EncodeToString(payload)
	date := strconv.FormatInt(time.Now().Unix(), 10)
	digest := md5.Sum([]byte(strings.Join([]string{payloadB64, cosyKey, date, body, strings.TrimPrefix(path, "/algo")}, "\n")))
	machineType := credentials.MachineType
	if machineType == "" {
		machineType = "5"
	}
	machineToken := credentials.MachineToken
	if machineToken == "" {
		machineToken = credentials.MachineID
	}
	h := http.Header{
		"Authorization":   {"Bearer COSY." + payloadB64 + "." + hex.EncodeToString(digest[:])},
		"Content-Type":    {"application/json"},
		"Accept":          {"application/json"},
		"Accept-Encoding": {"identity"},
		"User-Agent":      {"Qoder"},
	}
	headers := map[string]string{
		"cosy-key":              cosyKey,
		"cosy-date":             date,
		"cosy-user":             credentials.UserID,
		"cosy-version":          ClientVersion,
		"cosy-clienttype":       "10",
		"cosy-data-policy":      "disagree",
		"cosy-machineid":        credentials.MachineID,
		"cosy-machinetype":      machineType,
		"cosy-machinetoken":     machineToken,
		"cosy-machineos":        machineOS(),
		"login-version":         "v2",
		"cosy-scene":            "app",
		"cosy-business-product": "app",
		"cosy-business-type":    "agent",
	}
	if host := machineHostname(); host != "" {
		headers["cosy-machinehostname"] = host
	}
	for k, v := range headers {
		h.Set(k, v)
	}
	return h, nil
}
func (c *Client) Models(ctx context.Context, credentials Credentials) ([]Model, error) {
	h, err := SignHeaders(credentials, ModelPath, "")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.GatewayURL+ModelPath+"?Encode=1", nil)
	if err != nil {
		return nil, err
	}
	req.Header = h
	response, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != 200 {
		return nil, &Error{response.StatusCode, fmt.Sprintf("模型目录返回 HTTP %d", response.StatusCode)}
	}
	var catalog map[string][]Model
	if err = json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&catalog); err != nil {
		return nil, err
	}
	if merged := mergeSceneModels(catalog); len(merged) > 0 {
		return merged, nil
	}
	return nil, &Error{502, "上游没有返回模型目录"}
}

// PrepareChat 保留客户端工具消息，补齐 Qoder 桌面端协议字段（含 business.model_key、
// session_id、thinking_config 与 context_length），并将尚未支持的关键约束明确拒绝。
func PrepareChat(raw []byte, model Model) (map[string]any, error) {
	var input map[string]any
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, &Error{400, "请求正文必须是 JSON 对象"}
	}
	if input == nil {
		return nil, &Error{400, "请求正文必须是 JSON 对象"}
	}
	if value, ok := input["n"].(float64); ok && value != 1 {
		return nil, &Error{400, "当前只支持 n=1"}
	}
	if input["seed"] != nil {
		return nil, &Error{400, "暂不支持 seed 参数"}
	}
	for _, name := range []string{"frequency_penalty", "presence_penalty", "logit_bias", "logprobs", "top_logprobs"} {
		v := input[name]
		if v != nil && v != false && v != float64(0) {
			return nil, &Error{400, "尚未验证参数：" + name}
		}
	}
	if format, ok := input["response_format"].(map[string]any); ok && format["type"] != "text" {
		return nil, &Error{400, "暂不支持结构化输出约束"}
	}
	messages, ok := input["messages"].([]any)
	if !ok || len(messages) == 0 {
		return nil, &Error{400, "messages 必须为非空列表"}
	}
	kimi := isKimiModel(model)
	converted := make([]any, 0, len(messages))
	var firstUserText, lastUserText string
	var sysSeedParts []string
	for _, message := range messages {
		m, ok := message.(map[string]any)
		if !ok {
			return nil, &Error{400, "消息必须为对象"}
		}
		switch m["role"] {
		case "system", "user", "assistant", "tool":
		case "developer":
			m["role"] = "system"
		default:
			return nil, &Error{400, "消息角色不受支持"}
		}
		if m["role"] == "system" {
			text := extractContentText(m["content"])
			if text != "" {
				sysSeedParts = append(sysSeedParts, text)
				if _, isStr := m["content"].(string); isStr {
					m["content"] = sanitizeSystemPrompt(text)
				}
			}
		}
		if m["role"] == "user" {
			text := extractContentText(m["content"])
			if firstUserText == "" {
				firstUserText = text
			}
			lastUserText = text
		}
		// 标准协议允许省略纯工具消息的正文；Kimi 对空串返回 400 需填空格，其他模型传空串。
		if calls, ok := m["tool_calls"].([]any); m["role"] == "assistant" && ok && len(calls) > 0 {
			if m["content"] == nil || (kimi && extractContentText(m["content"]) == "") {
				if kimi {
					m["content"] = " "
				} else {
					m["content"] = ""
				}
			}
		}
		converted = append(converted, m)
	}

	budget := 0
	if n, ok := input["max_completion_tokens"].(float64); ok && n > 0 {
		budget = int(n)
	}
	if n, ok := input["max_tokens"].(float64); ok && n > 0 {
		budget = int(n)
	}
	askedEffort, _ := input["reasoning_effort"].(string)
	thinking, effort := modelThinkingPlan(model, askedEffort, budget)
	maxOut := budget
	if maxOut <= 0 {
		maxOut = defaultMaxOut
	}
	if model.MaxOutputTokens > 0 && maxOut > model.MaxOutputTokens {
		maxOut = model.MaxOutputTokens
	}
	parameters := map[string]any{
		"enable_thinking": thinking,
		"max_tokens":      maxOut,
	}
	if effort != "" {
		parameters["reasoning_effort"] = effort
	} else if askedEffort != "" && len(model.ThinkingConfig) == 0 {
		parameters["reasoning_effort"] = askedEffort
	}
	if win := modelContextWindow(model, len(raw), maxOut); win > 0 {
		parameters["context_length"] = win
	}
	for _, name := range []string{"temperature", "top_p", "stop"} {
		if value := input[name]; value != nil {
			parameters[name] = value
		}
	}

	sessionSeed := ""
	if key, _ := input["prompt_cache_key"].(string); strings.TrimSpace(key) != "" {
		sessionSeed = "key\x00" + strings.TrimSpace(key)
	} else if user, _ := input["user"].(string); strings.TrimSpace(user) != "" {
		sessionSeed = "user\x00" + strings.TrimSpace(user)
	} else {
		sessionSeed = "chat\x00" + strings.Join(sysSeedParts, "\n") + "\x00" + firstUserText
	}
	sessionID := deterministicUUID(sessionSeed)
	requestID := randomUUID()
	requestSetID := deterministicUUID("task\x00" + sessionID + "\x00" + lastUserText)
	taskRunes := []rune(lastUserText)
	taskName := lastUserText
	if len(taskRunes) > 10 {
		taskName = string(taskRunes[:10])
	}

	result := map[string]any{
		"request_id":       requestID,
		"request_set_id":   requestSetID,
		"chat_record_id":   requestID,
		"session_id":       sessionID,
		"stream":           true,
		"chat_task":        "FREE_INPUT",
		"is_reply":         true,
		"is_retry":         false,
		"source":           1,
		"version":          "3",
		"aliyun_user_type": "",
		"agent_id":         "agent_common",
		"task_id":          "common",
		"session_type":     "app",
		"business": map[string]any{
			"product":   "app",
			"version":   ClientVersion,
			"type":      "agent",
			"id":        requestSetID,
			"name":      taskName,
			"begin_at":  time.Now().UnixMilli(),
			"stage":     "start",
			"model_key": model.Key,
		},
		"model_config": buildModelConfig(model, thinking),
		"messages":     converted,
		"parameters":   parameters,
	}
	for _, name := range []string{"tools", "tool_choice", "parallel_tool_calls"} {
		if value := input[name]; value != nil {
			result[name] = value
		}
	}
	return result, nil
}

// finalizeWireBody 在发送到 Qoder 网关前组装 system 块和最后一条 user 消息的
// cache_control: ephemeral 提示词缓存标记，不修改入参 body。
func finalizeWireBody(body map[string]any) map[string]any {
	wire := make(map[string]any, len(body)+1)
	for k, v := range body {
		wire[k] = v
	}
	rawMessages, ok := body["messages"].([]any)
	if !ok {
		return wire
	}
	var sysParts []string
	nonSys := make([]map[string]any, 0, len(rawMessages))
	for _, item := range rawMessages {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if m["role"] == "system" {
			if txt := strings.TrimSpace(sanitizeSystemPrompt(extractContentText(m["content"]))); txt != "" {
				sysParts = append(sysParts, txt)
			}
			continue
		}
		cloned := make(map[string]any, len(m)+1)
		for k, v := range m {
			cloned[k] = v
		}
		nonSys = append(nonSys, cloned)
	}
	sysText := qoderSysPrompt
	if len(sysParts) > 0 {
		sysText += "\n\n" + strings.Join(sysParts, "\n\n")
	}
	sysBlock := []any{map[string]any{"type": "text", "text": sysText}}
	wire["system"] = sysBlock

	uncachedTypes := map[string]bool{
		"thinking": true, "redacted_thinking": true, "tool_use": true, "tool_result": true,
	}
	for i := range nonSys {
		if nonSys[i]["role"] != "user" {
			continue
		}
		var blocks []any
		switch c := nonSys[i]["content"].(type) {
		case string:
			if c != "" {
				blocks = []any{map[string]any{"type": "text", "text": c}}
			}
		case []any:
			blocks = make([]any, len(c))
			copy(blocks, c)
		}
		if len(blocks) > 0 {
			nonSys[i]["content"] = blocks
			nonSys[i]["contents"] = blocks
		}
	}
	if len(nonSys) > 0 {
		last := nonSys[len(nonSys)-1]
		if last["role"] == "user" {
			if blocks, ok := last["content"].([]any); ok && len(blocks) > 0 {
				for idx := len(blocks) - 1; idx >= 0; idx-- {
					blk, ok := blocks[idx].(map[string]any)
					if !ok {
						continue
					}
					typ, _ := blk["type"].(string)
					if typ == "" || uncachedTypes[typ] {
						continue
					}
					marked := make(map[string]any, len(blk)+1)
					for k, v := range blk {
						marked[k] = v
					}
					marked["cache_control"] = map[string]any{"type": "ephemeral"}
					updated := make([]any, len(blocks))
					copy(updated, blocks)
					updated[idx] = marked
					last["content"] = updated
					last["contents"] = updated
					break
				}
			}
		}
	}

	finalMessages := make([]any, 0, len(nonSys)+1)
	finalMessages = append(finalMessages, map[string]any{"role": "system", "content": sysBlock})
	for _, m := range nonSys {
		finalMessages = append(finalMessages, m)
	}
	wire["messages"] = finalMessages
	return wire
}

func trimBOM(data []byte) []byte {
	return bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
}

func Unwrap(payload []byte) (map[string]any, bool, error) {
	payload = bytes.TrimSpace(trimBOM(payload))
	if string(payload) == "[DONE]" {
		return nil, true, nil
	}
	var wrapper map[string]any
	if err := json.Unmarshal(payload, &wrapper); err != nil {
		return nil, false, err
	}
	if value, ok := wrapper["statusCodeValue"]; ok {
		status := 0
		switch v := value.(type) {
		case float64:
			status = int(v)
		case string:
			status, _ = strconv.Atoi(v)
		}
		if status != 200 {
			if err := queueError(wrapper); err != nil {
				return nil, false, err
			}
			bodyStr := fmt.Sprint(wrapper["body"])
			if status == 406 {
				return nil, false, &Error{400, "Qoder 内容安全检查拦截了本次会话（406），请开启新会话重试"}
			}
			if status == 400 && strings.Contains(strings.ToLower(bodyStr), "error in upstream response") {
				return nil, false, &Error{502, "Qoder 上游模型服务返回异常，请重试"}
			}
			return nil, false, &Error{status, fmt.Sprintf("Qoder 流内返回错误状态 %d", status)}
		}
	}
	inner := wrapper
	if body, ok := wrapper["body"]; ok {
		switch v := body.(type) {
		case string:
			trimmed := strings.TrimSpace(strings.TrimPrefix(v, "\ufeff"))
			if trimmed == "[DONE]" {
				return nil, true, nil
			}
			if err := json.Unmarshal([]byte(trimmed), &inner); err != nil {
				return nil, false, err
			}
		case map[string]any:
			inner = v
		default:
			return nil, false, &Error{502, "上游返回了无法识别的流内容"}
		}
	}
	if code := inner["code"]; code != nil && code != "" && code != "0" && code != float64(0) {
		if err := queueError(wrapper); err != nil {
			return nil, false, err
		}
		codeStr := fmt.Sprint(code)
		if quotaCodes[codeStr] {
			return nil, false, &RateLimitError{Message: "Qoder 账号额度已用尽（" + codeStr + "）", Code: codeStr}
		}
		if codeStr == "406" {
			return nil, false, &Error{400, "Qoder 内容安全检查拦截了本次会话（406），请开启新会话重试"}
		}
		if requestRefusalCodes[codeStr] {
			return nil, false, &Error{400, "Qoder 拒绝了本次请求，代码：" + codeStr}
		}
		status := 502
		if codeStr == "105" || codeStr == "12153" || codeStr == "TOKEN_EXPIRE" {
			status = 401
		}
		return nil, false, &Error{status, "上游业务错误，代码：" + codeStr}
	}
	if inner["error"] != nil {
		return nil, false, &Error{502, "上游返回业务错误"}
	}
	terminal := false
	if choices, ok := inner["choices"].([]any); ok {
		for _, choice := range choices {
			if ch, ok := choice.(map[string]any); ok && ch["finish_reason"] != nil && ch["finish_reason"] != "" {
				terminal = true
			}
		}
	}
	return inner, terminal, nil
}

// ReadChunks 按事件边界解包；空流或缺少结束标志均视为失败。
func ReadChunks(reader io.Reader, emit func(map[string]any) error) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), 2<<20)
	var parts []string
	seen, terminal := false, false
	flush := func() error {
		if len(parts) == 0 {
			return nil
		}
		chunk, done, err := Unwrap([]byte(strings.Join(parts, "\n")))
		parts = nil
		if err != nil {
			return err
		}
		terminal = terminal || done
		if done && chunk == nil {
			return io.EOF
		}
		if chunk != nil && (chunk["choices"] != nil || chunk["usage"] != nil) {
			seen = true
			return emit(chunk)
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			parts = append(parts, strings.TrimSpace(line[5:]))
		} else if line == "" {
			if err := flush(); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if err := flush(); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if !seen || !terminal {
		return &Error{502, "上游返回空流或在结束标志前断开"}
	}
	return nil
}

// releaseQueueLease 在收到 10605 排队错误并准备放弃/换号时，尽力通知 Qoder 释放队列租约。
func (c *Client) releaseQueueLease(credentials Credentials, requestSetID, modelKey string, startedAt time.Time) {
	if credentials.UserID == "" || requestSetID == "" || modelKey == "" || c.GatewayURL == "" {
		return
	}
	payloadBytes, err := json.Marshal(map[string]any{
		"model_key":      modelKey,
		"request_set_id": requestSetID,
		"user_id":        credentials.UserID,
		"time_consumed":  max(time.Since(startedAt).Milliseconds(), int64(0)),
	})
	if err != nil {
		return
	}
	envelopeBytes, err := json.Marshal(map[string]any{
		"payload":       string(payloadBytes),
		"encodeVersion": "1",
	})
	if err != nil {
		return
	}
	encoded := Encode(envelopeBytes)
	h, err := SignHeaders(credentials, QueueFinishPath, encoded)
	if err != nil {
		return
	}
	finishCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(finishCtx, http.MethodPost, c.GatewayURL+QueueFinishPath+"?Encode=1", strings.NewReader(encoded))
	if err != nil {
		return
	}
	req.Header = h
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	_ = resp.Body.Close()
}

func (c *Client) ChatStream(ctx context.Context, credentials Credentials, body map[string]any, emit func(map[string]any) error) error {
	startedAt := time.Now()
	wireBody := finalizeWireBody(body)
	plain, err := json.Marshal(wireBody)
	if err != nil {
		return err
	}
	encoded := Encode(plain)
	h, err := SignHeaders(credentials, ChatPath, encoded)
	if err != nil {
		return err
	}
	h.Set("Accept", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	modelKey := ""
	modelSource := "system"
	if cfg, ok := wireBody["model_config"].(map[string]any); ok {
		if k := fmt.Sprint(cfg["key"]); k != "" && k != "<nil>" {
			modelKey = k
			h.Set("x-model-key", k)
		}
		if s := fmt.Sprint(cfg["source"]); s != "" && s != "<nil>" {
			modelSource = s
		}
	}
	h.Set("x-model-source", modelSource)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.GatewayURL+ChatPath+"?FetchKeys=llm_model_result&AgentId=agent_common&Encode=1", strings.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header = h
	response, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != 200 {
		if response.StatusCode == http.StatusTooManyRequests {
			return &RateLimitError{Message: "Qoder 请求受限，请稍后重试", RetryAfter: retryAfter(response.Header.Get("Retry-After"))}
		}
		if response.StatusCode == 406 {
			return &Error{400, "Qoder 内容安全检查拦截了本次会话（406），请开启新会话重试"}
		}
		return &Error{response.StatusCode, fmt.Sprintf("聊天接口返回 HTTP %d", response.StatusCode)}
	}
	err = ReadChunks(response.Body, emit)
	if err != nil {
		var limited *RateLimitError
		if errors.As(err, &limited) && limited.Code == "10605" {
			requestSetID, _ := wireBody["request_set_id"].(string)
			c.releaseQueueLease(credentials, requestSetID, modelKey, startedAt)
		}
	}
	return err
}
