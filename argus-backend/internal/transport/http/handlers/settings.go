package handlers

import (
	"net/http"

	"github.com/go-chi/render"
)

// GetSettings godoc
// @Summary      Collector settings
// @Description  Settings the dashboard needs to derive the same state as the collector: failure_threshold is how many consecutive failed probes turn a target down
// @Tags         settings
// @Produce      json
// @Success      200  {object} entity.Settings
// @Router       /settings [get].
func (h *Handler) GetSettings(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, h.settings)
}
