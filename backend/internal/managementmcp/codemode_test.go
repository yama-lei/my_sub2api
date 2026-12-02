package managementmcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type execOutput struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Logs   string          `json:"logs"`
	Calls  []callRecord    `json:"calls"`
}

func callTool(t *testing.T, r http.Handler, token, name string, args map[string]any) (bool, string) {
	t.Helper()
	status, result := rpc(t, r, token, "tools/call", map[string]any{"name": name, "arguments": args})
	require.Equal(t, 200, status)
	require.NotContains(t, result, "error", "unexpected JSON-RPC error: %v", result)
	res := rpcObject(t, result["result"])
	content, ok := res["content"].([]any)
	require.True(t, ok)
	require.Len(t, content, 1)
	require.NotContains(t, res, "structuredContent", "results must not be duplicated")
	text, _ := rpcObject(t, content[0])["text"].(string)
	isError, _ := res["isError"].(bool)
	return isError, text
}

func execute(t *testing.T, r http.Handler, token, code string) (bool, execOutput) {
	t.Helper()
	isError, text := callTool(t, r, token, ExecuteTool, map[string]any{"code": code})
	var out execOutput
	require.NoError(t, json.Unmarshal([]byte(text), &out), text)
	return isError, out
}

func echoRouter() *gin.Engine {
	return testRouter(func(c *gin.Context) {
		subject, _ := middleware.GetAuthSubjectFromContext(c)
		body := map[string]any{}
		_ = c.ShouldBindJSON(&body)
		c.JSON(200, gin.H{"code": 0, "message": "success", "data": gin.H{
			"route": c.Request.Method + " " + c.FullPath(), "user": subject.UserID,
			"query": c.Request.URL.RawQuery, "body": body,
		}})
	})
}

func TestCodeModeExposesOnlyThreeToolsPerGrant(t *testing.T) {
	r, _ := newTestEndpoint(echoRouter())
	status, initialized := rpc(t, r, "reader", "initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"},
	})
	require.Equal(t, 200, status)
	require.Equal(t, "sub2api-management", rpcObject(t, rpcObject(t, initialized["result"])["serverInfo"])["name"])
	for _, token := range []string{"reader", "writer", "admin", "admin-reader"} {
		_, listed := rpc(t, r, token, "tools/list", map[string]any{})
		require.ElementsMatch(t, []string{SearchTool, DocTool, ExecuteTool}, toolNames(t, listed), token)
		for _, tool := range rpcObject(t, listed["result"])["tools"].([]any) {
			obj := rpcObject(t, tool)
			if obj["name"] == ExecuteTool {
				readOnly := rpcObject(t, obj["annotations"])["readOnlyHint"] == true
				require.Equal(t, strings.HasSuffix(token, "reader"), readOnly, token)
			}
		}
	}
}

