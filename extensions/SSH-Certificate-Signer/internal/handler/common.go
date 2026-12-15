// Licensed to the Apache Software Foundation (ASF) under one or more
// contributor license agreements.  See the NOTICE file distributed with
// this work for additional information regarding copyright ownership.
// The ASF licenses this file to You under the Apache License, Version 2.0
// (the "License"); you may not use this file except in compliance with
// the License.  You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package handler

import (
	"net/http"

	"github.com/apache/airavata-custos/signer/internal/httputil"
)

// The user_email, user_sub, requested_by, reason and revoked_by columns are VARCHAR(255).
// The key ID joins two of these with ":", so it always fits its VARCHAR(512) column.
const maxVarcharLength = 255

func writeError(w http.ResponseWriter, status int, code, message string) {
	httputil.WriteJSONError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httputil.WriteJSON(w, status, body)
}
