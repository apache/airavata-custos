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

package common

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

func AtoiOr(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

// Paged reads a page from q: a limit of 1..200 (50 when unset or invalid) and a non-negative offset.
func Paged(q url.Values) (limit, offset int) {
	limit, _ = strconv.Atoi(q.Get("limit"))
	offset, _ = strconv.Atoi(q.Get("offset"))
	if limit <= 0 {
		limit = 50
	}
	return min(limit, 200), max(offset, 0)
}

// RequireCaller pulls the verified caller off the request context. Returns
// nil and writes a 401 when the middleware did not attach one.
func RequireCaller(w http.ResponseWriter, r *http.Request) *identity.Caller {
	c := identity.CallerFromContext(r.Context())
	if c == nil {
		WriteError(w, http.StatusUnauthorized, errors.New("missing authenticated caller"))
		return nil
	}
	return c
}

// CanReadAllocation is the RequireScoped policy for allocation reads keyed by
// the {id} path value. It admits the read privilege, a governance role on the
// parent project, or an active membership on the allocation. Everyone else
// gets the same 404 as a missing id, so ids cannot be probed.
func CanReadAllocation(svc service.CoreService) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool {
		caller := RequireCaller(w, r)
		if caller == nil {
			return false
		}
		if identity.HasPrivilege(r.Context(), models.AllocationsRead) {
			return true
		}
		role, err := svc.AllocationRoleForUser(r.Context(), r.PathValue("id"), caller.UserID)
		if err != nil {
			WriteServiceError(w, err)
			return false
		}
		if role == "" {
			WriteServiceError(w, service.ErrNotFound)
			return false
		}
		return true
	}
}

func DecodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func WriteJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	// A nil slice would encode as JSON null; list endpoints must return [].
	if v := reflect.ValueOf(body); v.Kind() == reflect.Slice && v.IsNil() {
		body = []any{}
	}
	_ = json.NewEncoder(w).Encode(body)
}

func WriteError(w http.ResponseWriter, status int, err error) {
	WriteJSON(w, status, map[string]string{"error": err.Error()})
}

func WriteServiceError(w http.ResponseWriter, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, service.ErrNotFound):
		WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, service.ErrAlreadyExists), errors.Is(err, service.ErrPIChange), errors.Is(err, service.ErrInUse):
		WriteError(w, http.StatusConflict, err)
	case errors.Is(err, service.ErrInvalidInput):
		WriteError(w, http.StatusBadRequest, err)
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		WriteError(w, http.StatusConflict, service.ErrAlreadyExists)
	case errors.As(err, &pgErr) && (pgErr.Code == "23503" || pgErr.Code == "22001"):
		WriteError(w, http.StatusBadRequest, service.ErrInvalidInput)
	default:
		// Avoid leaking driver messages to clients; log the full error.
		slog.Error("internal server error", "error", err.Error())
		WriteError(w, http.StatusInternalServerError, errors.New(strings.TrimSpace("internal server error")))
	}
}
