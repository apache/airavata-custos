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

package server

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

const (
	defaultDeliveryLimit = 50
	maxDeliveryLimit     = 200
)

// @Summary	List event deliveries
// @Description	Newest first, every status unless one is given. A pending delivery with no attempts means its subscriber is not loaded, so it waits until that connector starts.
// @Tags	Events
// @Security	BearerAuth
// @Produce	json
// @Param	status	query	string	false	"PENDING | SUCCEEDED | FAILED"
// @Param	subscriber	query	string	false	"Only deliveries to this connector"
// @Param	conflict	query	boolean	false	"Only deliveries paused by a conflict with the endpoint"
// @Param	limit	query	integer	false	"Page size (default 50, max 200)"
// @Success	200	{object}	object{items=[]models.PendingDelivery}
// @Failure	400	{object}	object{error=string}	"Invalid status or limit"
// @Router	/events/deliveries [get]
func (s *Server) listEventDeliveries(w http.ResponseWriter, r *http.Request) {
	status := models.EventDeliveryStatus(r.URL.Query().Get("status"))
	switch status {
	case "", models.EventDeliveryPending, models.EventDeliverySucceeded, models.EventDeliveryFailed:
	default:
		common.WriteError(w, http.StatusBadRequest, fmt.Errorf("unknown status %q", status))
		return
	}
	limit := common.AtoiOr(r.URL.Query().Get("limit"), defaultDeliveryLimit)
	if limit < 1 || limit > maxDeliveryLimit {
		common.WriteError(w, http.StatusBadRequest, fmt.Errorf("limit must be between 1 and %d", maxDeliveryLimit))
		return
	}
	rows, err := s.svc.EventBus().ListDeliveries(r.Context(), store.DeliveryListFilter{
		Status:       status,
		Subscriber:   r.URL.Query().Get("subscriber"),
		ConflictOnly: r.URL.Query().Get("conflict") == "true",
		Limit:        limit,
	})
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, map[string]any{"items": rows})
}

// @Summary	Get an event delivery
// @Description	Returns the delivery with its event and its history. The history lists each delivery attempt and each admin retry, the oldest first.
// @Tags	Events
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Delivery id"
// @Success	200	{object}	models.DeliveryHistory
// @Failure	404	{object}	object{error=string}	"Delivery not found"
// @Router	/events/deliveries/{id} [get]
func (s *Server) getEventDelivery(w http.ResponseWriter, r *http.Request) {
	delivery, err := s.svc.EventBus().GetDelivery(r.Context(), r.PathValue("id"))
	switch {
	case err == nil:
		common.WriteJSON(w, http.StatusOK, delivery)
	case errors.Is(err, events.ErrDeliveryNotFound):
		common.WriteError(w, http.StatusNotFound, err)
	default:
		common.WriteServiceError(w, err)
	}
}

// retryEventDeliveryRequest is optional; an empty body is a plain retry.
type retryEventDeliveryRequest struct {
	// Override lets the run write over the endpoint's conflicting values.
	Override bool `json:"override"`
}

// @Summary	Retry a failed event delivery
// @Description	Makes the delivery due again with a fresh attempt count and records who retried it. The worker picks it up on its next pass. With override, the run writes over the endpoint's conflicting values.
// @Tags	Events
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Delivery id"
// @Param	request	body	retryEventDeliveryRequest	false	"Retry options"
// @Success	204
// @Failure	400	{object}	object{error=string}	"Malformed body"
// @Failure	404	{object}	object{error=string}	"Delivery not found"
// @Failure	409	{object}	object{error=string}	"Delivery has not failed, or has no conflict to override"
// @Router	/events/deliveries/{id}/retry [post]
func (s *Server) retryEventDelivery(w http.ResponseWriter, r *http.Request) {
	caller := common.RequireCaller(w, r)
	if caller == nil {
		return
	}
	var req retryEventDeliveryRequest
	if err := common.DecodeJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	err := s.svc.EventBus().RetryDelivery(r.Context(), r.PathValue("id"), caller.UserID, req.Override)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, events.ErrDeliveryNotFound):
		common.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, events.ErrDeliveryNotFailed), errors.Is(err, events.ErrNoConflict):
		common.WriteError(w, http.StatusConflict, err)
	default:
		common.WriteServiceError(w, err)
	}
}

// @Summary	List event subscriptions
// @Description	Every saved subscription and whether its subscriber is loaded in this process.
// @Tags	Events
// @Security	BearerAuth
// @Produce	json
// @Success	200	{object}	object{items=[]events.Subscription}
// @Router	/events/subscriptions [get]
func (s *Server) listEventSubscriptions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.svc.EventBus().ListSubscriptions(r.Context())
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, map[string]any{"items": rows})
}

// eventGraph holds graph.json once go generate has run tools/eventgraph.
//
//go:embed eventgraph
var eventGraph embed.FS

const eventGraphFile = "eventgraph/graph.json"

// @Summary	Get the event graph
// @Tags	Events
// @Security	BearerAuth
// @Produce	json
// @Success	200	{object}	object{events=[]object,edges=[]object,terms=[]object}
// @Failure	404	{object}	object{error=string}	"Graph not generated"
// @Router	/events/graph [get]
func (s *Server) getEventGraph(w http.ResponseWriter, _ *http.Request) {
	graph, err := eventGraph.ReadFile(eventGraphFile)
	if err != nil {
		common.WriteError(w, http.StatusNotFound, errors.New("event graph not generated: run go generate ./cmd/server/"))
		return
	}
	common.WriteJSON(w, http.StatusOK, json.RawMessage(graph))
}
