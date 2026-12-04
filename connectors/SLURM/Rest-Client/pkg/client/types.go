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

// cli/internal/client/types.go
package client

import "encoding/json"

type ErrorResponse struct {
	Errors []struct {
		Description string `json:"description"`
		ErrorNumber int    `json:"error_number"`
		Error       string `json:"error"`
		Source      string `json:"source"`
	} `json:"errors"`
	Warnings []struct {
		Description string `json:"description"`
		Source      string `json:"source"`
	} `json:"warnings"`
}

// Billing weights scale a count down to the share of a node the job held, so
// a count arrives fractional and an integer field fails the whole decode.
type TRES struct {
	Type  string  `json:"type"`
	Name  string  `json:"name,omitempty"`
	Count float64 `json:"count"`
}

type Account struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	Organization string `json:"organization,omitempty"`
	// GrpJobs, when set, caps the account's running jobs as it is created.
	GrpJobs *int64 `json:"-"`
}

type AssocLimits struct {
	GrpJobs       *int64 `json:"grp_jobs,omitempty"`
	GrpTRES       []TRES `json:"grp_tres,omitempty"`
	GrpTRESMins   []TRES `json:"grp_tres_mins,omitempty"`
	MaxTRESPerJob []TRES `json:"max_tres_per_job,omitempty"`
	MaxWallPM     *int64 `json:"max_wall_pj,omitempty"`
}

type Association struct {
	Account       string `json:"account"`
	Cluster       string `json:"cluster"`
	User          string `json:"user"`
	Partition     string `json:"partition,omitempty"`
	ParentAccount string `json:"parent_account,omitempty"`
	IsDefault     *bool  `json:"is_default,omitempty"`
	ID            int64  `json:"id_association,omitempty"`
	// QoS is the list of QoS names permitted for this association
	// (e.g. ["normal"]). Marshaled to the top-level `qos` field on the wire.
	// The first is sent as the default; SLURM refuses a QoS list without its default.
	QoS []string `json:"-"`
	// Limits is a logical grouping — slurmrestd v0.0.41 actually encodes limits
	// in a nested `max` object per-association. We translate between the two
	// shapes in Marshal/UnmarshalJSON below.
	Limits AssocLimits `json:"-"`
}

// SlurmNumber matches slurmrestd's {set, infinite, number} triple used for
// all scalar limit values in the v0.0.41 accounting schema.
type SlurmNumber struct {
	Set      bool  `json:"set"`
	Infinite bool  `json:"infinite"`
	Number   int64 `json:"number"`
}

func numPtr(n *int64) *SlurmNumber {
	if n == nil {
		return nil
	}
	return &SlurmNumber{Set: true, Number: *n}
}

func ptrNum(n *SlurmNumber) *int64 {
	if n == nil || !n.Set || n.Infinite {
		return nil
	}
	v := n.Number
	return &v
}

// assocMax is the v0.0.41 "max" sub-object inside each association. We only
// populate the fields we actually manage; slurmrestd ignores unset sub-objects.
type assocMax struct {
	Jobs *assocMaxJobs `json:"jobs,omitempty"`
	TRES *assocMaxTRES `json:"tres,omitempty"`
}

type assocMaxJobs struct {
	Per *assocMaxJobsPer `json:"per,omitempty"`
}

type assocMaxJobsPer struct {
	Count     *SlurmNumber `json:"count,omitempty"`      // GrpJobs
	WallClock *SlurmNumber `json:"wall_clock,omitempty"` // MaxWallDurationPerJob (seconds)
}

type assocMaxTRES struct {
	Total []TRES           `json:"total,omitempty"` // GrpTRES
	Group *assocMaxTRESGp  `json:"group,omitempty"`
	Per   *assocMaxTRESPer `json:"per,omitempty"`
}

type assocMaxTRESPer struct {
	Job []TRES `json:"job,omitempty"` // MaxTRESPerJob
}

type assocMaxTRESGp struct {
	Minutes []TRES `json:"minutes,omitempty"` // GrpTRESMins
}

