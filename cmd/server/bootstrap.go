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

package main

import (
	"context"
	"log/slog"

	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/service"
)

// tryBootstrap idempotently grants super_admin to email, logging failures without blocking startup.
func tryBootstrap(ctx context.Context, svc *service.Service, email string) {
	if email == "" {
		return
	}
	ctx, span := tracing.Start(ctx, "bootstrap.super_admin")
	defer span.End()
	if err := svc.BootstrapSuperAdmin(ctx, email, "config:core.bootstrap_admin_email"); err != nil {
		slog.WarnContext(ctx, "bootstrap super_admin failed", "email", email, "error", err)
	}
}