func TestCodeModeSearchAndDocsFollowGrantPermissions(t *testing.T) {
	r, _ := newTestEndpoint(echoRouter())

	_, text := callTool(t, r, "reader", SearchTool, map[string]any{})
	require.Contains(t, text, `"/user/profile"`)
	require.NotContains(t, text, "/admin")
	require.NotContains(t, text, "/user/mcp", "account-security routes are never exposed")
	require.NotContains(t, text, "/user/password")

	_, text = callTool(t, r, "admin", SearchTool, map[string]any{})
	require.Contains(t, text, `"/admin/channels"`)
	require.Contains(t, text, `"/admin/settings"`)
	require.Less(t, strings.Index(text, `"/admin/channels"`), strings.Index(text, `"/admin/settings"`), "core modules come first")

	_, text = callTool(t, r, "admin", SearchTool, map[string]any{"query": "删除 渠道"})
	var found struct {
		Endpoints []map[string]any `json:"endpoints"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &found))
	require.NotEmpty(t, found.Endpoints)
	require.Equal(t, "DELETE", found.Endpoints[0]["method"])
	require.Equal(t, "/admin/channels/:id", found.Endpoints[0]["path"])

	// Read-only grants do not see write endpoints.
	_, text = callTool(t, r, "admin-reader", SearchTool, map[string]any{"module": "/admin/channels"})
	require.NotContains(t, text, `"DELETE"`)

	isError, text := callTool(t, r, "admin", DocTool, map[string]any{"method": "POST", "path": "/admin/channels"})
	require.False(t, isError, text)
	require.Contains(t, text, "CreateChannelRequest", "docs come from the console's TypeScript client")
	isError, _ = callTool(t, r, "admin", DocTool, map[string]any{"method": "DELETE", "path": "/admin/channels/12"})
	require.False(t, isError, "concrete paths resolve to their template")
	isError, _ = callTool(t, r, "writer", DocTool, map[string]any{"method": "GET", "path": "/admin/channels"})
	require.True(t, isError)
}

func TestCodeModeExecuteDispatchesWithCallerPermissions(t *testing.T) {
	r, _ := newTestEndpoint(echoRouter())

	isError, out := execute(t, r, "reader", `
		const p = api.get("/user/profile", {page_size: 12345678, active: true});
		console.log("route", p.route);
		return p;`)
	require.False(t, isError, out.Error)
	require.JSONEq(t, `{"route":"GET /api/v1/user/profile","user":1,"query":"active=true&page_size=12345678","body":{}}`, string(out.Result))
	require.Equal(t, "route GET /api/v1/user/profile\n", out.Logs)
	require.Equal(t, []callRecord{{Method: "GET", Path: "/user/profile", Status: 200}}, out.Calls)

	// Read-only grants and user grants are refused before dispatch; the code can catch it.
	isError, out = execute(t, r, "reader", `
		const errors = [];
		for (const f of [() => api.post("/keys", {name: "x"}), () => api.get("/admin/dashboard/stats"),
		                 () => api.get("/user/mcp/grants"), () => api.put("/user/password", {}),
		                 () => api.get("/keys/../admin/accounts")]) {
			try { f(); errors.push("allowed"); } catch (e) { errors.push(e.status); }
		}
		return errors;`)
	require.False(t, isError, out.Error)
	require.JSONEq(t, `[403, 403, 404, 404, 0]`, string(out.Result))
	require.Empty(t, out.Calls)

	isError, out = execute(t, r, "admin", `
		const created = api.post("/admin/channels", {name: "c1"});
		const removed = api.delete("/admin/channels/12");
		const own = api.get("/keys/3");
		return [created.route, created.body.name, removed.route, own.user];`)
	require.False(t, isError, out.Error)
	require.JSONEq(t, `["POST /api/v1/admin/channels","c1","DELETE /api/v1/admin/channels/:id",3]`, string(out.Result))
	require.Len(t, out.Calls, 3)
}

func TestCodeModeErrorsBudgetsAndLimits(t *testing.T) {
	failing := testRouter(func(c *gin.Context) {
		if c.Request.Method == "DELETE" {
			c.JSON(400, gin.H{"code": 400, "message": "channel still in use"})
			return
		}
		c.JSON(200, gin.H{"code": 0, "message": "success", "data": gin.H{"credentials": gin.H{"api_key": "sk-leak"}, "name": "visible"}})
	})
	r, _ := newTestEndpoint(failing)

	isError, out := execute(t, r, "admin", `try { api.delete("/admin/channels/1") } catch (e) { return {s: e.status, m: e.message} }`)
	require.False(t, isError)
	require.JSONEq(t, `{"s":400,"m":"HTTP 400 from DELETE /admin/channels/1: channel still in use"}`, string(out.Result))

	isError, out = execute(t, r, "admin", `api.get("/admin/channels"); api.delete("/admin/channels/1");`)
	require.True(t, isError)
	require.Contains(t, out.Error, "channel still in use")
	require.Equal(t, []callRecord{{"GET", "/admin/channels", 200}, {"DELETE", "/admin/channels/1", 400}}, out.Calls)

	isError, out = execute(t, r, "admin", `return api.get("/admin/channels/1")`)
	require.False(t, isError)
	require.NotContains(t, string(out.Result), "sk-leak")
	require.Contains(t, string(out.Result), "visible")

	isError, out = execute(t, r, "admin", `for (let i = 0; i < 100; i++) api.get("/admin/channels");`)
	require.True(t, isError)
	require.Contains(t, out.Error, "call budget")
	require.Len(t, out.Calls, execMaxCalls)

	isError, out = execute(t, r, "admin", `for (let i = 0; i < 100; i++) api.post("/admin/channels", {});`)
	require.True(t, isError)
	require.Contains(t, out.Error, "write budget")
	require.Len(t, out.Calls, execMaxWrites)

	isError, out = execute(t, r, "admin", `return "x".repeat(600 * 1024)`)
	require.True(t, isError)
	require.Contains(t, out.Error, "limit")

	isError, out = execute(t, r, "admin", `await new Promise(() => {})`)
	require.True(t, isError)
	require.Contains(t, out.Error, "never settled")

	isError, out = execute(t, r, "admin", `for (let i = 0; i < 1000; i++) console.log("y".repeat(1000)); return 1`)
	require.False(t, isError)
	require.LessOrEqual(t, len(out.Logs), execMaxLogBytes+64)
	require.Contains(t, out.Logs, "truncated")

	isError, out = execute(t, r, "admin", `typeof require + typeof fetch + typeof setTimeout + typeof process`)
	require.False(t, isError)
	isError, out = execute(t, r, "admin", `return [typeof require, typeof fetch, typeof setTimeout, typeof process]`)
	require.False(t, isError)
	require.JSONEq(t, `["undefined","undefined","undefined","undefined"]`, string(out.Result))

	previous := execTimeout
	execTimeout = 200 * time.Millisecond
	t.Cleanup(func() { execTimeout = previous })
	start := time.Now()
	isError, out = execute(t, r, "admin", `while (true) {}`)
	require.True(t, isError)
	require.Contains(t, out.Error, "timed out")
	require.Less(t, time.Since(start), 5*time.Second)
}

func TestCodeModeIdempotencyKeysAndCreatedKeyReveal(t *testing.T) {
	var keys []string
	router := testRouter(func(c *gin.Context) {
		keys = append(keys, c.GetHeader("Idempotency-Key"))
		c.JSON(201, gin.H{"code": 0, "message": "success", "data": gin.H{"id": 8, "key": "new-secret", "group": gin.H{"key": "unrelated-secret"}}})
	})
	r, _ := newTestEndpoint(router)
	for _, token := range []string{"writer", "writer", "other"} {
		isError, out := execute(t, r, token, `return api.post("/keys", {name: "k"}, {idempotencyKey: "intent-1"})`)
		require.False(t, isError, out.Error)
		require.Contains(t, string(out.Result), "new-secret")
		require.NotContains(t, string(out.Result), "unrelated-secret")
	}
	require.Len(t, keys, 3)
	require.True(t, strings.HasPrefix(keys[0], "mcp-"))
	require.Equal(t, keys[0], keys[1])
	require.NotEqual(t, keys[0], keys[2])

	// Other routes never reveal key fields.
	isError, out := execute(t, r, "writer", `return api.get("/keys/8")`)
	require.False(t, isError)
	require.NotContains(t, string(out.Result), "new-secret")
}

func TestCodeModeCancellationReachesDispatcher(t *testing.T) {
	started, finished := make(chan struct{}), make(chan struct{})
	router := testRouter(func(c *gin.Context) {
		close(started)
		<-c.Request.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	original := httptest.NewRequest("POST", "/api/v1/mcp", nil).WithContext(ctx)
	identity := &authenticatedRequest{principal: &service.MCPPrincipal{UserID: 1, Scope: service.MCPScopeUser, Role: service.RoleUser}, request: original}
	// Simulate an SDK context detached from the HTTP lifetime.
	detached := context.WithValue(context.Background(), requestKey{}, identity)
	go func() {
		defer close(finished)
		runCode(detached, router, newRouteIndex(router), `api.get("/user/profile")`)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("dispatcher did not start")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP cancellation did not reach dispatcher")
	}
}

func TestMCPDispatchAuthCannotBeForgedOrUsedForAnotherRoute(t *testing.T) {
	inner := gin.New()
	inner.GET("/api/v1/user/mcp/grants", DispatchAuth(false), func(c *gin.Context) { t.Error("unexpected credential access") })
	req := httptest.NewRequest("GET", "/api/v1/user/mcp/grants", nil)
	req.Header.Set("Authorization", "Bearer writer")
	w := httptest.NewRecorder()
	inner.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)
	identity := &authenticatedRequest{principal: &service.MCPPrincipal{UserID: 1, Scope: "user"}, request: req}
	ctx := context.WithValue(req.Context(), requestKey{}, identity)
	ctx = context.WithValue(ctx, dispatchKey{}, ToolSpec{Path: "/api/v1/user/profile", Method: "GET", ReadOnly: true})
	w = httptest.NewRecorder()
	inner.ServeHTTP(w, req.WithContext(ctx))
	require.Equal(t, 403, w.Code)
}

func TestRouteIndexMatchesGinPrecedenceAndDeniesSecurityRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	noop := func(*gin.Context) {}
	r.GET("/api/v1/admin/accounts/:id", noop)
	r.GET("/api/v1/admin/accounts/data", noop)
	r.GET("/api/v1/admin/accounts/:id/usage", noop)
	r.GET("/api/v1/files/*path", noop)
	r.GET("/api/v1/user/mcp/grants", noop)
	r.PUT("/api/v1/user/password", noop)
	r.GET("/api/v1/admin/ops/ws/qps", noop)
	idx := newRouteIndex(r)
	require.NotNil(t, idx)
	for path, want := range map[string]string{
		"/api/v1/admin/accounts/12":       "/api/v1/admin/accounts/:id",
		"/api/v1/admin/accounts/data":     "/api/v1/admin/accounts/data",
		"/api/v1/admin/accounts/12/usage": "/api/v1/admin/accounts/:id/usage",
		"/api/v1/files/a/b":               "/api/v1/files/*path",
	} {
		route, ok := idx.match("GET", path)
		require.True(t, ok, path)
		require.Equal(t, want, route.Path, path)
	}
	for _, path := range []string{"/api/v1/user/mcp/grants", "/api/v1/admin/ops/ws/qps", "/api/v1/admin/accounts"} {
		_, ok := idx.match("GET", path)
		require.False(t, ok, path)
	}
	_, ok := idx.match("PUT", "/api/v1/user/password")
	require.False(t, ok)

	for raw, want := range map[string]string{
		"/admin/accounts/12": "/api/v1/admin/accounts/12", "/api/v1/admin/channels": "/api/v1/admin/channels",
		" /keys/3 ": "/api/v1/keys/3", "/admin/models/gpt-4.1:mini": "/api/v1/admin/models/gpt-4.1:mini",
	} {
		got, ok := normalizeGenericPath(raw)
		require.True(t, ok, raw)
		require.Equal(t, want, got)
	}
	for _, raw := range []string{"/admin/../user/password", "/admin/./x", "/admin//x", "/admin/x?y=1", "/admin/x#f", "/admin/%2e%2e", "https://evil/x", "/admin/a b"} {
		_, ok := normalizeGenericPath(raw)
		require.False(t, ok, raw)
	}
}

func TestEmbeddedAPIDocsCoverTheCoreModules(t *testing.T) {
	var file apiDocFile
	require.NoError(t, json.Unmarshal(apiDocsJSON, &file))
	paths := map[string]bool{}
	for _, e := range file.Endpoints {
		paths[e.Method+" "+normalizeTemplate(e.Path)] = true
		for _, name := range e.Types {
			require.Contains(t, file.Types, name, "type table entry for %s", name)
		}
	}
	for _, want := range []string{"GET /admin/accounts", "POST /admin/accounts", "DELETE /admin/channels/:", "POST /admin/channels", "GET /admin/groups", "GET /keys"} {
		require.True(t, paths[want], want)
	}
}
