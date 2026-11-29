package handlers

import (
	"context"
	"net/http"
	"time"

	"go-microservice/services"
	"go-microservice/utils"
)

type IntegrationHandler struct {
	storage     *services.IntegrationService
	reportError func(string, error)
}

func NewIntegrationHandler(storage *services.IntegrationService, reportError func(string, error)) *IntegrationHandler {
	return &IntegrationHandler{storage: storage, reportError: reportError}
}

func (h *IntegrationHandler) Status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	bucket, err := h.storage.CheckBucket(ctx)
	if err != nil {
		h.reportError("check_s3", err)
		utils.WriteError(w, http.StatusServiceUnavailable, "event storage unavailable")
		return
	}
	utils.WriteJSON(w, http.StatusOK, map[string]string{"storage": "ready", "bucket": bucket})
}
