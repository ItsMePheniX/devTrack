package auth

import (
	_ "embed"
	"fmt"

	"github.com/cedar-policy/cedar-go"
)

//go:embed policies.cedar
var policyDocument []byte

// Action is a permission checked against the Cedar policies.
type Action string

const (
	ActWorkspaceRead   Action = "workspace:read"
	ActWorkspaceManage Action = "workspace:manage"
	ActProjectCreate   Action = "project:create"
	ActProjectRead     Action = "project:read"
	ActProjectUpdate   Action = "project:update"
	ActProjectDelete   Action = "project:delete"
	ActTaskCreate      Action = "task:create"
	ActTaskRead        Action = "task:read"
	ActTaskUpdate      Action = "task:update"
	ActTaskDelete      Action = "task:delete"
	ActCommentCreate   Action = "comment:create"
	ActDependencyWrite Action = "dependency:write"
	ActJobCreate       Action = "job:create"
	ActJobRead         Action = "job:read"
	ActJobReview       Action = "job:review"
	ActJobCancel       Action = "job:cancel"
	ActJobClaim        Action = "job:claim"
	ActJobReport       Action = "job:report"
)

// AllActions is used by tests to check the full permission matrix.
var AllActions = []Action{
	ActWorkspaceRead, ActWorkspaceManage,
	ActProjectCreate, ActProjectRead, ActProjectUpdate, ActProjectDelete,
	ActTaskCreate, ActTaskRead, ActTaskUpdate, ActTaskDelete, ActCommentCreate,
	ActDependencyWrite,
	ActJobCreate, ActJobRead, ActJobReview, ActJobCancel, ActJobClaim, ActJobReport,
}

// Authorizer evaluates the embedded Cedar policy set. The policies are
// parsed once at startup; evaluation is in-memory and safe for concurrent use.
type Authorizer struct {
	policies *cedar.PolicySet
}

func NewAuthorizer() (*Authorizer, error) {
	ps, err := cedar.NewPolicySetFromBytes("policies.cedar", policyDocument)
	if err != nil {
		return nil, fmt.Errorf("parse cedar policies: %w", err)
	}
	return &Authorizer{policies: ps}, nil
}

// Allowed reports whether principal p, holding role in the workspace, may
// perform action there.
func (a *Authorizer) Allowed(p Principal, role string, action Action, workspaceID string) bool {
	principalType := cedar.EntityType("DevTrack::Human")
	if p.Kind == KindAgent {
		principalType = "DevTrack::Agent"
	}
	principal := cedar.NewEntityUID(principalType, cedar.String(p.ID.String()))
	resource := cedar.NewEntityUID("DevTrack::Workspace", cedar.String(workspaceID))

	entities := cedar.EntityMap{
		principal: {
			UID:        principal,
			Attributes: cedar.NewRecord(cedar.RecordMap{"role": cedar.String(role)}),
		},
		resource: {UID: resource},
	}
	decision, _ := cedar.Authorize(a.policies, entities, cedar.Request{
		Principal: principal,
		Action:    cedar.NewEntityUID("DevTrack::Action", cedar.String(action)),
		Resource:  resource,
	})
	return decision == cedar.Allow
}
