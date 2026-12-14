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
	"net/http"
	"time"

	"github.com/apache/airavata-custos/pkg/common"
)

type attachResourceRequest struct {
	ComputeClusterResourceID string    `json:"compute_cluster_resource_id"`
	SUAmount                 int64     `json:"su_amount"`
	StartTime                time.Time `json:"start_time"`
	EndTime                  time.Time `json:"end_time"`
}

// @Summary	Attach a resource to a compute allocation
// @Description	Creates a mapping between a compute allocation and a resource (partition) with a specific amount for start_time to end_time.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Param	request	body	attachResourceRequest	true	"Attach payload"
// @Success	201	{object}	models.ComputeAllocationResourceMapping
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocations/{id}/resources [post]
func (s *Server) attachResourceToAllocation(w http.ResponseWriter, r *http.Request) {
	var body attachResourceRequest
	if err := common.DecodeJSON(r, &body); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	mapping, err := s.svc.AttachResourceToAllocation(r.Context(), r.PathValue("id"), body.ComputeClusterResourceID, body.SUAmount, body.StartTime, body.EndTime)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, mapping)
}

type updateAllocationResourceMappingRequest struct {
	SUAmount int64 `json:"su_amount"`
}

// @Summary	Update a compute allocation -> resource mapping
// @Description	Acts on the resource's current mapping.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Param	resourceId	path	string	true	"Compute cluster resource ID"
// @Param	request	body	updateAllocationResourceMappingRequest	true	"Mapping update payload"
// @Success	200	{object}	models.ComputeAllocationResourceMapping
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocations/{id}/resources/{resourceId} [put]
func (s *Server) updateAllocationResourceMapping(w http.ResponseWriter, r *http.Request) {
	var body updateAllocationResourceMappingRequest
	if err := common.DecodeJSON(r, &body); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	mapping, err := s.svc.UpdateAllocationResourceMapping(r.Context(), r.PathValue("id"), r.PathValue("resourceId"), body.SUAmount)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, mapping)
}

// @Summary	Detach a resource from a compute allocation
// @Description	Acts on the resource's current mapping.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Param	id	path	string	true	"Compute allocation ID"
// @Param	resourceId	path	string	true	"Compute cluster resource ID"
// @Success	204	"No Content"
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocations/{id}/resources/{resourceId} [delete]
func (s *Server) detachResourceFromAllocation(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DetachResourceFromAllocation(r.Context(), r.PathValue("id"), r.PathValue("resourceId")); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary	List resources attached to a compute allocation
// @Description	Callers without the allocations read privilege must hold a membership on the allocation or a governance role on its project; others return 404.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Success	200	{array}	models.ComputeAllocationResourceMapping
// @Failure	401	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocations/{id}/resources [get]
func (s *Server) listResourcesForAllocation(w http.ResponseWriter, r *http.Request) {
	resources, err := s.svc.ListResourcesForAllocation(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, resources)
}

type setAllocationResourcesRequest struct {
	ResourceIDs []string         `json:"resource_ids"`
	SUAmounts   map[string]int64 `json:"su_amounts"` // SUs per attached resource ID.
	StartTime   time.Time        `json:"start_time"` // Dates of attached resources.
	EndTime     time.Time        `json:"end_time"`
}

// @Summary	Set the resources a compute allocation grants
// @Description	Replaces the allocation's resources with the given ones. Usage on any of them is charged to the allocation's SUs.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Accept	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Param	request	body	setAllocationResourcesRequest	true	"Resource IDs"
// @Success	204	"No Content"
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocations/{id}/resources [put]
func (s *Server) setAllocationResources(w http.ResponseWriter, r *http.Request) {
	var body setAllocationResourcesRequest
	if err := common.DecodeJSON(r, &body); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.svc.SetAllocationResources(r.Context(), r.PathValue("id"), body.ResourceIDs, body.SUAmounts, body.StartTime, body.EndTime); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary	List compute allocations attached to a resource
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute cluster resource ID"
// @Success	200	{array}	models.ComputeAllocation
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id}/allocations [get]
func (s *Server) listAllocationsForResource(w http.ResponseWriter, r *http.Request) {
	allocs, err := s.svc.ListAllocationsForResource(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, allocs)
}
