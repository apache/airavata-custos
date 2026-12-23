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
	"slices"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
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
