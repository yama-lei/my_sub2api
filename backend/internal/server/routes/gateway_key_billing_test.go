package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/web"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type keyBillingRouteAPIKeyRepo struct {
	service.APIKeyRepository
	apiKey *service.APIKey
}

func (r *keyBillingRouteAPIKeyRepo) GetByKeyForAuth(_ context.Context, key string) (*service.APIKey, error) {
	if r.apiKey == nil || key != r.apiKey.Key {
		return nil, service.ErrAPIKeyNotFound
	}
	clone := *r.apiKey
	return &clone, nil
}

type keyBillingRouteRateRepo struct {
	service.UserGroupRateRepository
	lookupCalls int
}

type keyBillingRouteGroupRepo struct {
	service.GroupRepository
	group *service.Group
}

func (r *keyBillingRouteGroupRepo) GetByIDLite(_ context.Context, id int64) (*service.Group, error) {
	if r.group == nil || id != r.group.ID {
		return nil, service.ErrGroupNotFound
	}
	return r.group, nil
}

func (r *keyBillingRouteRateRepo) GetByUserAndGroup(context.Context, int64, int64) (*float64, error) {
	r.lookupCalls++
	return nil, nil
}

func (r *keyBillingRouteRateRepo) GetRPMOverrideByUserAndGroup(context.Context, int64, int64) (*int, error) {
	return nil, nil
}

func newKeyBillingRouteTestRouter(runMode string, groups service.GroupRepository) (*gin.Engine, *keyBillingRouteRateRepo, string) {
	gin.SetMode(gin.TestMode)
	group := &service.Group{
		ID:               42,
		Name:             "标准分组",
		Description:      "共享账号",
		I18n:             service.GroupI18n{"en": {Name: "Standard"}},
		Status:           service.StatusActive,
		Hydrated:         true,
		Platform:         service.PlatformOpenAI,
		SubscriptionType: service.SubscriptionTypeStandard,
		RateMultiplier:   0.75,
	}
	user := &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive, Balance: 10}
	var groupID *int64
	var apiKeyGroup *service.Group
	if runMode != config.RunModeSimple {
		groupID = &group.ID
		apiKeyGroup = group
	}
	apiKey := &service.APIKey{
		ID:      100,
		UserID:  user.ID,
		Key:     "billing-route-test-key",
		Status:  service.StatusActive,
		User:    user,
		GroupID: groupID,
		Group:   apiKeyGroup,
	}
	cfg := &config.Config{RunMode: runMode}
	rateRepo := &keyBillingRouteRateRepo{}
	if groups == nil {
		groups = &keyBillingRouteGroupRepo{group: group}
	}
	apiKeyService := service.NewAPIKeyService(
		&keyBillingRouteAPIKeyRepo{apiKey: apiKey}, nil, groups, nil, rateRepo, nil, cfg,
	)
	gatewayService := service.NewGatewayService(
		nil, nil, nil, nil, nil, nil, rateRepo, nil, cfg, nil, nil, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	openAIGatewayService := service.NewOpenAIGatewayService(
		nil, nil, nil, nil, nil, rateRepo, nil, cfg, nil, nil, nil,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
	)
	gatewayHandler := handler.NewGatewayHandler(
		gatewayService, openAIGatewayService, nil, nil, nil, nil, nil, nil,
		apiKeyService, nil, nil, nil, nil, cfg, nil,
	)

	router := gin.New()
	if web.HasEmbeddedFrontend() {
		router.Use(web.ServeEmbeddedFrontend())
	}
	RegisterGatewayRoutes(
		router,
		&handler.Handlers{Gateway: gatewayHandler, OpenAIGateway: &handler.OpenAIGatewayHandler{}},
		servermiddleware.NewAPIKeyAuthMiddleware(apiKeyService, nil, cfg),
		apiKeyService,
		nil,
		nil,
		nil,
		nil,
		cfg,
	)
	return router, rateRepo, apiKey.Key
}

