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

package service

import "context"

// GetConnectorAppliedState returns what the subscriber last wrote to target, or nil if it never wrote one.
func (s *Service) GetConnectorAppliedState(ctx context.Context, subscriber, target string) (map[string]string, error) {
	return s.appliedStates.Find(ctx, subscriber, target)
}

// SetConnectorAppliedState records state as the subscriber's last write to target.
func (s *Service) SetConnectorAppliedState(ctx context.Context, subscriber, target string, state map[string]string) error {
	return s.appliedStates.Save(ctx, subscriber, target, state)
}
