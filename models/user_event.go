package models

import "time"

type UserEvent struct {
	ID         string    `json:"event_id"`
	UserID     int       `json:"user_id"`
	Action     string    `json:"action"`
	OccurredAt time.Time `json:"occurred_at"`
}
