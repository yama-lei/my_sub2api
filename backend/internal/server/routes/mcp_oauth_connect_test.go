package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type connectAPIKeyRepo struct {
	service.APIKeyRepository
	created []*service.APIKey
}

func (r *connectAPIKeyRepo) Create(_ context.Context, key *service.APIKey) error {
	key.ID = int64(100 + len(r.created))
	r.created = append(r.created, key)
	return nil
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
