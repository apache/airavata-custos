// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License.  You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// EventSubscription records that a subscriber listens to an event type.
type EventSubscription struct {
	Subscriber string    `json:"subscriber" db:"subscriber"`
	EventType  string    `json:"event_type" db:"event_type"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
}

// Event is one published event. It is stored only when it has a subscriber.
type Event struct {
	ID        string          `json:"id" db:"id"`
	EventType string          `json:"event_type" db:"event_type"`
	Payload   json.RawMessage `json:"payload" db:"payload" swaggertype:"object"`
	Source    string          `json:"source" db:"source"` // Subsystem that published the event.
	TraceID   string          `json:"trace_id" db:"trace_id"`
	SpanID    string          `json:"span_id" db:"span_id"` // Publisher's span, the parent of its deliveries.
	CreatedAt time.Time       `json:"created_at" db:"created_at"`
}

type EventDeliveryStatus string

const (
	EventDeliveryPending   EventDeliveryStatus = "PENDING"
	EventDeliverySucceeded EventDeliveryStatus = "SUCCEEDED"
	EventDeliveryFailed    EventDeliveryStatus = "FAILED"
)

// EventDelivery is one event to be handled by the corresponding subscriber.
type EventDelivery struct {
	ID         string              `json:"id" db:"id"`
	EventID    string              `json:"event_id" db:"event_id"`
	Subscriber string              `json:"subscriber" db:"subscriber"`
	Status     EventDeliveryStatus `json:"status" db:"status"`
	Attempts   int                 `json:"attempts" db:"attempts"`
	NextRunAt  time.Time           `json:"next_run_at" db:"next_run_at"`
	LastError  *string             `json:"last_error,omitempty" db:"last_error"`
	CreatedAt  time.Time           `json:"created_at" db:"created_at"`
	FinishedAt *time.Time          `json:"finished_at,omitempty" db:"finished_at"`
	// Conflict is set when the delivery failed because the endpoint differs from Custos.
	Conflict         ConflictDiffs `json:"conflict,omitempty" db:"conflict"`
	OverrideConflict bool          `json:"-" db:"override_conflict"`
}

type ConflictKind string

const (
	ConflictOnlyOnEndpoint    ConflictKind = "only_on_endpoint"
	ConflictMissingOnEndpoint ConflictKind = "missing_on_endpoint"
	ConflictDiffers           ConflictKind = "differs"
)

// ConflictDiff is one property where the endpoint differs from Custos. An
// ephemeral diff comes from endpoint config an override cannot change.
type ConflictDiff struct {
	Property  string       `json:"property"`
	Custos    string       `json:"custos"`
	Endpoint  string       `json:"endpoint"`
	Kind      ConflictKind `json:"kind"`
	Ephemeral bool         `json:"ephemeral"`
}

// ConflictDiffs is stored as JSONB, NULL when empty.
type ConflictDiffs []ConflictDiff

func (c ConflictDiffs) Value() (driver.Value, error) {
	if len(c) == 0 {
		return nil, nil
	}
	return json.Marshal(c)
}

func (c *ConflictDiffs) Scan(src any) error {
	if src == nil {
		return nil
	}
	switch v := src.(type) {
	case []byte:
		return json.Unmarshal(v, c)
	case string:
		return json.Unmarshal([]byte(v), c)
	}
	return fmt.Errorf("scan conflict diffs: unexpected %T", src)
}

// PendingDelivery is a delivery joined with its event.
type PendingDelivery struct {
	EventDelivery
	Event Event `json:"event" db:"event"`
}

// DeliveryHistory is event deliveries with its audit rows.
type DeliveryHistory struct {
	PendingDelivery
	History []AuditEvent `json:"history"`
}