func TestGatewayRoutesKeyBillingInfoPathIsRegistered(t *testing.T) {
	router := newGatewayRoutesTestRouter()

	want := map[string]bool{
		http.MethodGet + " /v1/sub2api/billing":           false,
		http.MethodGet + " /v1/sub2api/group":             false,
		http.MethodPut + " /v1/sub2api/group":             false,
		http.MethodGet + " /v1/sub2api/groups":            false,
		http.MethodGet + " /v1/sub2api/groups/:id/models": false,
	}
	for _, route := range router.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; ok {
			want[key] = true
		}
	}
	for sig, found := range want {
		if !found {
			t.Fatalf("%s should be registered", sig)
		}
	}
}

func TestGatewayRoutesKeyBillingInfoEndToEnd(t *testing.T) {
	t.Run("missing credentials", func(t *testing.T) {
		router, rateRepo, _ := newKeyBillingRouteTestRouter(config.RunModeStandard, nil)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/sub2api/billing", nil))

		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")
		require.NotContains(t, strings.ToLower(w.Body.String()), "<!doctype html>")
		require.Zero(t, rateRepo.lookupCalls)
	})

	t.Run("standard mode", func(t *testing.T) {
		router, rateRepo, key := newKeyBillingRouteTestRouter(config.RunModeStandard, nil)
		req := httptest.NewRequest(http.MethodGet, "/v1/sub2api/billing", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.NotContains(t, strings.ToLower(w.Body.String()), "<!doctype html>")
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Equal(t, "sub2api.key_billing", body["object"])
		require.NotContains(t, body, "group_name")
		require.NotContains(t, body, "group_description")
		require.Equal(t, 0.75, body["effective_rate_multiplier"])
		require.Equal(t, 1, rateRepo.lookupCalls)
	})

	t.Run("requested group belongs to the calling key", func(t *testing.T) {
		router, _, key := newKeyBillingRouteTestRouter(config.RunModeStandard, nil)
		req := httptest.NewRequest(http.MethodGet, "/v1/sub2api/billing?include=group&group_id=99", nil)
		req.Header.Set("x-api-key", key)
		req.Header.Set("Accept-Language", "en")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Equal(t, "Standard", body["group_name"])
		require.Equal(t, "共享账号", body["group_description"])
		require.Equal(t, 0.75, body["group_rate_multiplier"])
		require.NotContains(t, body, "group_id")
		require.NotContains(t, w.Body.String(), key)
	})

	t.Run("include accepts a list of sections", func(t *testing.T) {
		for query, wantGroup := range map[string]bool{
			"include=group,model_pricing":         true,
			"include=model_pricing,%20group":      true,
			"include=model_pricing&include=group": true,
			"include=group&include=model_pricing": true,
			"include=model_pricing":               false,
			"include=groups":                      false,
			"include=":                            false,
		} {
			router, _, key := newKeyBillingRouteTestRouter(config.RunModeStandard, nil)
			req := httptest.NewRequest(http.MethodGet, "/v1/sub2api/billing?"+query, nil)
			req.Header.Set("x-api-key", key)
			req.Header.Set("Accept-Language", "en")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code, query)
			var body map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body), query)
			require.Equal(t, 0.75, body["effective_rate_multiplier"], query)
			if wantGroup {
				require.Equal(t, "Standard", body["group_name"], query)
			} else {
				require.NotContains(t, body, "group_name", query)
			}
		}
	})

	t.Run("optional group lookup failure preserves billing rates", func(t *testing.T) {
		router, _, key := newKeyBillingRouteTestRouter(config.RunModeStandard, &keyBillingRouteGroupRepo{})
		req := httptest.NewRequest(http.MethodGet, "/v1/sub2api/billing?include=group", nil)
		req.Header.Set("x-api-key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Equal(t, 0.75, body["effective_rate_multiplier"])
		require.NotContains(t, body, "group_name")
	})

	t.Run("simple mode", func(t *testing.T) {
		router, rateRepo, key := newKeyBillingRouteTestRouter(config.RunModeSimple, nil)
		req := httptest.NewRequest(http.MethodGet, "/v1/sub2api/billing", nil)
		req.Header.Set("x-api-key", key)
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)

		require.Equal(t, http.StatusNotFound, w.Code)
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")
		require.NotContains(t, strings.ToLower(w.Body.String()), "<!doctype html>")
		require.JSONEq(t, `{
			"type": "error",
			"error": {
				"type": "not_found_error",
				"message": "Billing information is not supported in simple mode"
			}
		}`, w.Body.String())
		require.Zero(t, rateRepo.lookupCalls)
	})
}