// assocWire is the on-the-wire association record used for both request
// marshaling and response unmarshaling. `user` is emitted even when empty
// because slurmrestd rejects payloads without it (error 9200).
type assocWire struct {
	Account       string        `json:"account"`
	Cluster       string        `json:"cluster"`
	User          string        `json:"user"`
	Partition     string        `json:"partition,omitempty"`
	ParentAccount string        `json:"parent_account,omitempty"`
	IsDefault     *bool         `json:"is_default,omitempty"`
	ID            int64         `json:"id_association,omitempty"`
	QoS           []string      `json:"qos,omitempty"`
	Default       *assocDefault `json:"default,omitempty"`
	Max           *assocMax     `json:"max,omitempty"`
}

type assocDefault struct {
	QoS string `json:"qos,omitempty"`
}

func (a Association) MarshalJSON() ([]byte, error) {
	w := assocWire{
		Account:       a.Account,
		Cluster:       a.Cluster,
		User:          a.User,
		Partition:     a.Partition,
		ParentAccount: a.ParentAccount,
		IsDefault:     a.IsDefault,
		ID:            a.ID,
		QoS:           a.QoS,
	}
	if len(a.QoS) > 0 {
		w.Default = &assocDefault{QoS: a.QoS[0]}
	}
	m := &assocMax{}
	touched := false
	if a.Limits.GrpJobs != nil || a.Limits.MaxWallPM != nil {
		per := &assocMaxJobsPer{}
		if a.Limits.GrpJobs != nil {
			per.Count = numPtr(a.Limits.GrpJobs)
		}
		if a.Limits.MaxWallPM != nil {
			per.WallClock = numPtr(a.Limits.MaxWallPM)
		}
		m.Jobs = &assocMaxJobs{Per: per}
		touched = true
	}
	if len(a.Limits.GrpTRES) > 0 || len(a.Limits.GrpTRESMins) > 0 || len(a.Limits.MaxTRESPerJob) > 0 {
		t := &assocMaxTRES{}
		if len(a.Limits.GrpTRES) > 0 {
			t.Total = a.Limits.GrpTRES
		}
		if len(a.Limits.GrpTRESMins) > 0 {
			t.Group = &assocMaxTRESGp{Minutes: a.Limits.GrpTRESMins}
		}
		if len(a.Limits.MaxTRESPerJob) > 0 {
			t.Per = &assocMaxTRESPer{Job: a.Limits.MaxTRESPerJob}
		}
		m.TRES = t
		touched = true
	}
	if touched {
		w.Max = m
	}
	return json.Marshal(w)
}

func (a *Association) UnmarshalJSON(data []byte) error {
	var w assocWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	a.Account = w.Account
	a.Cluster = w.Cluster
	a.User = w.User
	a.Partition = w.Partition
	a.ParentAccount = w.ParentAccount
	a.IsDefault = w.IsDefault
	a.ID = w.ID
	a.QoS = w.QoS
	a.Limits = AssocLimits{}
	if w.Max != nil {
		if w.Max.Jobs != nil && w.Max.Jobs.Per != nil {
			a.Limits.GrpJobs = ptrNum(w.Max.Jobs.Per.Count)
			a.Limits.MaxWallPM = ptrNum(w.Max.Jobs.Per.WallClock)
		}
		if w.Max.TRES != nil {
			a.Limits.GrpTRES = w.Max.TRES.Total
			if w.Max.TRES.Group != nil {
				a.Limits.GrpTRESMins = w.Max.TRES.Group.Minutes
			}
			if w.Max.TRES.Per != nil {
				a.Limits.MaxTRESPerJob = w.Max.TRES.Per.Job
			}
		}
	}
	return nil
}

// QoS is a SLURM QoS with every limit Custos manages. A nil limit is
// unlimited, and a TRES count of -1 clears that TRES's limit.
type QoS struct {
	Name           string
	Description    string
	Priority       int64
	MaxWallPerJob  *int64 // MaxWall
	MaxJobsPerUser *int64 // MaxJobsPU
	GrpTRES        []TRES
	GrpTRESMins    []TRES
	MaxTRESPerJob  []TRES // per job
	MaxTRESPerUser []TRES // MaxTRESPU
}

