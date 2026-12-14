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
	"errors"
	"net/http"
	"time"

	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/models"
)

// @Summary	Create a compute cluster resource
// @Description	Defines a resource (partition) — e.g. a CPU or GPU partition that allocations can be attached to.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	request	body	models.ComputeClusterResource	true	"Resource payload"
// @Success	201	{object}	models.ComputeClusterResource
// @Failure	400	{object}	object{error=string}
// @Failure	401	{object}	object{error=string}
// @Router	/compute-cluster-resources [post]
func (s *Server) createComputeClusterResource(w http.ResponseWriter, r *http.Request) {
	var res models.ComputeClusterResource
	if err := common.DecodeJSON(r, &res); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	created, err := s.svc.CreateComputeClusterResource(r.Context(), &res)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, created)
}

// @Summary	Get a compute cluster resource
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Resource ID"
// @Success	200	{object}	models.ComputeClusterResource
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id} [get]
func (s *Server) getComputeClusterResource(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.GetComputeClusterResource(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, res)
}

// @Summary	Update a compute cluster resource
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Resource ID"
// @Param	request	body	models.ComputeClusterResource	true	"Resource payload"
// @Success	200	{object}	models.ComputeClusterResource
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id} [put]
func (s *Server) updateComputeClusterResource(w http.ResponseWriter, r *http.Request) {
	// Decoding onto the stored resource keeps the fields a client omits.
	res, err := s.svc.GetComputeClusterResource(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	if err := common.DecodeJSON(r, res); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	res.ID = r.PathValue("id")
	if err := s.svc.UpdateComputeClusterResource(r.Context(), res); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, res)
}

// @Summary	Delete a compute cluster resource
// @Description	Removes the resource with its rates and its grants to allocations.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Param	id	path	string	true	"Resource ID"
// @Success	204	"No Content"
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id} [delete]
func (s *Server) deleteComputeClusterResource(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteComputeClusterResource(r.Context(), r.PathValue("id")); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary	List all compute cluster resources
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Produce	json
// @Success	200	{array}	models.ComputeClusterResource
// @Failure	401	{object}	object{error=string}
// @Router	/compute-cluster-resources [get]
func (s *Server) listComputeClusterResources(w http.ResponseWriter, r *http.Request) {
	resources, err := s.svc.ListComputeClusterResources(r.Context())
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, resources)
}

// @Summary	List compute cluster resources with aggregate figures
// @Description	Each row is a resource plus its allocation count, total allocated amount, total used SUs, and rate count.
// @Tags	Compute Cluster Resources
// @Security	BearerAuth
// @Produce	json
// @Success	200	{array}	store.ComputeClusterResourceSummary
// @Failure	401	{object}	object{error=string}
// @Router	/compute-cluster-resources/summary [get]
func (s *Server) listComputeClusterResourceSummaries(w http.ResponseWriter, r *http.Request) {
	rows, err := s.svc.ListComputeClusterResourceSummaries(r.Context())
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rows)
}

type attachResourceRequest struct {
	ComputeClusterResourceID string `json:"compute_cluster_resource_id"`
	SUAmount                 int64  `json:"su_amount"`
}

// @Summary	Attach a resource to a compute allocation
// @Description	Creates a mapping between a compute allocation and a resource (partition) with a specific amount.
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
	mapping, err := s.svc.AttachResourceToAllocation(r.Context(), r.PathValue("id"), body.ComputeClusterResourceID, body.SUAmount)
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
	ResourceIDs []string `json:"resource_ids"`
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
	if err := s.svc.SetAllocationResources(r.Context(), r.PathValue("id"), body.ResourceIDs); err != nil {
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

// @Summary	Create a compute cluster resource rate
// @Description	Records the SU rate (e.g. SU per CPU-hour) for a resource over a time window.
// @Tags	Compute Cluster Resource Rates
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute cluster resource ID"
// @Param	request	body	models.ComputeClusterResourceRate	true	"Rate payload"
// @Success	201	{object}	models.ComputeClusterResourceRate
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id}/rates [post]
func (s *Server) createComputeClusterResourceRate(w http.ResponseWriter, r *http.Request) {
	var rate models.ComputeClusterResourceRate
	if err := common.DecodeJSON(r, &rate); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	rate.ComputeClusterResourceID = r.PathValue("id")
	created, err := s.svc.CreateComputeClusterResourceRate(r.Context(), &rate)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, created)
}

// @Summary	Get a compute cluster resource rate
// @Tags	Compute Cluster Resource Rates
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Rate ID"
// @Success	200	{object}	models.ComputeClusterResourceRate
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resource-rates/{id} [get]
func (s *Server) getComputeClusterResourceRate(w http.ResponseWriter, r *http.Request) {
	rate, err := s.svc.GetComputeClusterResourceRate(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rate)
}

// @Summary	List rate history for a resource
// @Tags	Compute Cluster Resource Rates
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute cluster resource ID"
// @Success	200	{array}	models.ComputeClusterResourceRate
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id}/rates [get]
func (s *Server) listRatesForResource(w http.ResponseWriter, r *http.Request) {
	rates, err := s.svc.ListRatesForResource(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rates)
}

// @Summary	Get the effective rate for a resource at a given time
// @Description	Returns the rate whose `[start_time, end_time)` window contains the `at` timestamp. Defaults to now when `at` is omitted.
// @Tags	Compute Cluster Resource Rates
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute cluster resource ID"
// @Param	at	query	string	false	"RFC3339 time; defaults to now"
// @Success	200	{object}	models.ComputeClusterResourceRate
// @Failure	400	{object}	object{error=string}	"Invalid 'at' query parameter"
// @Failure	404	{object}	object{error=string}
// @Router	/compute-cluster-resources/{id}/rates/effective [get]
func (s *Server) getEffectiveRateForResource(w http.ResponseWriter, r *http.Request) {
	var at time.Time
	if raw := r.URL.Query().Get("at"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			common.WriteError(w, http.StatusBadRequest, errors.New("invalid 'at' query parameter; expected RFC 3339"))
			return
		}
		at = parsed
	}
	rate, err := s.svc.GetEffectiveRateForResource(r.Context(), r.PathValue("id"), at)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rate)
}
