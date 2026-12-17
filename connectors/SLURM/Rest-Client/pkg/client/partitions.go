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

// Partition is a partition of the cluster slurmrestd serves. QoS is the partition QoS, empty when it has none.
type Partition struct {
	Name       string
	QoS        string
	State      []string
	TotalNodes int64
	TotalCPUs  int64
}

type partitionsResponse struct {
	listResponse
	Partitions []struct {
		Name string `json:"name"`
		QoS  struct {
			Assigned string `json:"assigned"`
		} `json:"qos"`
		Partition struct {
			State []string `json:"state"`
		} `json:"partition"`
		Nodes struct {
			Total int64 `json:"total"`
		} `json:"nodes"`
		CPUs struct {
			Total int64 `json:"total"`
		} `json:"cpus"`
	} `json:"partitions"`
}

// ListPartitions returns the partitions and the cluster slurmrestd serves.
func (c *Client) ListPartitions() (string, []Partition, error) {
	var out partitionsResponse
	path := "/slurm/v0.0." + c.apiVersion + "/partitions"
	if _, err := c.do("GET", path, nil, &out); err != nil {
		return "", nil, err
	}
	cluster, err := out.cluster(path, out.Partitions != nil)
	if err != nil {
		return "", nil, err
	}
	partitions := make([]Partition, 0, len(out.Partitions))
	for _, p := range out.Partitions {
		partitions = append(partitions, Partition{Name: p.Name, QoS: p.QoS.Assigned, State: p.Partition.State, TotalNodes: p.Nodes.Total, TotalCPUs: p.CPUs.Total})
	}
	return cluster, partitions, nil
}
