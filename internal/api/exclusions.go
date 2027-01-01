package api

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/aafeher/gopura/internal/store"
)

// mostHolders is how many people an exclusion names. The number says how many there are.
const mostHolders = 10

// Exclusion is exported because its name becomes the name of the type in the client.
type Exclusion struct {
	ID          string       `json:"id"`
	Role        Named        `json:"role" doc:"The role of this application"`
	Other       RoleName     `json:"other" doc:"The role that nobody may have together with it, of this or of another application"`
	Reason      string       `json:"reason"`
	Holders     []PersonName `json:"holders" nullable:"false" doc:"The first 10 people who have both all the same, by name"`
	HolderCount int          `json:"holderCount" doc:"How many people have both"`
}

// NewExclusion is exported for the same reason.
type NewExclusion struct {
	RoleID      string `json:"roleId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$" doc:"A role of this application"`
	OtherRoleID string `json:"otherRoleId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	Reason      string `json:"reason" maxLength:"1000" doc:"Whoever cannot get a role because of this reads it"`
}

type (
	newExclusion struct {
		ID   string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		Body NewExclusion
	}
	exclusionInput struct {
		ID          string `path:"id" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
		ExclusionID string `path:"exclusionId" pattern:"^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$"`
	}
)

func (a *Applications) exclusions(ctx context.Context, applicationID string) ([]Exclusion, error) {
	found, err := a.store.Exclusions(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	exclusions := make([]Exclusion, len(found))
	for i, one := range found {
		exclusions[i] = Exclusion{
			ID: one.ID, Role: Named{ID: one.RoleID, Name: one.RoleName}, Other: roleNameOf(one.Other), Reason: one.Reason,
			Holders: []PersonName{}, HolderCount: len(one.Both),
		}
		for _, person := range one.Both[:min(len(one.Both), mostHolders)] {
			exclusions[i].Holders = append(exclusions[i].Holders, PersonName(person))
		}
	}
	return exclusions, nil
}

func (a *Applications) addExclusion(ctx context.Context, id string, wanted NewExclusion, actorID string) (*applicationOutput, error) {
	application, err := a.store.Application(ctx, id)
	if err != nil {
		return nil, applicationProblem(err)
	}
	var wrong []string
	if !slices.ContainsFunc(application.Roles, func(role store.Role) bool { return role.ID == wanted.RoleID }) {
		wrong = append(wrong, "body.roleId")
	}
	if wanted.OtherRoleID == wanted.RoleID {
		wrong = append(wrong, "body.otherRoleId")
	}
	reason := strings.TrimSpace(wanted.Reason)
	if reason == "" || !isLongText(reason) {
		wrong = append(wrong, "body.reason")
	}
	if len(wrong) > 0 {
		return nil, invalid(wrong...)
	}
	err = a.store.AddExclusion(ctx, id, wanted.RoleID, wanted.OtherRoleID, reason, actorID, a.now())
	switch {
	case errors.Is(err, store.ErrNoRole):
		return nil, invalid("body.otherRoleId")
	case errors.Is(err, store.ErrAlreadyExcluded):
		return nil, fail(codeExclusionExists)
	case err != nil:
		return nil, err
	}
	return a.get(ctx, id)
}

func (a *Applications) endExclusion(ctx context.Context, id, exclusionID, actorID string) (*applicationOutput, error) {
	err := a.store.EndExclusion(ctx, id, exclusionID, actorID, a.now())
	if errors.Is(err, store.ErrNoExclusion) {
		return nil, fail(codeNotFound)
	}
	if err != nil {
		return nil, err
	}
	return a.get(ctx, id)
}
