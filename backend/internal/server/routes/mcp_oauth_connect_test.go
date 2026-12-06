package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type connectAPIKeyRepo struct {
	service.APIKeyRepository
	created []*service.APIKey
}

func (r *connectAPIKeyRepo) Create(_ context.Context, key *service.APIKey) error {
	key.ID = int64(100 + len(r.created))
	if key.Status == "" {
		key.Status = service.StatusAPIKeyActive
	}
	r.created = append(r.created, key)
	return nil
}

func (r *connectAPIKeyRepo) ListByUserID(_ context.Context, userID int64, _ pagination.PaginationParams, filters service.APIKeyListFilters) ([]service.APIKey, *pagination.PaginationResult, error) {
	out := []service.APIKey{}
	for _, k := range r.created {
		if k.UserID != userID {
			continue
		}
		if filters.Status != "" && k.Status != filters.Status {
			continue
		}
		if filters.GroupID != nil && (k.GroupID == nil || *k.GroupID != *filters.GroupID) {
			continue
		}
		out = append(out, *k)
	}
	return out, &pagination.PaginationResult{Total: int64(len(out)), Page: 1, PageSize: 50, Pages: 1}, nil
}

func (r *connectAPIKeyRepo) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	for _, k := range r.created {
		if k.ID == id {
			clone := *k
			return &clone, nil
		}
	}
	return nil, service.ErrAPIKeyNotFound
}

func (r *connectAPIKeyRepo) Update(_ context.Context, key *service.APIKey, fields service.APIKeyUpdateFields) error {
	for _, k := range r.created {
		if k.ID == key.ID {
			if fields.GroupID {
				k.GroupID = key.GroupID
			}
			return nil
		}
	}
	return service.ErrAPIKeyNotFound
}

type connectGroupRepo struct {
	service.GroupRepository
	groups []service.Group
}

func (r *connectGroupRepo) ListActive(_ context.Context) ([]service.Group, error) {
	return append([]service.Group(nil), r.groups...), nil
}

func (r *connectGroupRepo) GetByID(_ context.Context, id int64) (*service.Group, error) {
	for i := range r.groups {
		if r.groups[i].ID == id {
			g := r.groups[i]
			return &g, nil
		}
	}
	return nil, service.ErrGroupNotFound
}

type connectSubRepo struct {
	service.UserSubscriptionRepository
}

func (r *connectSubRepo) ListActiveByUserID(_ context.Context, _ int64) ([]service.UserSubscription, error) {
	return nil, nil
}

func TestMCPOAuthConnectIdentifiesUserAndProvisionsKey(t *testing.T) {
	repo := &connectAPIKeyRepo{}
	f := newMCPOAuthHTTPFixture(t, service.RoleUser, repo)
	f.users.user.Username = "alice"
	_, write := f.authorize(t, service.MCPScopeUser, false)

	info := f.request(t, http.MethodGet, "/api/v1/mcp/oauth/userinfo", write.AccessToken, "", nil, false)
	require.Equal(t, http.StatusOK, info.status, string(info.body))
	var body struct {
		Data map[string]string `json:"data"`
	}
	require.NoError(t, json.Unmarshal(info.body, &body))
	require.Equal(t, map[string]string{"sub": "7", "email": "mcp@example.com", "username": "alice", "role": service.RoleUser}, body.Data)
	require.Equal(t, "no-store", info.header.Get("Cache-Control"))

	created := f.json(t, http.MethodPost, "/api/v1/mcp/oauth/keys", write.AccessToken, map[string]any{"name": "gense"})
	require.Equal(t, http.StatusOK, created.status, string(created.body))
	require.Len(t, repo.created, 1)
	require.Equal(t, int64(7), repo.created[0].UserID)
	var key struct {
		Data struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(created.body, &key))
	require.Equal(t, repo.created[0].Key, key.Data.Key, "the client receives the new key's secret once")
}

func TestMCPOAuthConnectBoundaries(t *testing.T) {
	repo := &connectAPIKeyRepo{}
	f := newMCPOAuthHTTPFixture(t, service.RoleUser, repo)
	_, readOnly := f.authorize(t, service.MCPScopeUser, true)

	// A read-only grant can identify the user but cannot create keys.
	require.Equal(t, http.StatusOK, f.request(t, http.MethodGet, "/api/v1/mcp/oauth/userinfo", readOnly.AccessToken, "", nil, false).status)
	denied := f.json(t, http.MethodPost, "/api/v1/mcp/oauth/keys", readOnly.AccessToken, map[string]any{"name": "gense"})
	require.Equal(t, http.StatusForbidden, denied.status, string(denied.body))
	require.Empty(t, repo.created)

	// Browser sessions, inference keys and refresh tokens are not connect credentials.
	for _, credential := range []string{"", "browser-session", "sk-inference-key", readOnly.RefreshToken} {
		res := f.request(t, http.MethodGet, "/api/v1/mcp/oauth/userinfo", credential, "", nil, false)
		require.Equal(t, http.StatusUnauthorized, res.status, credential)
	}

	// The public OAuth protocol endpoints next to it stay unauthenticated.
	reg := f.json(t, http.MethodPost, "/api/v1/mcp/oauth/register", "", map[string]any{"redirect_uris": []string{"https://app.example/callback"}})
	require.Equal(t, http.StatusCreated, reg.status, string(reg.body))
}

