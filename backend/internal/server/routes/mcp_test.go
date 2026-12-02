package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/managementmcp"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func mcpRouteHandlers() *handler.Handlers {
	// Nil method receivers are sufficient for route registration. Individual
	// behavior tests populate only the handlers whose dependencies they exercise.
	return &handler.Handlers{
		Admin:    &handler.AdminHandlers{},
		MCPOAuth: handler.NewMCPOAuthHandler(nil, nil, nil, nil, &config.Config{MCP: config.MCPConfig{PublicURL: "https://platform.example/api/v1/mcp"}}),
	}
}

func mcpRouteNext(c *gin.Context) { c.Next() }

func TestMCPCodeModeDocsTargetRegisteredManagementRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v1 := router.Group("/api/v1")
	h := mcpRouteHandlers()
	require.NotPanics(t, func() {
		RegisterUserRoutes(v1, h, middleware.JWTAuthMiddleware(mcpRouteNext), middleware.AuditLogMiddleware(mcpRouteNext), nil, nil)
		RegisterAdminRoutes(v1, h, middleware.AdminAuthMiddleware(mcpRouteNext), middleware.AuditLogMiddleware(mcpRouteNext), middleware.StepUpAuthMiddleware(mcpRouteNext), nil, nil)
	})
	registered := map[string]bool{}
	for _, route := range router.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	// Code-mode docs are generated from the console's API client. Nearly every
	// documented endpoint must exist; a large mismatch means the docs are stale.
	documented, missing := managementmcp.DocumentedEndpoints(), []string{}
	require.NotEmpty(t, documented)
	normalize := func(path string) string {
		parts := strings.Split(path, "/")
		for i, part := range parts {
			if strings.HasPrefix(part, ":") {
				parts[i] = ":"
			}
		}
		return strings.Join(parts, "/")
	}
	templates := map[string]bool{}
	for key := range registered {
		templates[normalize(key)] = true
	}
	// Login, setup, payment checkout and public pages are not management routes
	// and are skipped by the MCP catalog.
	nonManagement := []string{"/api/v1/auth/", "/api/v1/setup/", "/api/v1/payment/", "/api/v1/admin/payment/", "/api/v1/settings/public", "/api/v1/model-plaza"}
	management := 0
	for _, endpoint := range documented {
		skip := false
		for _, prefix := range nonManagement {
			skip = skip || strings.Contains(endpoint, " "+prefix)
		}
		if skip {
			continue
		}
		management++
		if !templates[normalize(endpoint)] {
			missing = append(missing, endpoint)
		}
	}
	require.Less(t, len(missing)*20, management, "most documented endpoints must be registered; missing: %v", missing)
	for _, core := range []string{"GET /api/v1/admin/accounts", "POST /api/v1/admin/channels", "DELETE /api/v1/admin/channels/:id", "GET /api/v1/keys/:id"} {
		require.True(t, templates[normalize(core)], core)
	}

	// Exercise the real factory as well: transport setup must not introduce
	// duplicate Gin paths or panic while building its permission-filtered servers.
	mcpRouter := gin.New()
	require.NotPanics(t, func() {
		RegisterMCPRoutes(mcpRouter.Group("/api/v1"), h, middleware.AuditLogMiddleware(mcpRouteNext), middleware.StepUpAuthMiddleware(mcpRouteNext), nil, nil, nil, nil)
	})
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		w := httptest.NewRecorder()
		mcpRouter.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/mcp", nil))
		require.Equal(t, http.StatusUnauthorized, w.Code, method)
	}
}

type mcpRouteTokenAuth struct{ principal *service.MCPPrincipal }

func (a mcpRouteTokenAuth) Authenticate(context.Context, string) (*service.MCPPrincipal, error) {
	copy := *a.principal
	copy.Resource = "https://platform.example/api/v1/mcp"
	return &copy, nil
}

func newMCPRouteTestEndpoint(h *handler.Handlers, principal *service.MCPPrincipal, settings *service.SettingService, audit middleware.AuditLogMiddleware) *gin.Engine {
	inner := gin.New()
	v1 := inner.Group("/api/v1")
	RegisterUserRoutes(v1, h, middleware.JWTAuthMiddleware(managementmcp.DispatchAuth(false)), audit, settings, nil)
	RegisterAdminRoutes(v1, h, middleware.AdminAuthMiddleware(managementmcp.DispatchAuth(true)), audit, middleware.StepUpAuthMiddleware(mcpRouteNext), settings, nil)
	outer := gin.New()
	outer.POST("/api/v1/mcp", managementmcp.Authenticate(mcpRouteTokenAuth{principal: principal}, nil, h.MCPOAuth.ResourceURL), gin.WrapH(managementmcp.NewHandler(inner, nil)))
	return outer
}

