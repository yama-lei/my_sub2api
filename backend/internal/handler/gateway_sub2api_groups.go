package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/config"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type keyGroupInfoItem struct {
	ID             int64   `json:"id"`
	Name           string  `json:"name"`
	Platform       string  `json:"platform"`
	Description    string  `json:"description,omitempty"`
	RateMultiplier float64 `json:"rate_multiplier"`
	Status         string  `json:"status"`
}

type keyGroupResponse struct {
	Object  string            `json:"object"`
	KeyID   int64             `json:"key_id"`
	Name    string            `json:"name"`
	GroupID *int64            `json:"group_id"`
	Group   *keyGroupInfoItem `json:"group"`
}

type updateKeyGroupRequest struct {
	GroupID int64 `json:"group_id"`
}

func groupInfoItemFromService(g *service.Group) *keyGroupInfoItem {
	if g == nil {
		return nil
	}
	return &keyGroupInfoItem{
		ID:             g.ID,
		Name:           g.Name,
		Platform:       g.Platform,
		Description:    g.Description,
		RateMultiplier: g.RateMultiplier,
		Status:         g.Status,
	}
}

// KeyGroup returns the single group currently bound to the authenticated API key.
// GET /v1/sub2api/group
func (h *GatewayHandler) KeyGroup(apiKeyService *service.APIKeyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey, ok := middleware2.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil {
			h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
			return
		}
		if h.cfg != nil && h.cfg.RunMode == config.RunModeSimple {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Groups are not supported in simple mode")
			return
		}
		var groupItem *keyGroupInfoItem
		if apiKey.Group != nil {
			groupItem = groupInfoItemFromService(apiKey.Group)
		} else if apiKey.GroupID != nil && apiKeyService != nil {
			if groups, err := apiKeyService.GetAvailableGroups(c.Request.Context(), apiKey.UserID); err == nil {
				for i := range groups {
					if groups[i].ID == *apiKey.GroupID {
						groupItem = groupInfoItemFromService(&groups[i])
						break
					}
				}
			}
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, keyGroupResponse{
			Object:  "sub2api.key_group",
			KeyID:   apiKey.ID,
			Name:    apiKey.Name,
			GroupID: apiKey.GroupID,
			Group:   groupItem,
		})
	}
}

// UpdateKeyGroup rebinds an unrestricted API key to another group accessible to its owner.
// PUT /v1/sub2api/group
func (h *GatewayHandler) UpdateKeyGroup(apiKeyService *service.APIKeyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey, ok := middleware2.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil {
			h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
			return
		}
		if h.cfg != nil && h.cfg.RunMode == config.RunModeSimple {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Groups are not supported in simple mode")
			return
		}
		if apiKeyService == nil {
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Group update is unavailable")
			return
		}
		// Security boundary: restricted keys (with quota or rate limits) cannot self-switch groups.
		if apiKey.Quota > 0 || apiKey.HasRateLimits() {
			h.errorResponse(c, http.StatusForbidden, "permission_error", "Restricted API keys cannot change their bound group")
			return
		}
		var req updateKeyGroupRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.GroupID <= 0 {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Invalid group_id")
			return
		}
		ctx := c.Request.Context()
		targetID := req.GroupID
		updated, err := apiKeyService.Update(ctx, apiKey.ID, apiKey.UserID, service.UpdateAPIKeyRequest{
			GroupID: &targetID,
		})
		if err != nil {
			switch {
			case errors.Is(err, service.ErrGroupNotAllowed), errors.Is(err, service.ErrInsufficientPerms):
				h.errorResponse(c, http.StatusForbidden, "permission_error", "Group is not allowed for this account")
			case errors.Is(err, service.ErrGroupNotFound):
				h.errorResponse(c, http.StatusNotFound, "not_found_error", "Group not found")
			default:
				h.errorResponse(c, http.StatusInternalServerError, "api_error", "Failed to update API key group")
			}
			return
		}

		var groupItem *keyGroupInfoItem
		if groups, listErr := apiKeyService.GetAvailableGroups(ctx, apiKey.UserID); listErr == nil {
			for i := range groups {
				if groups[i].ID == targetID {
					groupItem = groupInfoItemFromService(&groups[i])
					break
				}
			}
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, keyGroupResponse{
			Object:  "sub2api.key_group",
			KeyID:   updated.ID,
			Name:    updated.Name,
			GroupID: updated.GroupID,
			Group:   groupItem,
		})
	}
}

// AvailableGroups lists active groups available to the authenticated API key's owner.
// GET /v1/sub2api/groups
func (h *GatewayHandler) AvailableGroups(apiKeyService *service.APIKeyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey, ok := middleware2.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil {
			h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
			return
		}
		if h.cfg != nil && h.cfg.RunMode == config.RunModeSimple {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Groups are not supported in simple mode")
			return
		}
		if apiKeyService == nil {
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Group listing is unavailable")
			return
		}
		groups, err := apiKeyService.GetAvailableGroups(c.Request.Context(), apiKey.UserID)
		if err != nil {
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Failed to load available groups")
			return
		}
		items := make([]keyGroupInfoItem, 0, len(groups))
		for _, g := range groups {
			items = append(items, keyGroupInfoItem{
				ID:             g.ID,
				Name:           g.Name,
				Platform:       g.Platform,
				Description:    g.Description,
				RateMultiplier: g.RateMultiplier,
				Status:         g.Status,
			})
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{
			"object":           "list",
			"current_group_id": apiKey.GroupID,
			"data":             items,
		})
	}
}

// GroupModels lists models available in a specific group that belongs to the API key owner's available groups.
// GET /v1/sub2api/groups/:id/models
func (h *GatewayHandler) GroupModels(apiKeyService *service.APIKeyService) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiKey, ok := middleware2.GetAPIKeyFromContext(c)
		if !ok || apiKey == nil {
			h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
			return
		}
		if h.cfg != nil && h.cfg.RunMode == config.RunModeSimple {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Group models are not supported in simple mode")
			return
		}
		if apiKeyService == nil {
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Group model listing is unavailable")
			return
		}
		groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || groupID <= 0 {
			h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Invalid group ID")
			return
		}
		groups, err := apiKeyService.GetAvailableGroups(c.Request.Context(), apiKey.UserID)
		if err != nil {
			h.errorResponse(c, http.StatusInternalServerError, "api_error", "Failed to load available groups")
			return
		}
		var target *service.Group
		for i := range groups {
			if groups[i].ID == groupID {
				target = &groups[i]
				break
			}
		}
		if target == nil {
			h.errorResponse(c, http.StatusNotFound, "not_found_error", "Group not found or not accessible")
			return
		}
		c.Header("Cache-Control", "no-store")
		h.writeModelsForGroup(c, target, "")
	}
}
