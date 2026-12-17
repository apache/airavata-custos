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

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A list call fails unless the response lists, possibly nothing, for a named cluster, so a bad response never empties a catalog.
func TestListQoSFailsWithoutAListForACluster(t *testing.T) {
	meta := `"meta":{"slurm":{"cluster":"testsite"}}`
	for _, c := range []struct {
		body string
		ok   bool
	}{
		{`{` + meta + `,"qos":[]}`, true},
		{`{` + meta + `,"qos":[{"name":"long"}]}`, true},
		{`{` + meta + `}`, false},
		{`{` + meta + `,"errors":[{"description":"slurmdbd down"}]}`, false},
		{`{"qos":[]}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(c.body))
		}))
		cluster, _, err := New(srv.URL, "root", "t", "42").ListQoS()
		srv.Close()
		if (err == nil) != c.ok || (c.ok && cluster != "testsite") {
			t.Errorf("ListQoS(%s) = %q, %v; want ok=%v", c.body, cluster, err, c.ok)
		}
	}
}