type keyGroupRouteAPIKeyRepo struct {
	service.APIKeyRepository
	apiKey *service.APIKey
	groups map[int64]*service.Group
}

func (r *keyGroupRouteAPIKeyRepo) GetByKeyForAuth(_ context.Context, key string) (*service.APIKey, error) {
	if r.apiKey == nil || key != r.apiKey.Key {
		return nil, service.ErrAPIKeyNotFound
	}
	clone := *r.apiKey
	if clone.GroupID != nil {
		if g, ok := r.groups[*clone.GroupID]; ok {
			gc := *g
			clone.Group = &gc
		}
	}
	return &clone, nil
}

func (r *keyGroupRouteAPIKeyRepo) UpdateLastUsed(_ context.Context, _ int64, _ time.Time) error {
	return nil
}

func (r *keyGroupRouteAPIKeyRepo) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	if r.apiKey == nil || r.apiKey.ID != id {
		return nil, service.ErrAPIKeyNotFound
	}
	clone := *r.apiKey
	return &clone, nil
}

func (r *keyGroupRouteAPIKeyRepo) Update(_ context.Context, key *service.APIKey, fields service.APIKeyUpdateFields) error {
	if r.apiKey == nil || r.apiKey.ID != key.ID {
		return service.ErrAPIKeyNotFound
	}
	if fields.GroupID {
		r.apiKey.GroupID = key.GroupID
		if key.GroupID != nil {
			if g, ok := r.groups[*key.GroupID]; ok {
				gc := *g
				r.apiKey.Group = &gc
			}
		} else {
			r.apiKey.Group = nil
		}
	}
	return nil
}

type keyGroupRouteUserRepo struct {
	service.UserRepository
	user *service.User
}

func (r *keyGroupRouteUserRepo) GetByID(_ context.Context, id int64) (*service.User, error) {
	if r.user == nil || r.user.ID != id {
		return nil, service.ErrUserNotFound
	}
	clone := *r.user
	return &clone, nil
}

type keyGroupRouteGroupRepo struct {
	service.GroupRepository
	groups []service.Group
}

func (r *keyGroupRouteGroupRepo) ListActive(_ context.Context) ([]service.Group, error) {
	return append([]service.Group(nil), r.groups...), nil
}

func (r *keyGroupRouteGroupRepo) GetByID(_ context.Context, id int64) (*service.Group, error) {
	for i := range r.groups {
		if r.groups[i].ID == id {
			g := r.groups[i]
			return &g, nil
		}
	}
	return nil, service.ErrGroupNotFound
}

type keyGroupRouteSubRepo struct {
	service.UserSubscriptionRepository
}

func (r *keyGroupRouteSubRepo) ListActiveByUserID(_ context.Context, _ int64) ([]service.UserSubscription, error) {
	return nil, nil
}

