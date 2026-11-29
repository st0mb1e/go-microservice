package utils

import (
	"context"
	"crypto/rand"
	"log/slog"
	"time"

	"go-microservice/metrics"
	"go-microservice/models"
)

type EventSink interface {
	ArchiveAudit(context.Context, models.UserEvent) error
	SendNotification(context.Context, models.UserEvent) error
}

type EventDispatcher struct {
	pool    *WorkerPool
	sink    EventSink
	metrics *metrics.Metrics
	logger  *slog.Logger
}

func NewEventDispatcher(pool *WorkerPool, sink EventSink, m *metrics.Metrics, logger *slog.Logger) *EventDispatcher {
	return &EventDispatcher{pool: pool, sink: sink, metrics: m, logger: logger}
}

func (d *EventDispatcher) Publish(action string, userID int) {
	event := models.UserEvent{
		ID: rand.Text(), UserID: userID, Action: action, OccurredAt: time.Now().UTC(),
	}
	if !d.pool.TrySubmit(func() {
		d.logger.Info("user changed", "action", event.Action, "user_id", event.UserID, "event_id", event.ID)
		d.deliver("audit", event, d.sink.ArchiveAudit)
		d.deliver("notification", event, d.sink.SendNotification)
	}) {
		d.metrics.ObserveAsync("audit", "dropped")
		d.metrics.ObserveAsync("notification", "dropped")
	}
}

func (d *EventDispatcher) ReportError(operation string, err error) {
	if !d.pool.TrySubmit(func() {
		d.logger.Warn("request failed", "operation", operation, "error", err)
		d.metrics.ObserveAsync("error_log", "ok")
	}) {
		d.metrics.ObserveAsync("error_log", "dropped")
	}
}

func (d *EventDispatcher) deliver(operation string, event models.UserEvent, send func(context.Context, models.UserEvent) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := send(ctx, event); err != nil {
		d.logger.Error("event delivery failed", "operation", operation, "event_id", event.ID, "error", err)
		d.metrics.ObserveAsync(operation, "error")
		return
	}
	d.metrics.ObserveAsync(operation, "ok")
}
