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

// cli/internal/client/qos.go
package client

import "net/url"

type qosResponse struct {
	QoS []QoS `json:"qos"`
}

// GetQoS returns the named QoS, or nil when SLURM has none by that name.
func (c *Client) GetQoS(name string) (*QoS, error) {
	var out qosResponse
	if _, err := c.do("GET", "/slurmdb/v0.0."+c.apiVersion+"/qos/"+url.PathEscape(name), nil, &out); err != nil {
		return nil, err
	}
	if len(out.QoS) == 0 {
		return nil, nil
	}
	return &out.QoS[0], nil
}

// UpsertQoS creates the QoS or updates the one by that name. QoS names are global per slurmdbd.
func (c *Client) UpsertQoS(q QoS) error {
	_, err := c.do("POST", "/slurmdb/v0.0."+c.apiVersion+"/qos/", map[string]any{"qos": []QoS{q}}, nil)
	return err
}

// DeleteQoS deletes the named QoS; a missing one is not an error.
func (c *Client) DeleteQoS(name string) error {
	_, err := c.do("DELETE", "/slurmdb/v0.0."+c.apiVersion+"/qos/"+url.PathEscape(name), nil, nil)
	return err
}
