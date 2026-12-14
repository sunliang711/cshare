package handler

import (
	"github.com/gin-gonic/gin"

	"crossshare-server/internal/db"
	"crossshare-server/internal/model"
	"crossshare-server/internal/settings"
)

// ClientConfigHandler serves public runtime configuration needed by the client UI.
type ClientConfigHandler struct {
	settings *settings.Manager
}

// NewClientConfigHandler creates a ClientConfigHandler backed by settings.Manager.
func NewClientConfigHandler(settings *settings.Manager) *ClientConfigHandler {
	return &ClientConfigHandler{settings: settings}
}

// GetConfig returns non-sensitive client defaults configured by the administrator.
func (h *ClientConfigHandler) GetConfig(c *gin.Context) {
	mode := db.DefaultSystemSettings().DefaultTransferMode
	if h != nil && h.settings != nil {
		if candidate := h.settings.Get().DefaultTransferMode; settings.IsValidTransferMode(candidate) {
			mode = candidate
		}
	}
	respondSuccess(c, "OK", model.ClientConfigResult{
		DefaultTransferMode: mode,
	})
}
