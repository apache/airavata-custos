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

package limits

import (
	"cmp"
	"errors"
	"net/http"

	"github.com/apache/airavata-custos/pkg/common"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
)

// RegisterRoutes mounts the limit, QoS grant, QoS and partition routes under /connectors/slurm.
func (s *Service) RegisterRoutes(router *identity.Router) {
	router.RequirePrivilege("GET /connectors/slurm/allocations/{id}/limits", models.AllocationsRead, s.getLimits(AllocationScope))
	router.RequirePrivilege("PUT /connectors/slurm/allocations/{id}/limits", models.AllocationsWrite, s.setLimits(AllocationScope))
	router.RequirePrivilege("GET /connectors/slurm/allocations/{id}/qos", models.AllocationsRead, s.getQoSGrant)
	router.RequirePrivilege("PUT /connectors/slurm/allocations/{id}/qos", models.AllocationsWrite, s.setQoSGrant)
	router.RequirePrivilege("GET /connectors/slurm/clusters/{id}/qos", models.ClustersRead, s.getClusterQoS)
	router.RequirePrivilege("GET /connectors/slurm/clusters/{id}/partitions", models.ClustersRead, s.getClusterPartitions)
	router.RequirePrivilege("GET /connectors/slurm/memberships/{id}/limits", models.AllocationsRead, s.getLimits(MembershipScope))
	router.RequirePrivilege("PUT /connectors/slurm/memberships/{id}/limits", models.AllocationsWrite, s.setLimits(MembershipScope))
}

type limitsBody struct {
	Limits []ResourceLimit `json:"limits"`
}

type qosGrantBody struct {
	QoS []string `json:"qos"`
}

func (s *Service) getLimits(sc Scope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limits, err := s.Limits(r.Context(), sc, r.PathValue("id"))
		writeResult(w, limitsBody{Limits: limits}, err)
	}
}

func (s *Service) setLimits(sc Scope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body limitsBody
		if err := common.DecodeJSON(r, &body); err != nil || body.Limits == nil {
			err = cmp.Or(err, errors.New("limits is required; [] clears them"))
			common.WriteError(w, http.StatusBadRequest, err)
			return
		}
		writeResult(w, body, s.SetLimits(r.Context(), sc, r.PathValue("id"), body.Limits))
	}
}

func (s *Service) getQoSGrant(w http.ResponseWriter, r *http.Request) {
	qos, err := s.QoSGrant(r.Context(), r.PathValue("id"))
	writeResult(w, qosGrantBody{QoS: append([]string{}, qos...)}, err)
}

func (s *Service) setQoSGrant(w http.ResponseWriter, r *http.Request) {
	var body qosGrantBody
	if err := common.DecodeJSON(r, &body); err != nil || body.QoS == nil {
		err = cmp.Or(err, errors.New("qos is required; [] clears it"))
		common.WriteError(w, http.StatusBadRequest, err)
		return
	}
	writeResult(w, body, s.SetQoSGrant(r.Context(), r.PathValue("id"), body.QoS))
}

func (s *Service) getClusterQoS(w http.ResponseWriter, r *http.Request) {
	qos, err := s.ClusterQoS(r.Context(), r.PathValue("id"))
	writeResult(w, map[string][]QoS{"qos": qos}, err)
}

func (s *Service) getClusterPartitions(w http.ResponseWriter, r *http.Request) {
	partitions, err := s.ClusterPartitions(r.Context(), r.PathValue("id"))
	writeResult(w, map[string][]Partition{"partitions": partitions}, err)
}

func writeResult(w http.ResponseWriter, body any, err error) {
	if err != nil {
		common.WriteServiceError(w, err)
		return
	}
	common.WriteJSON(w, http.StatusOK, body)
}
