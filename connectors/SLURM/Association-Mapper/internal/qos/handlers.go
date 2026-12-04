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

package qos

import (
	"context"
	"net/http"

	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
)

// RegisterRoutes mounts the QoS routes under /connectors/slurm.
func (s *Service) RegisterRoutes(router *identity.Router) {
	router.RequirePrivilege("GET /connectors/slurm/clusters/{id}/qos", models.ClustersRead, s.listQoS)
	router.RequirePrivilege("POST /connectors/slurm/clusters/{id}/qos", models.ClustersWrite, s.createQoS)
	router.RequirePrivilege("PUT /connectors/slurm/clusters/{id}/qos/{qosId}", models.ClustersWrite, s.updateQoS)
	router.RequirePrivilege("DELETE /connectors/slurm/clusters/{id}/qos/{qosId}", models.ClustersWrite, s.deleteQoS)
	router.RequireScoped("GET /connectors/slurm/allocations/{id}/qos", common.CanReadAllocation(s.core), s.getAllocationGrants)
	router.RequirePrivilege("PUT /connectors/slurm/allocations/{id}/qos", models.AllocationsWrite, s.setAllocationQoS)
	router.RequirePrivilege("PUT /connectors/slurm/memberships/{id}/qos", models.AllocationsWrite, s.setMembershipQoS)
}

// @Summary	List the QoS of a compute cluster
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute cluster ID"
// @Success	200	{array}	QoS
// @Failure	404	{object}	object{error=string}
// @Router	/connectors/slurm/clusters/{id}/qos [get]
func (s *Service) listQoS(w http.ResponseWriter, r *http.Request) {
	rows, err := s.ListQoS(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rows)
}

// @Summary	Create a QoS on a compute cluster
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute cluster ID"
// @Param	request	body	QoS	true	"QoS payload"
// @Success	201	{object}	QoS
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Failure	409	{object}	object{error=string}	"Name taken"
// @Router	/connectors/slurm/clusters/{id}/qos [post]
func (s *Service) createQoS(w http.ResponseWriter, r *http.Request) {
	var q QoS
	if err := common.DecodeJSON(r, &q); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	q.ComputeClusterID = r.PathValue("id")
	created, err := s.CreateQoS(r.Context(), &q)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, created)
}

// @Summary	Update a QoS on a compute cluster
// @Description	Replaces the QoS's description, priority, job limits and TRES limits. The name stays fixed.
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute cluster ID"
// @Param	qosId	path	string	true	"QoS ID"
// @Param	request	body	QoS	true	"QoS payload"
// @Success	200	{object}	QoS
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/connectors/slurm/clusters/{id}/qos/{qosId} [put]
func (s *Service) updateQoS(w http.ResponseWriter, r *http.Request) {
	var q QoS
	if err := common.DecodeJSON(r, &q); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	q.ID, q.ComputeClusterID = r.PathValue("qosId"), r.PathValue("id")
	updated, err := s.UpdateQoS(r.Context(), &q)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, updated)
}

// @Summary	Delete a QoS from a compute cluster
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Param	id	path	string	true	"Compute cluster ID"
// @Param	qosId	path	string	true	"QoS ID"
// @Success	204	"No Content"
// @Failure	404	{object}	object{error=string}
// @Failure	409	{object}	object{error=string}	"An allocation or member grants the QoS"
// @Router	/connectors/slurm/clusters/{id}/qos/{qosId} [delete]
func (s *Service) deleteQoS(w http.ResponseWriter, r *http.Request) {
	if err := s.DeleteQoS(r.Context(), r.PathValue("id"), r.PathValue("qosId")); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary	Get the QoS a compute allocation grants
// @Description	Returns the allocation's QoS names and the own QoS of each member that has one.
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Success	200	{object}	Grants
// @Failure	404	{object}	object{error=string}
// @Router	/connectors/slurm/allocations/{id}/qos [get]
func (s *Service) getAllocationGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := s.AllocationGrants(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, grants)
}

type setQoSRequest struct {
	QoS []string `json:"qos"`
}

// @Summary	Set the QoS a compute allocation grants
// @Description	Replaces the allocation's QoS names, all defined on its cluster. The first is the default. Members inherit them unless they have their own.
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Param	request	body	setQoSRequest	true	"QoS names"
// @Success	200	{object}	setQoSRequest
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/connectors/slurm/allocations/{id}/qos [put]
func (s *Service) setAllocationQoS(w http.ResponseWriter, r *http.Request) {
	s.setQoS(w, r, s.SetAllocationQoS)
}

// @Summary	Set a member's QoS
// @Description	Replaces the member's QoS names, all defined on the allocation's cluster. An empty list inherits the allocation's.
// @Tags	SLURM QoS
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Param	request	body	setQoSRequest	true	"QoS names"
// @Success	200	{object}	setQoSRequest
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/connectors/slurm/memberships/{id}/qos [put]
func (s *Service) setMembershipQoS(w http.ResponseWriter, r *http.Request) {
	s.setQoS(w, r, s.SetMembershipQoS)
}

func (s *Service) setQoS(w http.ResponseWriter, r *http.Request, set func(ctx context.Context, id string, qos []string) ([]string, error)) {
	var body setQoSRequest
	if err := common.DecodeJSON(r, &body); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	qos, err := set(r.Context(), r.PathValue("id"), body.QoS)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, setQoSRequest{QoS: qos})
}
