package handler

import (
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
		c.JSON(http.StatusOK, gin.H{"object": "list", "data": items})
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