type mcpRouteCall struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

// mcpRouteToolPayload is the JSON written by the code-mode execute tool.
type mcpRouteToolPayload struct {
	Calls  []mcpRouteCall  `json:"calls"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Logs   string          `json:"logs"`
}

// Status is the HTTP status of the last API call the code made.
func (p mcpRouteToolPayload) Status() int {
	if len(p.Calls) == 0 {
		return 0
	}
	return p.Calls[len(p.Calls)-1].Status
}

type mcpRouteToolResult struct {
	Result struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		// Payload is decoded from the single text block that carries the result.
		Payload mcpRouteToolPayload `json:"-"`
	} `json:"result"`
	Error json.RawMessage `json:"error"`
}

// decodeMCPRouteToolResult requires exactly one JSON text block, so results are
// never duplicated into structuredContent.
func decodeMCPRouteToolResult(t *testing.T, raw []byte) mcpRouteToolResult {
	t.Helper()
	var result mcpRouteToolResult
	require.NoError(t, json.Unmarshal(raw, &result), string(raw))
	require.Empty(t, result.Error, string(raw))
	require.Empty(t, result.Result.StructuredContent, string(raw))
	require.Len(t, result.Result.Content, 1, string(raw))
	require.Equal(t, "text", result.Result.Content[0].Type)
	require.NoError(t, json.Unmarshal([]byte(result.Result.Content[0].Text), &result.Result.Payload), string(raw))
	return result
}

func executeMCPRoute(t *testing.T, endpoint http.Handler, code string) mcpRouteToolResult {
	t.Helper()
	return callMCPRouteTool(t, endpoint, managementmcp.ExecuteTool, map[string]any{"code": code})
}

func callMCPRouteTool(t *testing.T, endpoint http.Handler, name string, args map[string]any) mcpRouteToolResult {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	endpoint.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return decodeMCPRouteToolResult(t, w.Body.Bytes())
}

type mcpRouteAPIKeyRepo struct{ service.APIKeyRepository }

func (r *mcpRouteAPIKeyRepo) GetByID(context.Context, int64) (*service.APIKey, error) {
	return &service.APIKey{ID: 9, UserID: 7, Name: "owner-key", Key: "must-not-leak", Status: service.StatusActive}, nil
}

func TestMCPDispatchRetainsRealAPIKeyOwnershipAndAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := mcpRouteHandlers()
	h.APIKey = handler.NewAPIKeyHandler(service.NewAPIKeyService(&mcpRouteAPIKeyRepo{}, nil, nil, nil, nil, nil, nil))
	for _, userID := range []int64{7, 8} {
		principal := &service.MCPPrincipal{GrantID: "test", UserID: userID, Role: service.RoleUser, Scope: service.MCPScopeUser, ReadOnly: true}
		auditCalls := 0
		audit := middleware.AuditLogMiddleware(func(c *gin.Context) {
			subject, ok := middleware.GetAuthSubjectFromContext(c)
			require.True(t, ok)
			require.Equal(t, userID, subject.UserID)
			require.Equal(t, "/api/v1/keys/:id", c.FullPath())
			require.Equal(t, managementmcp.AuthMethod, c.GetString("auth_method"))
			auditCalls++
			c.Next()
		})
		result := executeMCPRoute(t, newMCPRouteTestEndpoint(h, principal, nil, audit), `return api.get("/keys/9")`)
		require.Equal(t, 1, auditCalls)
		text := result.Result.Content[0].Text
		require.NotContains(t, text, "must-not-leak")
		if userID == 7 {
			require.False(t, result.Result.IsError, text)
			require.Equal(t, http.StatusOK, result.Result.Payload.Status())
			require.Contains(t, string(result.Result.Payload.Result), "owner-key")
		} else {
			require.True(t, result.Result.IsError)
			require.Equal(t, http.StatusNotFound, result.Result.Payload.Status())
			require.NotContains(t, text, "owner-key")
		}
	}
}

type mcpRouteSettingsRepo struct {
	service.SettingRepository
	values map[string]string
}

func (r *mcpRouteSettingsRepo) GetValue(_ context.Context, key string) (string, error) {
	if value, ok := r.values[key]; ok {
		return value, nil
	}
	return "", service.ErrSettingNotFound
}

func (r *mcpRouteSettingsRepo) SetMultiple(_ context.Context, values map[string]string) error {
	for key, value := range values {
		r.values[key] = value
	}
	return nil
}

func TestMCPDispatchRetainsBackendModeAndAdminCompliance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := service.NewSettingService(&mcpRouteSettingsRepo{values: map[string]string{}}, &config.Config{})
	// UpdateSettings also updates the global backend-mode cache. Reset it on
	// cleanup so this integration test cannot affect unrelated route tests.
	require.NoError(t, settings.UpdateSettings(context.Background(), &service.SystemSettings{BackendModeEnabled: true}))
	t.Cleanup(func() {
		require.NoError(t, settings.UpdateSettings(context.Background(), &service.SystemSettings{BackendModeEnabled: false}))
	})
	h := mcpRouteHandlers()
	user := &service.MCPPrincipal{GrantID: "user", UserID: 7, Role: service.RoleUser, Scope: service.MCPScopeUser, ReadOnly: true}
	result := executeMCPRoute(t, newMCPRouteTestEndpoint(h, user, settings, middleware.AuditLogMiddleware(mcpRouteNext)), `return api.get("/user/profile")`)
	require.True(t, result.Result.IsError)
	require.Equal(t, http.StatusForbidden, result.Result.Payload.Status())
	require.Contains(t, result.Result.Payload.Error, "Backend mode is active")

	admin := &service.MCPPrincipal{GrantID: "admin", UserID: 8, Role: service.RoleAdmin, Scope: service.MCPScopeAdmin, ReadOnly: true}
	result = executeMCPRoute(t, newMCPRouteTestEndpoint(h, admin, settings, middleware.AuditLogMiddleware(mcpRouteNext)), `return api.get("/admin/dashboard/stats")`)
	require.True(t, result.Result.IsError)
	require.Equal(t, http.StatusLocked, result.Result.Payload.Status())
	require.Contains(t, result.Result.Payload.Error, "ADMIN_COMPLIANCE_ACK_REQUIRED")
}

func TestMCPCodeModeUsesRealRoutePermissions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := mcpRouteHandlers()
	h.APIKey = handler.NewAPIKeyHandler(service.NewAPIKeyService(&mcpRouteAPIKeyRepo{}, nil, nil, nil, nil, nil, nil))
	user := &service.MCPPrincipal{GrantID: "code", UserID: 7, Role: service.RoleUser, Scope: service.MCPScopeUser, ReadOnly: true}
	auditCalls := 0
	audit := middleware.AuditLogMiddleware(func(c *gin.Context) {
		require.Equal(t, "/api/v1/keys/:id", c.FullPath())
		require.Equal(t, managementmcp.AuthMethod, c.GetString("auth_method"))
		auditCalls++
		c.Next()
	})
	endpoint := newMCPRouteTestEndpoint(h, user, nil, audit)

	// A user-scope read-only grant cannot reach admin routes, MCP grant
	// management or writes; refusals are catchable inside the script.
	result := executeMCPRoute(t, endpoint, `
		const key = api.get("/keys/9");
		const denied = [];
		for (const f of [() => api.get("/admin/dashboard/stats"), () => api.get("/user/mcp/grants"), () => api.delete("/keys/9")]) {
			try { f(); denied.push("allowed") } catch (e) { denied.push(e.status) }
		}
		return {name: key.name, denied};`)
	require.False(t, result.Result.IsError, result.Result.Content[0].Text)
	require.JSONEq(t, `{"name":"owner-key","denied":[403,404,403]}`, string(result.Result.Payload.Result))
	require.NotContains(t, result.Result.Content[0].Text, "must-not-leak")
	require.Equal(t, 1, auditCalls)

	search := callMCPRouteTool(t, endpoint, managementmcp.SearchTool, map[string]any{})
	text := search.Result.Content[0].Text
	require.Contains(t, text, `"/keys"`)
	require.NotContains(t, text, "/admin/")
	require.NotContains(t, text, "/user/mcp")

	admin := &service.MCPPrincipal{GrantID: "admin", UserID: 1, Role: service.RoleAdmin, Scope: service.MCPScopeAdmin}
	adminEndpoint := newMCPRouteTestEndpoint(h, admin, nil, middleware.AuditLogMiddleware(mcpRouteNext))
	search = callMCPRouteTool(t, adminEndpoint, managementmcp.SearchTool, map[string]any{"query": "删除 渠道"})
	require.Contains(t, search.Result.Content[0].Text, `"DELETE"`)
	doc := callMCPRouteTool(t, adminEndpoint, managementmcp.DocTool, map[string]any{"method": "POST", "path": "/admin/channels"})
	require.False(t, doc.Result.IsError)
	require.Contains(t, doc.Result.Content[0].Text, "typescript_types")
}
