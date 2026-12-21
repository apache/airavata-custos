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

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// MergeUsers merges the retiring user into the surviving user, as confirmed by
// the admin mergedBy: the survivor ends with the kept options of
// UserMergeChoices, the dropped ones are deleted. Picks that break the rules of
// models.UserMergeOption are refused.
//
// A dropped identity, cluster account or membership publishes its delete event,
// so it is also removed outside Custos. Projects the retiring user leads and the
// storages of its kept accounts move to the survivor; its other storages are
// released for deletion. The retiring user keeps nothing but its record, flipped to
// status=MERGED. All work happens in a single transaction, is audited and
// publishes user::merge.
//
// Not idempotent — a retiring user already in status=MERGED is rejected with
// ErrAlreadyExists.
func (s *Service) MergeUsers(ctx context.Context, survivingID, retiringID string, kept, dropped []string, mergedBy string) (survivor *models.User, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		survivor, err = s.MergeUsersTx(ctx, tx, survivingID, retiringID, kept, dropped, mergedBy)
		return
	})
	return
}

// userMergePlan is the two users of a merge, locked, with the items they hold and the choices those form.
type userMergePlan struct {
	survivor, retiring *models.User
	held               userMergeHeld
	choices            [][]models.UserMergeOption
}

func (s *Service) planUserMergeTx(ctx context.Context, tx *sql.Tx, survivingID, retiringID string) (*userMergePlan, error) {
	if survivingID == "" || retiringID == "" {
		return nil, fmt.Errorf("%w: surviving and retiring user IDs are required", ErrInvalidInput)
	}
	if survivingID == retiringID {
		return nil, fmt.Errorf("%w: cannot merge a user with itself", ErrInvalidInput)
	}

	survivor, err := s.users.FindByIDTx(ctx, tx, survivingID, store.NoKeyUpdateLock)
	if err != nil {
		return nil, fmt.Errorf("lookup surviving user: %w", err)
	}
	if survivor == nil {
		return nil, fmt.Errorf("%w: surviving user %q does not exist", ErrInvalidInput, survivingID)
	}
	if !canBeMerged(survivor.Status) {
		return nil, fmt.Errorf("%w: surviving user %q must be ACTIVE or PENDING (got %s)",
			ErrInvalidInput, survivingID, survivor.Status)
	}
	retiring, err := s.users.FindByIDTx(ctx, tx, retiringID, store.NoKeyUpdateLock)
	if err != nil {
		return nil, fmt.Errorf("lookup retiring user: %w", err)
	}
	if retiring == nil {
		return nil, fmt.Errorf("%w: retiring user %q does not exist", ErrInvalidInput, retiringID)
	}
	if retiring.Status == models.UserMerged {
		return nil, fmt.Errorf("%w: retiring user %q is already merged", ErrAlreadyExists, retiringID)
	}
	if !canBeMerged(retiring.Status) {
		return nil, fmt.Errorf("%w: retiring user %q must be ACTIVE or PENDING (got %s)",
			ErrInvalidInput, retiringID, retiring.Status)
	}

	held, err := s.listHeldByEitherTx(ctx, tx, survivingID, retiringID)
	if err != nil {
		return nil, err
	}
	choices, err := s.userMergeChoices(ctx, held, survivingID, retiringID)
	if err != nil {
		return nil, err
	}
	return &userMergePlan{survivor, retiring, held, choices}, nil
}

