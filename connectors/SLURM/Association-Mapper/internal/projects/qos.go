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

func qosOptions(qos []string, account client.Association) []option {
	options := []option{}
	for _, q := range qos {
		options = append(options, option{q, slices.Contains(account.QoS, q)})
	}
	return options
}

// setQoS writes the project's assigned QoS to its account.
func (s *projectService) setQoS(ctx context.Context, p project) error {
	var names []string
	for _, q := range p.QoS {
		if q.Assigned {
			names = append(names, q.Name)
		}
	}
	// SLURM clears TRES limits left out of a write.
	updated := client.Association{Account: p.account.Account, Cluster: p.account.Cluster, QoS: names,
		Limits: client.AssocLimits{GrpTRES: p.account.Limits.GrpTRES, GrpTRESMins: p.account.Limits.GrpTRESMins}}
	if err := s.slurm.UpsertAssociation(updated); err != nil {
		return err
	}
	s.audit(ctx, p.ProjectID, "SlurmQoSChanged", "qos="+strings.Join(names, ","))
	return nil
}
