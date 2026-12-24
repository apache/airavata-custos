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

package client

import (
	"fmt"
	"time"
)

// Reservation is a SLURM reservation and the comma-separated accounts, users and groups allowed on it, or denied if they start with "-".
type Reservation struct {
	Name     string `json:"name"`
	Accounts string `json:"accounts"`
	Users    string `json:"users"`
	Groups   string `json:"groups"`
}

// ListReservations returns the reservations on the cluster.
func (c *Client) ListReservations() ([]Reservation, error) {
	var out struct {
		Reservations []Reservation `json:"reservations"`
	}
	if _, err := c.do("GET", "/slurm/v0.0."+c.apiVersion+"/reservations/", nil, &out); err != nil {
		return nil, err
	}
	return out.Reservations, nil
}

// ChangeReservationAccount adds "+account" to or removes "-account" from a reservation. It needs REST version 43.
func (c *Client) ChangeReservationAccount(reservation, change string) error {
	body := map[string]any{"name": reservation, "accounts": []string{change}}
	if _, err := c.do("POST", "/slurm/v0.0."+c.apiVersion+"/reservation", body, nil); err != nil {
		return fmt.Errorf("change reservation %s: %w", reservation, err)
	}
	return nil
}

// CreateReservation reserves nodes for accounts. It overwrites a reservation of the same name and needs REST version 43.
func (c *Client) CreateReservation(name string, accounts, nodes, flags []string, start, end time.Time) error {
	body := map[string]any{"name": name, "accounts": accounts, "node_list": nodes, "flags": flags, "start_time": start.Unix(), "end_time": end.Unix()}
	_, err := c.do("POST", "/slurm/v0.0."+c.apiVersion+"/reservation", body, nil)
	return err
}
