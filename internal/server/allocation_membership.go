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

	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/models"
)

// @Summary	Create a compute allocation membership
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Param	request	body	models.ComputeAllocationMembership	true	"Membership payload"
// @Success	201	{object}	models.ComputeAllocationMembership
// @Failure	400	{object}	object{error=string}
// @Router	/compute-allocations/{id}/memberships [post]
func (s *Server) createComputeAllocationMembership(w http.ResponseWriter, r *http.Request) {
	var m models.ComputeAllocationMembership
	if err := common.DecodeJSON(r, &m); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	m.ComputeAllocationID = r.PathValue("id")
	created, err := s.svc.CreateComputeAllocationMembership(r.Context(), &m)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, created)
}

// @Summary	Get a compute allocation membership
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Success	200	{object}	models.ComputeAllocationMembership
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id} [get]
func (s *Server) getComputeAllocationMembership(w http.ResponseWriter, r *http.Request) {
	m, err := s.svc.GetComputeAllocationMembership(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, m)
}

// @Summary	Update a compute allocation membership
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Param	request	body	models.ComputeAllocationMembership	true	"Membership payload"
// @Success	200	{object}	models.ComputeAllocationMembership
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id} [put]
func (s *Server) updateComputeAllocationMembership(w http.ResponseWriter, r *http.Request) {
	var m models.ComputeAllocationMembership
	if err := common.DecodeJSON(r, &m); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	m.ID = r.PathValue("id")
	updated, err := s.svc.UpdateComputeAllocationMembership(r.Context(), &m)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, updated)
}

// @Summary	Update a membership's status
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Param	request	body	object{membership_status=models.ComputeAllocationMembershipStatus}	true	"Status patch"
// @Success	200	{object}	models.ComputeAllocationMembership
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id}/status [put]
func (s *Server) updateComputeAllocationMembershipStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MembershipStatus models.ComputeAllocationMembershipStatus `json:"membership_status"`
	}
	if err := common.DecodeJSON(r, &body); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	updated, err := s.svc.UpdateComputeAllocationMembershipStatus(r.Context(), r.PathValue("id"), body.MembershipStatus)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, updated)
}

// @Summary	Delete a compute allocation membership
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Param	id	path	string	true	"Membership ID"
// @Success	204	"No Content"
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id} [delete]
func (s *Server) deleteComputeAllocationMembership(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteComputeAllocationMembership(r.Context(), r.PathValue("id")); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary	List members of a compute allocation
// @Description	Callers without the allocations read privilege must hold a membership on the allocation or a governance role on its project; others return 404.
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Compute allocation ID"
// @Success	200	{array}	AllocationMembershipResponse
// @Failure	401	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocations/{id}/memberships [get]
func (s *Server) listComputeAllocationMembershipsForAllocation(w http.ResponseWriter, r *http.Request) {
	rows, err := s.svc.ListComputeAllocationMembershipsForAllocation(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	out := make([]AllocationMembershipResponse, 0, len(rows))
	for _, m := range rows {
		out = append(out, AllocationMembershipResponse{
			ComputeAllocationMembership: m.ComputeAllocationMembership,
			Role:                        m.Role,
			DisplayName:                 m.DisplayName,
			Email:                       m.Email,
		})
	}
	common.WriteJSON(w, http.StatusOK, out)
}

// @Summary	List a user's compute allocation memberships
// @Tags	Compute Allocation Memberships
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"User ID"
// @Success	200	{array}	models.ComputeAllocationMembership
// @Failure	404	{object}	object{error=string}
// @Router	/users/{id}/compute-allocation-memberships [get]
func (s *Server) listAllocationsForUser(w http.ResponseWriter, r *http.Request) {
	rows, err := s.svc.ListAllocationsForUser(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rows)
}

// @Summary	Create a membership resource quota
// @Description	Requires caller to be PI or have allocation write privileges.
// @Tags	Membership Resource Quotas
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Param	request	body	models.ComputeAllocationMembershipResourceQuota	true	"Quota payload"
// @Success	201	{object}	models.ComputeAllocationMembershipResourceQuota
// @Failure	400	{object}	object{error=string}
// @Failure	403	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id}/resource-quotas [post]
func (s *Server) createComputeAllocationMembershipResourceQuota(w http.ResponseWriter, r *http.Request) {
	var o models.ComputeAllocationMembershipResourceQuota
	if err := common.DecodeJSON(r, &o); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	o.ComputeAllocationMembershipID = r.PathValue("id")
	created, err := s.svc.CreateComputeAllocationMembershipResourceQuota(r.Context(), &o)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, created)
}

// @Summary	Update a membership resource quota
// @Description	Requires caller to be PI or have allocation write privileges.
// @Tags	Membership Resource Quotas
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Param	resourceId	path	string	true	"Compute cluster resource ID"
// @Param	request	body	models.ComputeAllocationMembershipResourceQuota	true	"Quota payload"
// @Success	200	{object}	models.ComputeAllocationMembershipResourceQuota
// @Failure	400	{object}	object{error=string}
// @Failure	403	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id}/resource-quotas/{resourceId} [put]
func (s *Server) updateComputeAllocationMembershipResourceQuota(w http.ResponseWriter, r *http.Request) {
	var o models.ComputeAllocationMembershipResourceQuota
	if err := common.DecodeJSON(r, &o); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	o.ComputeAllocationMembershipID = r.PathValue("id")
	o.ComputeClusterResourceID = r.PathValue("resourceId")
	updated, err := s.svc.UpdateComputeAllocationMembershipResourceQuota(r.Context(), &o)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, updated)
}

// @Summary	Delete a membership resource quota
// @Description	Requires caller to be PI or have allocation write privileges.
// @Tags	Membership Resource Quotas
// @Security	BearerAuth
// @Param	id	path	string	true	"Membership ID"
// @Param	resourceId	path	string	true	"Compute cluster resource ID"
// @Success	204	"No Content"
// @Failure	403	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id}/resource-quotas/{resourceId} [delete]
func (s *Server) deleteComputeAllocationMembershipResourceQuota(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteComputeAllocationMembershipResourceQuota(r.Context(), r.PathValue("id"), r.PathValue("resourceId")); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary	List resource quotas for a membership
// @Description	Requires caller to be PI or have allocation read privileges.
// @Tags	Membership Resource Quotas
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"Membership ID"
// @Success	200	{array}	models.ComputeAllocationMembershipResourceQuota
// @Failure	403	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/compute-allocation-memberships/{id}/resource-quotas [get]
func (s *Server) listQuotasForComputeAllocationMembership(w http.ResponseWriter, r *http.Request) {
	rows, err := s.svc.ListQuotasForComputeAllocationMembership(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, rows)
}
