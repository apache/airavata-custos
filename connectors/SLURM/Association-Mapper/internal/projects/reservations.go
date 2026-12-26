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
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/service"
)

func reservationOptions(reservations []client.Reservation, account client.Association) []option {
	options := []option{}
	for _, r := range reservations {
		// Adding an account to a user or group list would lock its users out, and adding one to a deny list would deny it.
		if r.Accounts != "" && r.Accounts[0] != '-' && r.Users == "" && r.Groups == "" {
			options = append(options, option{r.Name, slices.Contains(strings.Split(r.Accounts, ","), account.Account)})
		}
	}
	return options
}

// setReservations adds the project's account to or removes it from each changed reservation.
func (s *projectService) setReservations(ctx context.Context, p project, changed []option) error {
	for _, r := range changed {
		change := "-" + p.account.Account
		if r.Assigned {
			change = "+" + p.account.Account
		}
		if err := s.slurm.ChangeReservationAccount(r.Name, change); err != nil {
			return err
		}
		s.audit(ctx, p.ProjectID, "SlurmReservationChanged", r.Name+" "+change)
	}
	return nil
}

type newReservation struct {
	Name      string    `json:"name"`
	Nodes     []string  `json:"nodes"` // Node names, or ALL.
	Flags     []string  `json:"flags"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time"`
	Projects  []string  `json:"project_ids"`
}

// SLURM's other reservation flags undo one of these, are set by SLURM or need more than a timespan and nodes.
var reservationFlags = []string{"MAINT", "IGNORE_JOBS", "OVERLAP", "FLEX", "MAGNETIC", "HOURLY", "DAILY", "WEEKLY", "WEEKDAY", "WEEKEND",
	"USER_DELETE", "PURGE_COMP", "NO_HOLD_JOBS_AFTER_END"}

func (s *projectService) newReservationOptions() (map[string][]string, error) {
	nodes, err := s.slurm.ListNodes()
	return map[string][]string{"nodes": nodes, "flags": reservationFlags}, err
}

// Jobs name reservations in a comma-separated list.
var reservationName = regexp.MustCompile(`^\w[\w.-]*$`)

func (s *projectService) createReservation(ctx context.Context, wanted newReservation) error {
	if !reservationName.MatchString(wanted.Name) {
		return fmt.Errorf("%w: a reservation name takes only letters, digits, \".\", \"_\" and \"-\"", service.ErrInvalidInput)
	}
	if !wanted.EndTime.After(wanted.StartTime) {
		return fmt.Errorf("%w: a reservation must end after it starts", service.ErrInvalidInput)
	}
	// SLURM creates a reservation even when it refuses a flag.
	for _, f := range wanted.Flags {
		if !slices.Contains(reservationFlags, f) {
			return fmt.Errorf("%w: unknown reservation flag %q", service.ErrInvalidInput, f)
		}
	}
	// SLURM would overwrite a reservation of the same name.
	existing, err := s.slurm.ListReservations()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(existing, func(r client.Reservation) bool { return r.Name == wanted.Name }) {
		return fmt.Errorf("%w: reservation %q", service.ErrAlreadyExists, wanted.Name)
	}
	projects, err := s.findProjects(ctx, wanted.Projects...)
	if err != nil {
		return err
	}
	accounts := make([]string, len(projects))
	for i, p := range projects {
		accounts[i] = p.account.Account
	}
	if err := s.slurm.CreateReservation(wanted.Name, accounts, wanted.Nodes, wanted.Flags, wanted.StartTime, wanted.EndTime); err != nil {
		return err
	}
	details := fmt.Sprintf("%s nodes=%s flags=%s start=%s end=%s", wanted.Name,
		strings.Join(wanted.Nodes, ","), strings.Join(wanted.Flags, ","), wanted.StartTime.Format(time.RFC3339), wanted.EndTime.Format(time.RFC3339))
	for _, id := range wanted.Projects {
		s.audit(ctx, id, "SlurmReservationCreated", details)
	}
	return nil
}
