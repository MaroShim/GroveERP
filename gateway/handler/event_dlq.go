package handler

import (
	"context"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"grove/internal/apperror"
	"grove/internal/event"
)

// EventDLQHandler handles REST API and administrative actions on the Dead Letter Queue.
type EventDLQHandler struct {
	dlq event.DLQManager
}

// NewEventDLQHandler initializes an EventDLQHandler.
func NewEventDLQHandler(dlq event.DLQManager) *EventDLQHandler {
	if dlq == nil {
		dlq = event.NewMemoryDLQManager()
	}
	return &EventDLQHandler{dlq: dlq}
}

// ListDLQ handles GET /api/events/dlq returning all isolated dead letter records.
func (h *EventDLQHandler) ListDLQ(ctx context.Context, c *app.RequestContext) {
	records, err := h.dlq.List(ctx)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to list dlq records", consts.StatusInternalServerError, err))
		return
	}
	if records == nil {
		records = []*event.DeadLetterRecord{}
	}
	c.JSON(http.StatusOK, records)
}

// GetDLQ handles GET /api/events/dlq/:id returning details of a single dead letter record.
func (h *EventDLQHandler) GetDLQ(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "dlq record id is required", consts.StatusBadRequest))
		return
	}

	record, err := h.dlq.Get(ctx, id)
	if err != nil {
		c.Error(apperror.Wrap(apperror.ErrNotFound, "dlq record not found", consts.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, record)
}

// ReplayDLQ handles POST /api/events/dlq/:id/replay re-injecting the message to its original subject.
func (h *EventDLQHandler) ReplayDLQ(ctx context.Context, c *app.RequestContext) {
	id := c.Param("id")
	if id == "" {
		c.Error(apperror.New(apperror.ErrInvalidInput, "dlq record id is required", consts.StatusBadRequest))
		return
	}

	if err := h.dlq.Replay(ctx, id); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to replay dlq record", consts.StatusInternalServerError, err))
		return
	}

	record, err := h.dlq.Get(ctx, id)
	if err == nil {
		c.JSON(http.StatusOK, record)
		return
	}
	c.JSON(http.StatusOK, map[string]string{"status": "REPLAYED", "id": id})
}

// PurgeDLQ handles DELETE /api/events/dlq purging all records.
func (h *EventDLQHandler) PurgeDLQ(ctx context.Context, c *app.RequestContext) {
	if err := h.dlq.Purge(ctx); err != nil {
		c.Error(apperror.Wrap(apperror.ErrInternalServer, "failed to purge dlq records", consts.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, map[string]string{"message": "dead letter queue purged successfully"})
}