func (s *Service) MergeUsersTx(ctx context.Context, tx *sql.Tx, survivingID, retiringID string, kept, dropped []string, mergedBy string) (*models.User, error) {
	plan, err := s.planUserMergeTx(ctx, tx, survivingID, retiringID)
	if err != nil {
		return nil, err
	}
	if err := checkUserMergePicks(plan.choices, kept, dropped); err != nil {
		return nil, err
	}
	survivor, retiring, held := plan.survivor, plan.retiring, plan.held
	merge := models.UserMerge{SurvivingUserID: survivingID, RetiringUserID: retiringID}
	isKept := func(kind models.UserMergeItemKind, idParts ...string) bool {
		return slices.Contains(kept, userMergeOptionID(kind, idParts...))
	}
	// The meta privileges keep a holder, as a revoke requires.
	metaHolders := func() (holders [2]int, err error) {
		for i, key := range []models.PrivilegeKey{models.PrivilegesGrant, models.RolesManage} {
			if holders[i], err = s.countUsersHoldingPrivilegeTx(ctx, tx, key); err != nil {
				return
			}
		}
		return
	}
	metaHoldersBefore, err := metaHolders()
	if err != nil {
		return nil, err
	}

	if err := func() error {
		// A dropped row is deleted, then the retiring user's remaining rows move to the survivor.
		for _, e := range held.identities {
			if !isKept(models.UserMergeUserIdentity, e.ID) {
				if err := s.deleteUserIdentityTx(ctx, tx, e); err != nil {
					return err
				}
			}
		}
		if err := s.userIdentities.ReassignUser(ctx, tx, retiringID, survivingID); err != nil {
			return fmt.Errorf("reassign user identities: %w", err)
		}
		for _, cu := range held.accounts {
			if cu.UserID == retiringID || !isKept(models.UserMergeComputeClusterUser, cu.ID) {
				merge.ComputeClusterUserIDs = append(merge.ComputeClusterUserIDs, cu.ID)
			}
			if !isKept(models.UserMergeComputeClusterUser, cu.ID) {
				if err := s.clusterUsers.Delete(ctx, tx, cu.ID); err != nil {
					return err
				}
				if err := s.eventBus.Publish(ctx, tx, events.ComputeClusterUserDeleteEvent, cu); err != nil {
					return err
				}
			}
		}
		// A kept account's storages follow it; those named after the retiring user are released below.
		var nameTypes []models.StorageType
		for _, targets := range s.storageTargets {
			for typ, target := range targets {
				if strings.Contains(target.Path, "{name}") {
					nameTypes = append(nameTypes, typ)
				}
			}
		}
		if err := s.storages.ReassignUser(ctx, tx, retiringID, survivingID, nameTypes); err != nil {
			return fmt.Errorf("reassign storages: %w", err)
		}
		if err := s.clusterUsers.ReassignUser(ctx, tx, retiringID, survivingID); err != nil {
			return fmt.Errorf("reassign compute cluster users: %w", err)
		}
		// Storages are derived from accounts and memberships, so they follow the reassignment.
		for _, cu := range held.accounts {
			if !isKept(models.UserMergeComputeClusterUser, cu.ID) {
				if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{ClusterID: cu.ComputeClusterID}); err != nil {
					return err
				}
			}
		}
		for _, m := range held.memberships {
			if !isKept(models.UserMergeComputeAllocationMembership, m.ID) {
				if err := s.deleteComputeAllocationMembershipTx(ctx, tx, m); err != nil {
					return err
				}
			}
		}
		if err := s.allocMemberships.ReassignUser(ctx, tx, retiringID, survivingID); err != nil {
			return fmt.Errorf("reassign memberships: %w", err)
		}
		// A kept membership that moved is published, so its cluster follows it to the survivor's account.
		for _, m := range held.memberships {
			if m.UserID == retiringID && isKept(models.UserMergeComputeAllocationMembership, m.ID) {
				m.UserID = survivingID
				if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipUpdateEvent, m); err != nil {
					return err
				}
			}
		}
		// A row keyed by its user is deleted, and written again for the survivor when kept.
		// A role on a project either user leads is no option, so it goes: the PI holds no other role.
		for _, pm := range held.projectRoles {
			if err := s.projectMemberships.Delete(ctx, tx, pm.ProjectID, pm.UserID); err != nil {
				return err
			}
			if isKept(models.UserMergeProjectRole, pm.ProjectID, pm.UserID) {
				pm.UserID = survivingID
				if err := s.projectMemberships.Upsert(ctx, tx, &pm); err != nil {
					return err
				}
			}
		}
		if err := s.projs.ReassignPI(ctx, tx, retiringID, survivingID); err != nil {
			return fmt.Errorf("reassign project PI: %w", err)
		}
		for _, g := range held.privileges {
			if err := s.userPrivileges.Delete(ctx, tx, g.UserID, g.Privilege); err != nil {
				return err
			}
			if isKept(models.UserMergePrivilege, g.ID) {
				g.UserID = survivingID
				if err := s.userPrivileges.Create(ctx, tx, &g); err != nil {
					return err
				}
			}
		}
		for _, g := range held.roles {
			if err := s.userRoles.Delete(ctx, tx, g.UserID, g.RoleID); err != nil {
				return err
			}
			if isKept(models.UserMergeRole, g.RoleID, g.UserID) {
				g.UserID = survivingID
				if err := s.userRoles.Create(ctx, tx, &g); err != nil {
					return err
				}
			}
		}
		for _, a := range held.acceptances {
			if !isKept(models.UserMergeAgreementAcceptance, a.ID) {
				if err := s.acceptances.Delete(ctx, tx, a.ID); err != nil {
					return err
				}
			}
		}
		if err := s.acceptances.ReassignUser(ctx, tx, retiringID, survivingID); err != nil {
			return fmt.Errorf("reassign agreement acceptances: %w", err)
		}
		for _, u := range held.usages {
			if !isKept(models.UserMergeComputeAllocationUsage, u.ComputeAllocationID, u.UserID) {
				if err := s.usages.DeleteByAllocationAndUser(ctx, tx, u.ComputeAllocationID, u.UserID); err != nil {
					return err
				}
			}
		}
		if err := s.usages.ReassignUser(ctx, tx, retiringID, survivingID); err != nil {
			return fmt.Errorf("reassign allocation usage: %w", err)
		}
		if after, err := metaHolders(); err != nil {
			return err
		} else if (after[0] == 0 && metaHoldersBefore[0] > 0) || (after[1] == 0 && metaHoldersBefore[1] > 0) {
			return fmt.Errorf("%w: the picks would leave no holder of %s or %s", ErrInvalidInput, models.PrivilegesGrant, models.RolesManage)
		}
		if err := s.users.UpdateStatus(ctx, tx, retiringID, models.UserMerged); err != nil {
			return err
		}
		retiring.Status = models.UserMerged
		if err := s.publishUserTx(ctx, tx, events.UserUpdateEvent, retiring); err != nil {
			return err
		}
		if err := s.storages.ReleaseByUser(ctx, tx, retiringID); err != nil {
			return fmt.Errorf("release storages: %w", err)
		}
		if err := s.publishUserTx(ctx, tx, events.UserUpdateEvent, survivor); err != nil {
			return err
		}
		if err := s.writeAuditTx(ctx, tx, userEntity, userAuditMerged, survivingID, map[string]any{
			"actor_id":         mergedBy,
			"retiring_user_id": retiringID,
			"kept":             kept,
			"dropped":          dropped,
		}); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.UserMergeEvent, merge)
	}(); err != nil {
		return nil, fmt.Errorf("merge users: %w", err)
	}
	s.InvalidateAllIdentities()
	return survivor, nil
}