func TestAppConnectOAuthFlowSilentReauthKeyReuseAndIsolation(t *testing.T) {
	repo := &connectAPIKeyRepo{}
	groups := &connectGroupRepo{groups: []service.Group{
		{ID: 10, Name: "OpenAI", Platform: service.PlatformOpenAI, Status: service.StatusAPIKeyActive},
		{ID: 20, Name: "All-In-One", Platform: service.PlatformComposite, Status: service.StatusAPIKeyActive},
	}}
	f := newMCPOAuthHTTPFixtureWithGroups(t, service.RoleUser, groups, &connectSubRepo{}, repo)
	f.users.user.Username = "alice"

	// 1. Discovery advertises App Connect endpoints and scope.
	metaRes := f.request(t, http.MethodGet, "/.well-known/oauth-authorization-server", "", "", nil, false)
	require.Equal(t, http.StatusOK, metaRes.status, string(metaRes.body))
	var meta map[string]any
	require.NoError(t, json.Unmarshal(metaRes.body, &meta))
	require.Equal(t, f.server.URL+"/oauth/connect/authorize", meta["connect_authorization_endpoint"])
	require.Equal(t, f.server.URL+"/api/v1/connect/userinfo", meta["connect_userinfo_endpoint"])
	require.Equal(t, f.server.URL+"/api/v1/connect/key", meta["connect_key_endpoint"])

	// 2. Register a Connect client and preview consent (first time: no auto_redirect_url).
	regRes := f.json(t, http.MethodPost, "/api/v1/mcp/oauth/register", "", map[string]any{
		"client_name":   "Gense",
		"redirect_uris": []string{"https://gense.example/api/auth/sub2api/callback"},
		"grant_types":   []string{"authorization_code"},
	})
	require.Equal(t, http.StatusCreated, regRes.status, string(regRes.body))
	var reg struct {
		ClientID string `json:"client_id"`
	}
	require.NoError(t, json.Unmarshal(regRes.body, &reg))

	auth := mcpOAuthRouteAuthorization(reg.ClientID, f.cfg.MCP.PublicURL)
	auth.RedirectURI = "https://gense.example/api/auth/sub2api/callback"
	auth.Scope = service.OAuthScopeConnect
	auth.State = "st-1"

	preview, err := f.oauth.Preview(context.Background(), f.users.user.ID, auth, f.cfg.MCP.PublicURL)
	require.NoError(t, err)
	require.Equal(t, service.OAuthScopeConnect, preview.Scope)
	require.Empty(t, preview.AutoRedirectURL)

	// 3. Approve Connect consent -> exchange code -> no refresh token issued.
	redirectURL, err := f.oauth.Decide(context.Background(), f.users.user.ID, service.MCPOAuthConsentInput{
		Authorization: auth,
		Approved:      true,
		Scope:         service.MCPScopeConnect,
	}, f.cfg.MCP.PublicURL)
	require.NoError(t, err)
	parsed, err := url.Parse(redirectURL)
	require.NoError(t, err)
	code := parsed.Query().Get("code")
	require.NotEmpty(t, code)

	tok, err := f.oauth.Token(context.Background(), service.MCPOAuthTokenInput{
		GrantType:    "authorization_code",
		ClientID:     reg.ClientID,
		Code:         code,
		RedirectURI:  auth.RedirectURI,
		CodeVerifier: mcpOAuthRouteVerifier,
		Resource:     f.cfg.MCP.PublicURL,
		Scope:        service.OAuthScopeConnect,
	}, f.cfg.MCP.PublicURL)
	require.NoError(t, err)
	require.Equal(t, service.OAuthScopeConnect, tok.Scope)
	require.Empty(t, tok.RefreshToken, "connect grants do not issue refresh tokens")

	// 4. Connect token works on /api/v1/connect/userinfo and /api/v1/connect/key.
	uiRes := f.request(t, http.MethodGet, "/api/v1/connect/userinfo", tok.AccessToken, "", nil, false)
	require.Equal(t, http.StatusOK, uiRes.status, string(uiRes.body))

	firstKey := f.json(t, http.MethodPost, "/api/v1/connect/key", tok.AccessToken, map[string]any{"app_name": "Gense"})
	require.Equal(t, http.StatusOK, firstKey.status, string(firstKey.body))
	var keyResp struct {
		Data struct {
			Key           string `json:"key"`
			GroupID       int64  `json:"group_id"`
			GroupPlatform string `json:"group_platform"`
			Created       bool   `json:"created"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(firstKey.body, &keyResp))
	require.True(t, keyResp.Data.Created)
	require.Equal(t, int64(20), keyResp.Data.GroupID, "composite group preferred over openai")
	require.Equal(t, service.PlatformComposite, keyResp.Data.GroupPlatform)

	// Calling /api/v1/connect/key a second time reuses the same key idempotently.
	secondKey := f.json(t, http.MethodPost, "/api/v1/connect/key", tok.AccessToken, map[string]any{"app_name": "Gense"})
	require.Equal(t, http.StatusOK, secondKey.status, string(secondKey.body))
	var keyResp2 struct {
		Data struct {
			Key     string `json:"key"`
			GroupID int64  `json:"group_id"`
			Created bool   `json:"created"`
			Updated bool   `json:"updated"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(secondKey.body, &keyResp2))
	require.False(t, keyResp2.Data.Created)
	require.False(t, keyResp2.Data.Updated)
	require.Equal(t, int64(20), keyResp2.Data.GroupID)
	require.Equal(t, keyResp.Data.Key, keyResp2.Data.Key)
	require.Len(t, repo.created, 1)

	// Re-login with a different default group_id and update_group=false preserves the key's existing group.
	preserved := f.json(t, http.MethodPost, "/api/v1/connect/key", tok.AccessToken, map[string]any{"app_name": "Gense", "group_id": 10})
	require.Equal(t, http.StatusOK, preserved.status, string(preserved.body))
	require.NoError(t, json.Unmarshal(preserved.body, &keyResp2))
	require.False(t, keyResp2.Data.Created)
	require.False(t, keyResp2.Data.Updated)
	require.Equal(t, int64(20), keyResp2.Data.GroupID)
	require.Equal(t, keyResp.Data.Key, keyResp2.Data.Key)
	require.Len(t, repo.created, 1)

	// With update_group=true, rebinds the same key in place to group 10 without creating a duplicate key.
	rebound := f.json(t, http.MethodPost, "/api/v1/connect/key", tok.AccessToken, map[string]any{"app_name": "Gense", "group_id": 10, "update_group": true})
	require.Equal(t, http.StatusOK, rebound.status, string(rebound.body))
	require.NoError(t, json.Unmarshal(rebound.body, &keyResp2))
	require.False(t, keyResp2.Data.Created)
	require.True(t, keyResp2.Data.Updated)
	require.Equal(t, int64(10), keyResp2.Data.GroupID)
	require.Equal(t, keyResp.Data.Key, keyResp2.Data.Key)
	require.Len(t, repo.created, 1)

	// 5. Connect token MUST be rejected by management MCP tools with 403.
	mcpRes := f.json(t, http.MethodPost, "/api/v1/mcp", tok.AccessToken, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/list",
	})
	require.Equal(t, http.StatusForbidden, mcpRes.status, string(mcpRes.body))

	// 6. Returning user with a newly registered client_id (e.g. after Gense restart)
	// for the same client_name + redirect_uri gets silent re-auth!
	regRes2 := f.json(t, http.MethodPost, "/api/v1/mcp/oauth/register", "", map[string]any{
		"client_name":   "Gense",
		"redirect_uris": []string{"https://gense.example/api/auth/sub2api/callback"},
		"grant_types":   []string{"authorization_code"},
	})
	require.Equal(t, http.StatusCreated, regRes2.status)
	var reg2 struct {
		ClientID string `json:"client_id"`
	}
	require.NoError(t, json.Unmarshal(regRes2.body, &reg2))
	auth2 := mcpOAuthRouteAuthorization(reg2.ClientID, f.cfg.MCP.PublicURL)
	auth2.RedirectURI = "https://gense.example/api/auth/sub2api/callback"
	auth2.Scope = service.OAuthScopeConnect
	auth2.State = "st-2"

	silentPreview, err := f.oauth.Preview(context.Background(), f.users.user.ID, auth2, f.cfg.MCP.PublicURL)
	require.NoError(t, err)
	require.NotEmpty(t, silentPreview.AutoRedirectURL, "returning user should silently re-authenticate")
	// Only 1 active connect grant should remain (prior grant replaced).
	grants, err := f.oauth.ListGrants(context.Background(), f.users.user.ID)
	require.NoError(t, err)
	active := 0
	for _, g := range grants {
		if g.RevokedAt == nil {
			active++
		}
	}
	require.Equal(t, 1, active)

	// Passing prompt=consent forces the consent screen instead of silent redirect.
	auth2.Prompt = "consent"
	forcedPreview, err := f.oauth.Preview(context.Background(), f.users.user.ID, auth2, f.cfg.MCP.PublicURL)
	require.NoError(t, err)
	require.Empty(t, forcedPreview.AutoRedirectURL)
}
