//go:build integration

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
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure the allocation's PI writes resource quotas on their own allocation, another participant gets 403,
// and a caller with no role gets 404.
func TestResourceQuotaWrites_PIScoped(t *testing.T) {
	database, svc, srv := setupTestStack(t)
	fx := seedScopedFixtures(t, database, svc)
	outsiderID := seedUser(t, database, "scope.outsider+"+fx.allocA.ID+"@example.edu")
	resource, err := svc.CreateComputeAllocationResource(t.Context(), &models.ComputeAllocationResource{
		Name: "scope-cpu-" + fx.allocA.ID, ResourceType: "cpu", ComputeClusterID: fx.allocA.ComputeClusterID,
	})
	if err != nil {
		t.Fatalf("seed resource: %v", err)
	}
	memberships, err := svc.ListComputeAllocationMembershipsForAllocation(t.Context(), fx.allocA.ID)
	if err != nil || len(memberships) != 1 {
		t.Fatalf("seed membership: %v, %d", err, len(memberships))
	}
	body := `{"compute_allocation_resource_id":"` + resource.ID + `","resource_amount":100}`
	write := func(method, path, userID, body string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, withTestCaller(httptest.NewRequest(method, path, strings.NewReader(body)), userID))
		return rr
	}
	quotas := "/compute-allocation-memberships/" + memberships[0].ID + "/resource-quotas"

	if rr := write(http.MethodPost, quotas, fx.memberID, body); rr.Code != http.StatusForbidden {
		t.Errorf("member create: got %d, want 403 (%s)", rr.Code, rr.Body.String())
	}
	if rr := write(http.MethodPost, quotas, outsiderID, body); rr.Code != http.StatusNotFound {
		t.Errorf("non-participant create: got %d, want 404 (%s)", rr.Code, rr.Body.String())
	}
	if rr := write(http.MethodPost, quotas, fx.piID, body); rr.Code != http.StatusCreated {
		t.Fatalf("PI create: got %d, want 201 (%s)", rr.Code, rr.Body.String())
	}
	path := quotas + "/" + resource.ID
	if rr := write(http.MethodPut, path, fx.memberID, `{"resource_amount":1}`); rr.Code != http.StatusForbidden {
		t.Errorf("member update: got %d, want 403 (%s)", rr.Code, rr.Body.String())
	}
	if rr := write(http.MethodPut, path, outsiderID, `{"resource_amount":1}`); rr.Code != http.StatusNotFound {
		t.Errorf("non-participant update: got %d, want 404 (%s)", rr.Code, rr.Body.String())
	}
	if rr := write(http.MethodPut, path, fx.piID, `{"resource_amount":200}`); rr.Code != http.StatusOK {
		t.Errorf("PI update: got %d, want 200 (%s)", rr.Code, rr.Body.String())
	}
	foreign, err := svc.CreateComputeAllocationMembership(t.Context(), &models.ComputeAllocationMembership{ComputeAllocationID: fx.allocB.ID, UserID: fx.memberID})
	if err != nil {
		t.Fatalf("seed foreign membership: %v", err)
	}
	if rr := write(http.MethodPost, "/compute-allocation-memberships/"+foreign.ID+"/resource-quotas", fx.piID, body); rr.Code != http.StatusNotFound {
		t.Errorf("PI create on a foreign membership: got %d, want 404 (%s)", rr.Code, rr.Body.String())
	}
	if rr := write(http.MethodDelete, path, fx.memberID, ""); rr.Code != http.StatusForbidden {
		t.Errorf("member delete: got %d, want 403 (%s)", rr.Code, rr.Body.String())
	}
	if rr := write(http.MethodDelete, path, fx.piID, ""); rr.Code != http.StatusNoContent {
		t.Errorf("PI delete: got %d, want 204 (%s)", rr.Code, rr.Body.String())
	}
}