// canBeMerged returns true for the user statuses eligible for merging:
// ACTIVE (already linked) or PENDING (provisioned upstream, not yet linked).
// INACTIVE, SUSPENDED, and MERGED are intentionally excluded.
func canBeMerged(s models.UserStatus) bool {
	return s == models.UserActive || s == models.UserPending
}

const userAuditMerged = "USER_MERGED"

// UserMergeChoices returns every item the two users hold as the choices of
// models.UserMergeOption. An item both users hold alike is one option, the survivor's.
func (s *Service) UserMergeChoices(ctx context.Context, survivingID, retiringID string) (choices [][]models.UserMergeOption, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		plan, err := s.planUserMergeTx(ctx, tx, survivingID, retiringID)
		if err == nil {
			choices = plan.choices
		}
		return err
	})
	return
}

// userMergeHeld is everything the two users of a merge hold, the survivor's rows first.
type userMergeHeld struct {
	identities   []models.UserIdentity
	accounts     []models.ComputeClusterUser
	memberships  []models.ComputeAllocationMembership
	projectRoles []models.ProjectMembership
	privileges   []models.UserPrivilege
	roles        []models.UserRole
	acceptances  []models.UserAgreementAcceptance
	usages       []store.UserAllocationUsage
}

func (s *Service) listHeldByEitherTx(ctx context.Context, tx *sql.Tx, survivingID, retiringID string) (held userMergeHeld, err error) {
	for _, userID := range []string{survivingID, retiringID} {
		identities, err := s.userIdentities.FindByUser(ctx, userID)
		if err != nil {
			return held, fmt.Errorf("list user identities: %w", err)
		}
		accounts, err := s.clusterUsers.FindByUserTx(ctx, tx, userID)
		if err != nil {
			return held, fmt.Errorf("list compute cluster users: %w", err)
		}
		memberships, err := s.allocMemberships.FindByUser(ctx, userID)
		if err != nil {
			return held, fmt.Errorf("list compute allocation memberships: %w", err)
		}
		projectRoles, err := s.projectMemberships.FindByUser(ctx, userID)
		if err != nil {
			return held, fmt.Errorf("list project roles: %w", err)
		}
		privileges, err := s.userPrivileges.ListByUser(ctx, userID)
		if err != nil {
			return held, fmt.Errorf("list privileges: %w", err)
		}
		roles, err := s.userRoles.ListByUser(ctx, userID)
		if err != nil {
			return held, fmt.Errorf("list roles: %w", err)
		}
		acceptances, err := s.acceptances.ListByUserTx(ctx, tx, userID)
		if err != nil {
			return held, fmt.Errorf("list agreement acceptances: %w", err)
		}
		usages, err := s.usages.SumByUserTx(ctx, tx, userID)
		if err != nil {
			return held, fmt.Errorf("list allocation usage: %w", err)
		}
		held.identities = append(held.identities, identities...)
		held.accounts = append(held.accounts, accounts...)
		held.memberships = append(held.memberships, memberships...)
		held.projectRoles = append(held.projectRoles, projectRoles...)
		held.privileges = append(held.privileges, privileges...)
		held.roles = append(held.roles, roles...)
		held.acceptances = append(held.acceptances, acceptances...)
		held.usages = append(held.usages, usages...)
	}
	return held, nil
}