func TestGatewayRoutesSub2APIKeyGroupEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	g1 := service.Group{ID: 10, Name: "Composite", Platform: service.PlatformComposite, Status: service.StatusActive, Hydrated: true, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 1.0}
	g2 := service.Group{ID: 20, Name: "Claude", Platform: service.PlatformAnthropic, Status: service.StatusActive, Hydrated: true, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 1.5}
	gExclusive := service.Group{ID: 30, Name: "VIP Only", Platform: service.PlatformOpenAI, Status: service.StatusActive, Hydrated: true, IsExclusive: true, SubscriptionType: service.SubscriptionTypeStandard, RateMultiplier: 2.0}
	user := &service.User{ID: 7, Role: service.RoleUser, Status: service.StatusActive, Balance: 50}
	initGroupID := g1.ID
	apiKey := &service.APIKey{
		ID:      101,
		UserID:  user.ID,
		Key:     "sk-key-group-test",
		Name:    "Gense",
		Status:  service.StatusActive,
		User:    user,
		GroupID: &initGroupID,
		Group:   &g1,
	}
	keyRepo := &keyGroupRouteAPIKeyRepo{
		apiKey: apiKey,
		groups: map[int64]*service.Group{10: &g1, 20: &g2, 30: &gExclusive},
	}
	cfg := &config.Config{
		RunMode: config.RunModeStandard,
		Gateway: config.GatewayConfig{MaxBodySize: 1024 * 1024},
	}
	apiKeyService := service.NewAPIKeyService(
		keyRepo,
		&keyGroupRouteUserRepo{user: user},
		&keyGroupRouteGroupRepo{groups: []service.Group{g1, g2, gExclusive}},
		&keyGroupRouteSubRepo{},
		&keyBillingRouteRateRepo{},
		nil,
		cfg,
	)
	gatewayHandler := handler.NewGatewayHandler(nil, nil, nil, nil, nil, nil, nil, nil, apiKeyService, nil, nil, nil, nil, cfg, nil)
	router := gin.New()
	RegisterGatewayRoutes(
		router,
		&handler.Handlers{Gateway: gatewayHandler, OpenAIGateway: &handler.OpenAIGatewayHandler{}},
		servermiddleware.NewAPIKeyAuthMiddleware(apiKeyService, nil, cfg),
		apiKeyService, nil, nil, nil, nil, cfg,
	)

	// 1. GET /v1/sub2api/group returns the key's unique bound group.
	req := httptest.NewRequest(http.MethodGet, "/v1/sub2api/group", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey.Key)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var kg struct {
		Object  string `json:"object"`
		KeyID   int64  `json:"key_id"`
		Name    string `json:"name"`
		GroupID *int64 `json:"group_id"`
		Group   *struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Platform string `json:"platform"`
		} `json:"group"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &kg))
	require.Equal(t, "sub2api.key_group", kg.Object)
	require.Equal(t, int64(101), kg.KeyID)
	require.NotNil(t, kg.GroupID)
	require.Equal(t, int64(10), *kg.GroupID)
	require.NotNil(t, kg.Group)
	require.Equal(t, "Composite", kg.Group.Name)

	// 2. GET /v1/sub2api/groups also exposes current_group_id.
	req = httptest.NewRequest(http.MethodGet, "/v1/sub2api/groups", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey.Key)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var listResp struct {
		CurrentGroupID *int64 `json:"current_group_id"`
		Data           []any  `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &listResp))
	require.NotNil(t, listResp.CurrentGroupID)
	require.Equal(t, int64(10), *listResp.CurrentGroupID)
	require.Len(t, listResp.Data, 2) // exclusive group excluded

	// 3. PUT /v1/sub2api/group switches the unrestricted key to group 20 in place.
	req = httptest.NewRequest(http.MethodPut, "/v1/sub2api/group", strings.NewReader(`{"group_id":20}`))
	req.Header.Set("Authorization", "Bearer "+apiKey.Key)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &kg))
	require.NotNil(t, kg.GroupID)
	require.Equal(t, int64(20), *kg.GroupID)
	require.NotNil(t, kg.Group)
	require.Equal(t, "Claude", kg.Group.Name)

	// Subsequent GET reflects the updated binding.
	req = httptest.NewRequest(http.MethodGet, "/v1/sub2api/group", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey.Key)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &kg))
	require.Equal(t, int64(20), *kg.GroupID)

	// 4. Unauthorized exclusive group is rejected with 403.
	req = httptest.NewRequest(http.MethodPut, "/v1/sub2api/group", strings.NewReader(`{"group_id":30}`))
	req.Header.Set("Authorization", "Bearer "+apiKey.Key)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

	// 5. Restricted API key (quota or rate limit) cannot switch its own group.
	apiKey.Quota = 10
	req = httptest.NewRequest(http.MethodPut, "/v1/sub2api/group", strings.NewReader(`{"group_id":10}`))
	req.Header.Set("Authorization", "Bearer "+apiKey.Key)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Equal(t, int64(20), *apiKey.GroupID)
}
