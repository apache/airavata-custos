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

// Package projects assigns QoS and reservations to projects' SLURM accounts, and creates reservations. SLURM stores them.
package projects

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type projectService struct {
	core  service.CoreService
	slurm *client.Client
}

type option struct {
	Name     string `json:"name"`
	Assigned bool   `json:"assigned"`
}

type project struct {
	ProjectID    string   `json:"project_id"`
	Name         string   `json:"name"`
	QoS          []option `json:"qos"`
	Reservations []option `json:"reservations"`

	account client.Association
}

// projectUpdate replaces each list it holds and keeps the others.
type projectUpdate struct {
	QoS          []string `json:"qos"`
	Reservations []string `json:"reservations"`
}

// listProjects returns the QoS and reservations of each project with an active allocation and an account on the cluster slurmrestd serves.
func (s *projectService) listProjects(ctx context.Context) ([]project, error) {
	clusterName, qos, err := s.slurm.ListQoS()
	if err != nil {
		return nil, err
	}
	reservations, err := s.slurm.ListReservations()
	if err != nil {
		return nil, err
	}
	assocs, err := s.slurm.ListAssociations(client.AssocFilter{Cluster: clusterName})
	if err != nil {
		return nil, err
	}
	accounts := map[string]client.Association{}
	for _, a := range assocs {
		if a.User == "" {
			accounts[a.Account] = a
		}
	}
	cluster, err := s.core.GetComputeClusterByName(ctx, clusterName)
	if err != nil {
		return nil, err
	}
	allocations, err := s.core.ListComputeAllocationsByCluster(ctx, cluster.ID)
	if err != nil {
		return nil, err
	}
	projects := []project{}
	for _, a := range allocations {
		name := strings.ToLower(a.Name) // The association subscriber names the account so.
		account, ok := accounts[name]
		if !ok || a.Status != models.ComputeAllocationActive {
			continue
		}
		delete(accounts, name) // A project's allocations share its account.
		projects = append(projects, project{ProjectID: a.ProjectID, Name: a.Name, QoS: qosOptions(qos, account), Reservations: reservationOptions(reservations, account), account: account})
	}
	slices.SortFunc(projects, func(a, b project) int { return strings.Compare(a.Name, b.Name) })
	return projects, nil
}

func (s *projectService) findProjects(ctx context.Context, ids ...string) ([]project, error) {
	projects, err := s.listProjects(ctx)
	if err != nil {
		return nil, err
	}
	found := make([]project, len(ids))
	for n, id := range ids {
		i := slices.IndexFunc(projects, func(p project) bool { return p.ProjectID == id })
		if i < 0 {
			return nil, fmt.Errorf("%w: project %s has no active SLURM account", service.ErrNotFound, id)
		}
		found[n] = projects[i]
	}
	return found, nil
}

func (s *projectService) updateProject(ctx context.Context, id string, wanted projectUpdate) error {
	if wanted.QoS == nil && wanted.Reservations == nil {
		return fmt.Errorf("%w: qos or reservations is required", service.ErrInvalidInput)
	}
	projects, err := s.findProjects(ctx, id)
	if err != nil {
		return err
	}
	current := projects[0]
	qos, err := replace(current.QoS, wanted.QoS)
	if err != nil {
		return err
	}
	reservations, err := replace(current.Reservations, wanted.Reservations)
	if err != nil {
		return err
	}
	// SLURM before 26.05.7 crashes on an empty QoS list.
	if wanted.QoS != nil && len(wanted.QoS) == 0 {
		return fmt.Errorf("%w: an account must keep at least one QoS", service.ErrInvalidInput)
	}
	if len(qos) > 0 {
		if err := s.setQoS(ctx, current); err != nil {
			return err
		}
	}
	return s.setReservations(ctx, current, reservations)
}

// replace makes wanted the assigned options and returns what changed. A nil wanted changes nothing.
func replace(current []option, wanted []string) (changed []option, err error) {
	if wanted == nil {
		return nil, nil
	}
	for _, name := range wanted {
		if !slices.ContainsFunc(current, func(o option) bool { return o.Name == name }) {
			return nil, fmt.Errorf("%w: %q cannot be assigned", service.ErrInvalidInput, name)
		}
	}
	for i, o := range current {
		if assigned := slices.Contains(wanted, o.Name); assigned != o.Assigned {
			current[i].Assigned = assigned
			changed = append(changed, current[i])
		}
	}
	return changed, nil
}

func (s *projectService) audit(ctx context.Context, projectID, eventType, details string) {
	_, _ = s.core.CreateAuditEvent(ctx, &models.AuditEvent{EventType: eventType, EntityType: "project", EntityID: projectID, Source: "slurm", Details: details})
}
