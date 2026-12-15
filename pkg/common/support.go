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

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
)

// AtoiOr parses s as an int, or returns fallback when s is not one.
func AtoiOr(s string, fallback int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return fallback
	}
	return n
}

// Paged reads a page from q: a limit of 1..store.MaxPageLimit (store.DefaultPageLimit when unset or invalid) and a non-negative offset.
func Paged(q url.Values) (limit, offset int) {
	limit, _ = strconv.Atoi(q.Get("limit"))
	offset, _ = strconv.Atoi(q.Get("offset"))
	if limit <= 0 {
		limit = store.DefaultPageLimit
	}
	return min(limit, store.MaxPageLimit), max(offset, 0)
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

// DecodeJSON decodes the request body into dst and rejects unknown fields.
func DecodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// WriteJSON writes body as JSON with status.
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

// WriteError writes err as a JSON {"error": ...} body with status.
func WriteError(w http.ResponseWriter, status int, err error) {
	WriteJSON(w, status, map[string]string{"error": err.Error()})
}

// WriteServiceError maps a service or database error to its HTTP status.
func WriteServiceError(w http.ResponseWriter, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, service.ErrNotFound):
		WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, service.ErrAlreadyExists), errors.Is(err, service.ErrPIChange), errors.Is(err, service.ErrInUse):
		WriteError(w, http.StatusConflict, err)
	case errors.Is(err, service.ErrInvalidInput):
		WriteError(w, http.StatusBadRequest, err)
	case errors.As(err, &pgErr) && pgErr.Code == db.PgUniqueViolation:
		WriteError(w, http.StatusConflict, service.ErrAlreadyExists)
	case errors.As(err, &pgErr) && (pgErr.Code == db.PgForeignKeyViolation || pgErr.Code == db.PgStringDataRightTruncation):
		WriteError(w, http.StatusBadRequest, service.ErrInvalidInput)
	default:
		// Avoid leaking driver messages to clients; log the full error.
		slog.Error("internal server error", "error", err.Error())
		WriteError(w, http.StatusInternalServerError, errors.New("internal server error"))
	}
}
