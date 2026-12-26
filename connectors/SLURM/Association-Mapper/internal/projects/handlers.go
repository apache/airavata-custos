// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

package projects

import (
	"errors"
	"net/http"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type handlers struct {
	service *projectService
}

func RegisterRoutes(router *identity.Router, core service.CoreService, slurm *client.Client) {
	h := &handlers{&projectService{core: core, slurm: slurm}}
	router.RequirePrivilege("GET /connectors/slurm/projects", models.AllocationsRead, h.listProjects)
	router.RequirePrivilege("PUT /connectors/slurm/projects/{id}", models.AllocationsWrite, h.updateProject)
	router.RequirePrivilege("GET /connectors/slurm/reservation-options", models.AllocationsWrite, h.newReservationOptions)
	router.RequirePrivilege("POST /connectors/slurm/reservations", models.AllocationsWrite, h.createReservation)
}

func (h *handlers) listProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := h.service.listProjects(r.Context())
	respond(w, projects, err)
}

func (h *handlers) updateProject(w http.ResponseWriter, r *http.Request) {
	var wanted projectUpdate
	if err := common.DecodeJSON(r, &wanted); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	respond(w, nil, h.service.updateProject(r.Context(), r.PathValue("id"), wanted))
}

func (h *handlers) newReservationOptions(w http.ResponseWriter, _ *http.Request) {
	options, err := h.service.newReservationOptions()
	respond(w, options, err)
}

func (h *handlers) createReservation(w http.ResponseWriter, r *http.Request) {
	var wanted newReservation
	if err := common.DecodeJSON(r, &wanted); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	respond(w, nil, h.service.createReservation(r.Context(), wanted))
}

func respond(w http.ResponseWriter, body any, err error) {
	switch {
	case errors.Is(err, service.ErrInvalidInput), errors.Is(err, service.ErrNotFound), errors.Is(err, service.ErrAlreadyExists):
		common.WriteServiceError(w, err)
	case err != nil:
		common.WriteError(w, http.StatusBadGateway, err) // The admin needs SLURM's reason.
	case body != nil:
		common.WriteJSON(w, http.StatusOK, body)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
