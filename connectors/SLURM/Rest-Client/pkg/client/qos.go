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

package client

// QoS is a QoS defined in slurmdbd. MaxWallPerJob is in minutes, nil when unlimited.
type QoS struct {
	Name          string
	Description   string
	Flags         []string
	MaxWallPerJob *int64
}

type qosResponse struct {
	listResponse
	QoS []struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Flags       []string `json:"flags"`
		Limits      struct {
			Max struct {
				WallClock struct {
					Per struct {
						Job *SlurmNumber `json:"job"`
					} `json:"per"`
				} `json:"wall_clock"`
			} `json:"max"`
		} `json:"limits"`
	} `json:"qos"`
}

// ListQoS returns the QoS and the cluster slurmrestd serves.
func (c *Client) ListQoS() (string, []QoS, error) {
	var out qosResponse
	path := "/slurmdb/v0.0." + c.apiVersion + "/qos"
	if _, err := c.do("GET", path, nil, &out); err != nil {
		return "", nil, err
	}
	cluster, err := out.cluster(path, out.QoS != nil)
	if err != nil {
		return "", nil, err
	}
	qos := make([]QoS, 0, len(out.QoS))
	for _, q := range out.QoS {
		qos = append(qos, QoS{Name: q.Name, Description: q.Description, Flags: q.Flags, MaxWallPerJob: ptrNum(q.Limits.Max.WallClock.Per.Job)})
	}
	return cluster, qos, nil
}