// userMergeOptionID names a held row in the picks of a merge.
func userMergeOptionID(kind models.UserMergeItemKind, idParts ...string) string {
	return string(kind) + ":" + strings.Join(idParts, ":")
}

// userMergeChoices groups the held rows by what the merged user can hold once:
// an account per cluster, a membership per allocation, a role per project, a
// grant per privilege and per role, and an acceptance per agreement.
func (s *Service) userMergeChoices(ctx context.Context, held userMergeHeld, survivingID, retiringID string) ([][]models.UserMergeOption, error) {
	var choices [][]models.UserMergeOption
	choiceOf := map[string]int{}
	add := func(kind models.UserMergeItemKind, userID, label, detail, heldOncePer string, idParts ...string) {
		option := models.UserMergeOption{ID: userMergeOptionID(kind, idParts...), Kind: kind, UserID: userID, Label: label, Detail: detail}
		slot := string(kind) + "/" + heldOncePer
		i, grouped := choiceOf[slot]
		if !grouped {
			i, choiceOf[slot] = len(choices), len(choices)
			choices = append(choices, nil)
		}
		// The retiring user's copy of what the survivor holds is no option: it goes with the retiring user.
		if !slices.ContainsFunc(choices[i], func(o models.UserMergeOption) bool { return o.Label == option.Label && o.Detail == option.Detail }) {
			choices[i] = append(choices[i], option)
		}
	}

	for _, e := range held.identities {
		add(models.UserMergeUserIdentity, e.UserID, e.Source+": "+e.ExternalID, e.Email, e.ID, e.ID)
	}
	for _, cu := range held.accounts {
		cluster, err := s.GetComputeCluster(ctx, cu.ComputeClusterID)
		if err != nil {
			return nil, err
		}
		provisioned := "not provisioned"
		if cu.ProvisionedAt != nil {
			provisioned = "provisioned"
		}
		detail := fmt.Sprintf("%s · %s · %s", cu.AccessLevel, cu.ApprovalStatus, provisioned)
		add(models.UserMergeComputeClusterUser, cu.UserID, cu.LocalUsername+" on "+cluster.Name, detail, cu.ComputeClusterID, cu.ID)
	}
	for _, m := range held.memberships {
		allocation, err := s.GetComputeAllocation(ctx, m.ComputeAllocationID)
		if err != nil {
			return nil, err
		}
		add(models.UserMergeComputeAllocationMembership, m.UserID, allocation.ProjectOriginatedID, string(m.MembershipStatus), m.ComputeAllocationID, m.ID)
	}
	for _, pm := range held.projectRoles {
		project, err := s.GetProject(ctx, pm.ProjectID)
		if err != nil {
			return nil, err
		}
		if project.ProjectPIID != survivingID && project.ProjectPIID != retiringID {
			add(models.UserMergeProjectRole, pm.UserID, string(pm.Role)+" on "+project.Title, "", pm.ProjectID, pm.ProjectID, pm.UserID)
		}
	}
	for _, g := range held.privileges {
		add(models.UserMergePrivilege, g.UserID, string(g.Privilege), "", string(g.Privilege), g.ID)
	}
	for _, g := range held.roles {
		role, err := s.GetRole(ctx, g.RoleID)
		if err != nil {
			return nil, err
		}
		add(models.UserMergeRole, g.UserID, role.Name, "", g.RoleID, g.RoleID, g.UserID)
	}
	for _, a := range held.acceptances {
		agreement, err := s.GetUserAgreement(ctx, a.AgreementID)
		if err != nil {
			return nil, err
		}
		add(models.UserMergeAgreementAcceptance, a.UserID, agreement.Title+" "+agreement.VersionLabel, "", a.AgreementID, a.ID)
	}
	for _, u := range held.usages {
		allocation, err := s.GetComputeAllocation(ctx, u.ComputeAllocationID)
		if err != nil {
			return nil, err
		}
		detail := fmt.Sprintf("%d records · %.2f SU", u.Records, u.SU)
		add(models.UserMergeComputeAllocationUsage, u.UserID, allocation.ProjectOriginatedID, detail, u.ComputeAllocationID+"/"+u.UserID, u.ComputeAllocationID, u.UserID)
	}
	return choices, nil
}

// checkUserMergePicks refuses picks that break the rules of models.UserMergeOption.
func checkUserMergePicks(choices [][]models.UserMergeOption, kept, dropped []string) error {
	timesNamed := map[string]int{}
	for _, id := range slices.Concat(kept, dropped) {
		timesNamed[id]++
	}
	options := 0
	for _, choice := range choices {
		var keptLabel string
		for _, option := range choice {
			options++
			switch {
			case timesNamed[option.ID] != 1:
				return fmt.Errorf("%w: %q must be named once, as kept or dropped", ErrInvalidInput, option.Label)
			case !slices.Contains(kept, option.ID):
			case keptLabel != "":
				return fmt.Errorf("%w: the merged user can keep only one of %q and %q", ErrInvalidInput, keptLabel, option.Label)
			default:
				keptLabel = option.Label
			}
		}
		if keptLabel == "" && (len(choice) > 1 || choice[0].Kind == models.UserMergeComputeAllocationMembership) {
			return fmt.Errorf("%w: the merged user must keep one of %q", ErrInvalidInput, choice[0].Label)
		}
	}
	if options != len(timesNamed) {
		return fmt.Errorf("%w: the picks name an item neither user holds", ErrInvalidInput)
	}
	return nil
}
