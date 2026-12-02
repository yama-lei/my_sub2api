package managementmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type testTokenAuth struct {
	mu         sync.Mutex
	principals map[string]*service.MCPPrincipal
}

func (a *testTokenAuth) Authenticate(_ context.Context, token string) (*service.MCPPrincipal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.principals[token]; p != nil {
		copy := *p
		if copy.Resource == "" {
			copy.Resource = "https://platform.example/api/v1/mcp"
		}
		return &copy, nil
	}
	return nil, service.ErrMCPOAuthInvalidToken
}

func newTestEndpoint(dispatcher http.Handler) (*gin.Engine, *testTokenAuth) {
	gin.SetMode(gin.TestMode)
	auth := &testTokenAuth{principals: map[string]*service.MCPPrincipal{
		"reader":       {UserID: 1, GrantID: "one", Role: service.RoleUser, Scope: service.MCPScopeUser, ReadOnly: true},
		"writer":       {UserID: 1, GrantID: "two", Role: service.RoleUser, Scope: service.MCPScopeUser},
		"other":        {UserID: 2, GrantID: "three", Role: service.RoleUser, Scope: service.MCPScopeUser},
		"admin":        {UserID: 3, GrantID: "four", Role: service.RoleAdmin, Scope: service.MCPScopeAdmin},
		"admin-reader": {UserID: 3, GrantID: "five", Role: service.RoleAdmin, Scope: service.MCPScopeAdmin, ReadOnly: true},
	}}
	r := gin.New()
	r.Any("/api/v1/mcp", Authenticate(auth, []string{"https://console.example"}, func(context.Context) (string, error) {
		return "https://platform.example/api/v1/mcp", nil
	}), gin.WrapH(NewHandler(dispatcher, []string{"https://console.example"})))
	return r, auth
}

func rpc(t *testing.T, handler http.Handler, token, method string, params any) (int, map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", "http://platform.example/api/v1/mcp", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var result map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result), w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	return w.Code, result
}

func rpcObject(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	require.True(t, ok, "expected JSON object, got %T", value)
	return object
}

// testRouter registers a representative slice of the management API behind the
// same DispatchAuth gates as production; every route answers with handle.
func testRouter(handle gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	user := r.Group("/api/v1", DispatchAuth(false))
	user.GET("/user/profile", handle)
	user.GET("/keys", handle)
	user.GET("/keys/:id", handle)
	user.POST("/keys", handle)
	user.DELETE("/keys/:id", handle)
	user.GET("/user/mcp/grants", handle)
	user.PUT("/user/password", handle)
	admin := r.Group("/api/v1/admin", DispatchAuth(true))
	admin.GET("/dashboard/stats", handle)
	admin.GET("/accounts", handle)
	admin.GET("/channels", handle)
	admin.GET("/channels/:id", handle)
	admin.POST("/channels", handle)
	admin.DELETE("/channels/:id", handle)
	admin.GET("/settings/plugin-x", handle)
	return r
}

func toolNames(t *testing.T, result map[string]any) []string {
	t.Helper()
	var names []string
	tools, ok := rpcObject(t, result["result"])["tools"].([]any)
	require.True(t, ok)
	for _, tool := range tools {
		name, ok := rpcObject(t, tool)["name"].(string)
		require.True(t, ok)
		names = append(names, name)
	}
	return names
}

func TestMCPOriginAuthenticationAndRequestLimits(t *testing.T) {
	r, _ := newTestEndpoint(http.NotFoundHandler())
	for _, tc := range []struct {
		origin, token string
		size, status  int
	}{
		{"https://attacker.example", "reader", 0, 403}, {"null", "reader", 0, 403},
		{"https://console.example", "invalid", 0, 401}, {"", "", 0, 401},
		{"https://platform.example", "reader", maxRequestBytes + 1, 413},
	} {
		req := httptest.NewRequest("POST", "http://platform.example/api/v1/mcp", strings.NewReader(strings.Repeat("x", tc.size)))
		req.Header.Set("Origin", tc.origin)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, tc.origin)
	}
	for _, method := range []string{"GET", "DELETE"} {
		req := httptest.NewRequest(method, "http://platform.example/api/v1/mcp", nil)
		req.Header.Set("Authorization", "Bearer reader")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, 405, w.Code)
	}
}

// The SDK's own cross-origin and Content-Type checks must agree with
// Authenticate: allowlisted browser origins and JSON with parameters succeed.
func TestMCPTransportAcceptsAuthenticatedOriginsAndJSONMediaTypes(t *testing.T) {
	r, _ := newTestEndpoint(http.NotFoundHandler())
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	for _, tc := range []struct {
		name, origin, site, contentType string
		status                          int
	}{
		{"native", "", "", "application/json", 200},
		{"same host", "https://platform.example", "same-origin", "application/json", 200},
		{"allowlisted origin", "https://console.example", "cross-site", "application/json", 200},
		{"allowlisted origin without fetch metadata", "https://console.example", "", "application/json", 200},
		{"unlisted origin", "https://attacker.example", "cross-site", "application/json", 403},
		{"json with charset", "", "", "application/json; charset=utf-8", 200},
		{"text body", "", "", "text/plain", 415},
		{"form body", "", "", "application/x-www-form-urlencoded", 415},
	} {
		req := httptest.NewRequest("POST", "http://platform.example/api/v1/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer reader")
		req.Header.Set("Content-Type", tc.contentType)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			req.Header.Set("Sec-Fetch-Site", tc.site)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, "%s: %s", tc.name, w.Body.String())
	}
}

func TestMCPRejectsJSONRPCBatchesBeforeDispatch(t *testing.T) {
	calls := 0
	r, _ := newTestEndpoint(testRouter(func(c *gin.Context) {
		calls++
		c.JSON(200, gin.H{"data": gin.H{}})
	}))
	call := `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"execute","arguments":{"code":"return api.get('/user/profile')"}}}`
	list := `{"jsonrpc":"2.0","id":%d,"method":"tools/list"}`
	batch := "[" + strings.Join([]string{fmt.Sprintf(call, 1), fmt.Sprintf(list, 2), fmt.Sprintf(call, 3)}, ",") + "]"
	for _, tc := range []struct{ name, body, version string }{
		// Without a protocol header the SDK assumes 2025-03-26, which allows batches.
		{"legacy batch", batch, ""},
		{"current batch", batch, "2025-06-18"},
		{"whitespace batch", " \r\n\t" + batch, ""},
		{"scalar", `"tools/list"`, ""},
		{"empty", " ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://platform.example/api/v1/mcp", strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer admin")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tc.version != "" {
				req.Header.Set("MCP-Protocol-Version", tc.version)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		})
	}
	require.Zero(t, calls)
	// A single request without the protocol header is still served.
	req := httptest.NewRequest("POST", "http://platform.example/api/v1/mcp", strings.NewReader(fmt.Sprintf(call, 1)))
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 1, calls)
}

func TestMCPRedactsEveryAuthoritativeCredentialKey(t *testing.T) {
	data := map[string]any{"name": "visible"}
	nested := map[string]any{}
	for _, key := range service.SensitiveCredentialKeys {
		data[key] = "canary-" + key
		nested[strings.ToUpper(key)] = "canary-upper-" + key
	}
	data["credentials"] = map[string]any{"nested": nested}
	data["items"] = []any{nested}
	value := map[string]any{"data": data}
	redactResult(value, false, "")
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "canary")
	require.Contains(t, string(encoded), "visible")
}
