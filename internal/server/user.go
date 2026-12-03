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

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type createUserRequest struct {
	Email            string `json:"email"`
	FirstName        string `json:"first_name"`
	LastName         string `json:"last_name"`
	OrganizationID   string `json:"organization_id,omitempty"`
	Username         string `json:"username,omitempty"`
	ComputeClusterID string `json:"compute_cluster_id,omitempty"`
	AllocationID     string `json:"allocation_id,omitempty"`
	PortalAdmin      bool   `json:"portal_admin,omitempty"`
	ClusterAdmin     bool   `json:"cluster_admin,omitempty"`
}

// @Summary	Create a user
// @Description	Creates a researcher (both admin flags false) or an admin.
// @Tags	Users
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	request	body	createUserRequest	true	"User payload"
// @Success	201	{object}	models.User
// @Failure	400	{object}	object{error=string}
// @Failure	409	{object}	object{error=string}
// @Router	/users [post]
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := common.DecodeJSON(r, &req); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	caller := common.RequireCaller(w, r)
	if caller == nil {
		return
	}
	created, err := s.svc.OnboardUser(r.Context(), service.OnboardUserInput{
		Email:            req.Email,
		FirstName:        req.FirstName,
		LastName:         req.LastName,
		OrganizationID:   req.OrganizationID,
		Username:         req.Username,
		ComputeClusterID: req.ComputeClusterID,
		AllocationID:     req.AllocationID,
		PortalAdmin:      req.PortalAdmin,
		ClusterAdmin:     req.ClusterAdmin,
		OnboardedBy:      caller.UserID,
	})
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusCreated, created)
}

// @Summary	List users (paginated)
// @Tags	Users
// @Security	BearerAuth
// @Produce	json
// @Param	limit	query	integer	false	"Page size"
// @Param	offset	query	integer	false	"Page offset"
// @Param	q	query	string	false	"Email, first, last or full name substring"
// @Param	role_id	query	string	false	"Only users granted this role"
// @Param	identity_source	query	string	false	"Only users with an external identity from this source"
// @Param	sort	query	string	false	"Accepts signed field names"
// @Success	200	{object}	UserListResponse
// @Router	/users [get]
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := common.Paged(q)
	rows, total, err := s.svc.ListUsers(r.Context(), store.UserListFilter{
		Query:          q.Get("q"),
		RoleID:         q.Get("role_id"),
		IdentitySource: q.Get("identity_source"),
	}, q.Get("sort"), limit, offset)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	if rows == nil {
		rows = []models.User{}
	}
	common.WriteJSON(w, http.StatusOK, UserListResponse{Items: rows, Total: total})
}

// @Summary	Get a user by ID
// @Tags	Users
// @Security	BearerAuth
// @Produce	json
// @Param	id	path	string	true	"User ID"
// @Success	200	{object}	models.User
// @Failure	404	{object}	object{error=string}
// @Router	/users/{id} [get]
func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.svc.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, u)
}

// @Summary	Update a user's status
// @Tags	Users
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"User ID"
// @Param	request	body	object{status=models.UserStatus}	true	"Status patch"
// @Success	200	{object}	models.User
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/users/{id}/status [put]
func (s *Server) updateUserStatus(w http.ResponseWriter, r *http.Request) {
	var req statusUpdateRequest
	if err := common.DecodeJSON(r, &req); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	u, err := s.svc.UpdateUserStatus(r.Context(), r.PathValue("id"), models.UserStatus(req.Status))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, u)
}

type emailUpdateRequest struct {
	Email string `json:"email"`
}

// @Summary	Update a pending user's email
// @Description	Changes the email first sign-in matches on. Refused once the user has a sign-in identity.
// @Tags	Users
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"User ID"
// @Param	request	body	emailUpdateRequest	true	"Email patch"
// @Success	200	{object}	models.User
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Failure	409	{object}	object{error=string}
// @Router	/users/{id}/email [put]
func (s *Server) updatePendingUserEmail(w http.ResponseWriter, r *http.Request) {
	var req emailUpdateRequest
	if err := common.DecodeJSON(r, &req); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	caller := common.RequireCaller(w, r)
	if caller == nil {
		return
	}
	u, err := s.svc.UpdatePendingUserEmail(r.Context(), caller.UserID, r.PathValue("id"), req.Email)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, u)
}

type userNameUpdateRequest struct {
	FirstName  string `json:"first_name"`
	MiddleName string `json:"middle_name"`
	LastName   string `json:"last_name"`
}

// @Summary	Update a user's name
// @Tags	Users
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	id	path	string	true	"User ID"
// @Param	request	body	userNameUpdateRequest	true	"Name fields"
// @Success	200	{object}	models.User
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/users/{id} [put]
func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var req userNameUpdateRequest
	if err := common.DecodeJSON(r, &req); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	id := r.PathValue("id")
	if err := s.svc.UpdateUser(r.Context(), &models.User{
		ID:         id,
		FirstName:  req.FirstName,
		MiddleName: req.MiddleName,
		LastName:   req.LastName,
	}); err != nil {
		common.WriteServiceError(w, err)
		return
	}
	updated, err := s.svc.GetUser(r.Context(), id)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, updated)
}

// @Summary	List the choices of a user merge
// @Description	Returns every item the two users hold, grouped into choices of which the merged user keeps one option; a lone option is kept or dropped, except an allocation membership, which is kept. An item both users hold alike is one option. A merge names each option once as kept or dropped.
// @Tags	Users
// @Security	BearerAuth
// @Produce	json
// @Param	surviving_user_id	query	string	true	"Surviving user ID"
// @Param	retiring_user_id	query	string	true	"Retiring user ID"
// @Success	200	{array}	[]models.UserMergeOption
// @Failure	400	{object}	object{error=string}
// @Router	/users/merge [get]
func (s *Server) listUserMergeChoices(w http.ResponseWriter, r *http.Request) {
	choices, err := s.svc.UserMergeChoices(r.Context(), r.URL.Query().Get("surviving_user_id"), r.URL.Query().Get("retiring_user_id"))
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, choices)
}

type mergeUsersRequest struct {
	SurvivingUserID string `json:"surviving_user_id"`
	RetiringUserID  string `json:"retiring_user_id"`
	// Kept and Dropped together name the id of every option of GET /users/merge exactly once, with one kept of each choice of several and of each allocation membership.
	Kept    []string `json:"kept"`
	Dropped []string `json:"dropped"`
}

// @Summary	Merge two users
// @Description	Merges the retiring user into the surviving user on the caller's confirmation. The survivor ends with the kept items and the dropped ones are deleted; the surviving record is returned.
// @Tags	Users
// @Security	BearerAuth
// @Accept	json
// @Produce	json
// @Param	request	body	mergeUsersRequest	true	"Merge payload"
// @Success	200	{object}	models.User
// @Failure	400	{object}	object{error=string}
// @Failure	404	{object}	object{error=string}
// @Router	/users/merge [post]
func (s *Server) mergeUsers(w http.ResponseWriter, r *http.Request) {
	caller := common.RequireCaller(w, r)
	if caller == nil {
		return
	}
	var req mergeUsersRequest
	if err := common.DecodeJSON(r, &req); err != nil {
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	survivor, err := s.svc.MergeUsers(r.Context(), req.SurvivingUserID, req.RetiringUserID, req.Kept, req.Dropped, caller.UserID)
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, survivor)
}
