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

package handler

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/codes"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/model"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type RequestPersonMergeHandler struct {
	svc        *service.Service
	amieClient AmieClient
	auditSvc   AuditService
}

func NewRequestPersonMergeHandler(svc *service.Service, amieClient AmieClient, auditSvc AuditService) *RequestPersonMergeHandler {
	return &RequestPersonMergeHandler{svc: svc, amieClient: amieClient, auditSvc: auditSvc}
}

func (h *RequestPersonMergeHandler) SupportsType() string { return "request_person_merge" }

func (h *RequestPersonMergeHandler) Handle(ctx context.Context, tx *sql.Tx, packetJSON map[string]any, packet *model.Packet, eventID string) (err error) {
	ctx, span := tracing.Start(ctx, "amie.handle:"+packet.Type)
	defer span.End()
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
	}()

	body, err := getBody(packetJSON)
	if err != nil {
		return err
	}
	keepGlobalID := getString(body, "KeepGlobalID")
	if err := requireText(keepGlobalID, "KeepGlobalID"); err != nil {
		return err
	}
	deleteGlobalID := getString(body, "DeleteGlobalID")
	if err := requireText(deleteGlobalID, "DeleteGlobalID"); err != nil {
		return err
	}
	deletePersonID := getString(body, "DeletePersonID")
	if err := requireText(deletePersonID, "DeletePersonID"); err != nil {
		return err
	}
	if keepGlobalID == deleteGlobalID {
		return fmt.Errorf("request_person_merge: keep and delete global IDs are identical")
	}

	// Replay-safe dedup: AMIE may redeliver the same merge packet. The retiring
	// user's status flag survives a successful merge, so a direct lookup by
	// Custos user UUID (DeletePersonID) tells us whether the merge has already
	// happened. Identity-based lookups don't work here because user_identities
	// rows are re-assigned to the survivor by the merge.
	if retiring, err := h.svc.GetUser(ctx, deletePersonID); err == nil && retiring.Status == models.UserMerged {
		slog.InfoContext(ctx, "request_person_merge: retiring user already merged; replying success without re-merging",
			"retiring_id", deletePersonID,
			"delete_global_id", deleteGlobalID,
		)
		return h.replyAndAudit(ctx, tx, packet, eventID)
	}

	survivor, err := h.svc.GetUserByUserIdentity(ctx, amieIdentitySource, keepGlobalID)
	if err != nil {
		return fmt.Errorf("request_person_merge: resolve surviving user: %w", err)
	}
	retiring, err := h.svc.GetUserByUserIdentity(ctx, amieIdentitySource, deleteGlobalID)
	if err != nil {
		return fmt.Errorf("request_person_merge: resolve retiring user: %w", err)
	}

	// Custos merges users only on an admin's confirmation, so the reply is held until then.
	if survivor.ID != retiring.ID {
		return holdReply(ctx, tx, h.auditSvc, packet, eventID, transactionSuccessReply(personMergeCompletedMessage), "user", personMergeHold(survivor.ID, retiring.ID), "")
	}
	return h.replyAndAudit(ctx, tx, packet, eventID)
}

func (h *RequestPersonMergeHandler) replyAndAudit(ctx context.Context, tx *sql.Tx, packet *model.Packet, eventID string) error {
	return sendReply(ctx, tx, h.amieClient, h.auditSvc, packet, eventID, "request_person_merge", transactionSuccessReply(personMergeCompletedMessage))
}