// qosWire is the slurmrestd QoS record. Omitted fields keep their stored
// value, and TRES lists merge into the stored ones by type.
type qosWire struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Priority    *SlurmNumber `json:"priority,omitempty"`
	Limits      struct {
		Max struct {
			Jobs struct {
				ActiveJobs struct {
					Per struct {
						User *SlurmNumber `json:"user,omitempty"`
					} `json:"per"`
				} `json:"active_jobs"`
			} `json:"jobs"`
			TRES struct {
				Total   []TRES `json:"total,omitempty"`
				Minutes struct {
					Total []TRES `json:"total,omitempty"`
				} `json:"minutes"`
				Per struct {
					Job  []TRES `json:"job,omitempty"`
					User []TRES `json:"user,omitempty"`
				} `json:"per"`
			} `json:"tres"`
			WallClock struct {
				Per struct {
					Job *SlurmNumber `json:"job,omitempty"`
				} `json:"per"`
			} `json:"wall_clock"`
		} `json:"max"`
	} `json:"limits"`
}

// limitNum is the wire form of a QoS limit, where infinite clears it.
func limitNum(n *int64) *SlurmNumber {
	if n == nil {
		return &SlurmNumber{Infinite: true}
	}
	return numPtr(n)
}

func (q QoS) MarshalJSON() ([]byte, error) {
	var w qosWire
	w.Name, w.Description, w.Priority = q.Name, q.Description, numPtr(&q.Priority)
	m := &w.Limits.Max
	m.Jobs.ActiveJobs.Per.User = limitNum(q.MaxJobsPerUser)
	m.WallClock.Per.Job = limitNum(q.MaxWallPerJob)
	m.TRES.Total, m.TRES.Minutes.Total, m.TRES.Per.Job, m.TRES.Per.User = q.GrpTRES, q.GrpTRESMins, q.MaxTRESPerJob, q.MaxTRESPerUser
	return json.Marshal(w)
}

func (q *QoS) UnmarshalJSON(data []byte) error {
	var w qosWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	m := w.Limits.Max
	*q = QoS{
		Name:           w.Name,
		Description:    w.Description,
		MaxWallPerJob:  ptrNum(m.WallClock.Per.Job),
		MaxJobsPerUser: ptrNum(m.Jobs.ActiveJobs.Per.User),
		GrpTRES:        m.TRES.Total,
		GrpTRESMins:    m.TRES.Minutes.Total,
		MaxTRESPerJob:  m.TRES.Per.Job,
		MaxTRESPerUser: m.TRES.Per.User,
	}
	if p := ptrNum(w.Priority); p != nil {
		q.Priority = *p
	}
	return nil
}

type JobTime struct {
	Elapsed    int64 `json:"elapsed"`
	Eligible   int64 `json:"eligible"`
	End        int64 `json:"end"`
	Start      int64 `json:"start"`
	Submission int64 `json:"submission"`
	Suspended  int64 `json:"suspended"`
}

type JobTresInfo struct {
	Allocated []TRES `json:"allocated,omitempty"`
	Requested []TRES `json:"requested,omitempty"`
}

type JobExitInfo struct {
	Status     []string    `json:"status"`
	ReturnCode SlurmNumber `json:"return_code"`
}

type JobInfo struct {
	Account         string      `json:"account"`
	Cluster         string      `json:"cluster"`
	Time            JobTime     `json:"time"`
	JobID           int64       `json:"job_id"`
	Name            string      `json:"name"`
	Partition       string      `json:"partition"`
	QoS             string      `json:"qos"`
	User            string      `json:"user"`
	Nodes           string      `json:"nodes"`
	Tres            JobTresInfo `json:"tres"`
	ExitCode        JobExitInfo `json:"exit_code"`
	DerivedExitCode JobExitInfo `json:"derived_exit_code"`
}

type JobSubmitParam struct {
	Account           string      `json:"account"`
	Partition         string      `json:"partition,omitempty"`
	QoS               string      `json:"qos,omitempty"`
	Name              string      `json:"name,omitempty"`
	Tasks             int64       `json:"tasks,omitempty"`
	CurrentWorkingDir string      `json:"current_working_directory,omitempty"`
	Environment       []string    `json:"environment,omitempty"`
	CpusPerTask       int64       `json:"cpus_per_task,omitempty"`
	Memory            int64       `json:"memory,omitempty"`
	TimeLimit         SlurmNumber `json:"time_limit,omitempty"` // seconds
}

type JobSubmitRequest struct {
	JobSubmitParam JobSubmitParam `json:"job"`
	Script         string         `json:"script"`
}

type JobSubmitResponse struct {
	JobID            int64  `json:"job_id"`
	StepID           string `json:"step_id"`
	JobSubmitUserMsg string `json:"job_submit_user_msg"`
}
