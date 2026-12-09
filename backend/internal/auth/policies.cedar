// devTrack RBAC policies.
//
// Model: principal = DevTrack::Human or DevTrack::Agent with a "role"
// attribute (their role in the workspace being accessed); resource = the
// DevTrack::Workspace that owns the thing being touched; action = one of
// the DevTrack::Action entities listed in authorizer.go.
//
// Cedar denies by default. A request is allowed only if some permit matches
// and no forbid matches, so the forbids below win over any future permit.

// Owners and admins can do anything a human can do in their workspace.
@id("human-admins")
permit (
    principal is DevTrack::Human,
    action,
    resource is DevTrack::Workspace
)
when { ["owner", "admin"].contains(principal.role) };

// Members do day-to-day work but can't delete projects or manage the
// workspace (members, agents, settings).
@id("human-members")
permit (
    principal is DevTrack::Human,
    action in [
        DevTrack::Action::"workspace:read",
        DevTrack::Action::"project:create",
        DevTrack::Action::"project:read",
        DevTrack::Action::"project:update",
        DevTrack::Action::"task:create",
        DevTrack::Action::"task:read",
        DevTrack::Action::"task:update",
        DevTrack::Action::"task:delete",
        DevTrack::Action::"comment:create",
        DevTrack::Action::"dependency:write",
        DevTrack::Action::"job:create",
        DevTrack::Action::"job:read",
        DevTrack::Action::"job:review",
        DevTrack::Action::"job:cancel"
    ],
    resource is DevTrack::Workspace
)
when { principal.role == "member" };

// Agents get least privilege: read what they need, pull their own work,
// report results, and comment on tasks to explain progress. Ownership of a
// specific job is checked in the handler.
@id("agents-minimal")
permit (
    principal is DevTrack::Agent,
    action in [
        DevTrack::Action::"workspace:read",
        DevTrack::Action::"project:read",
        DevTrack::Action::"task:read",
        DevTrack::Action::"comment:create",
        DevTrack::Action::"job:read",
        DevTrack::Action::"job:claim",
        DevTrack::Action::"job:report"
    ],
    resource is DevTrack::Workspace
)
when { principal.role == "agent" };

// Human in the loop: an agent can never approve work, hand work out, change
// the dependency graph, delete anything, or manage the workspace.
@id("agents-never")
forbid (
    principal is DevTrack::Agent,
    action in [
        DevTrack::Action::"workspace:manage",
        DevTrack::Action::"project:create",
        DevTrack::Action::"project:update",
        DevTrack::Action::"project:delete",
        DevTrack::Action::"task:create",
        DevTrack::Action::"task:update",
        DevTrack::Action::"task:delete",
        DevTrack::Action::"dependency:write",
        DevTrack::Action::"job:create",
        DevTrack::Action::"job:review",
        DevTrack::Action::"job:cancel"
    ],
    resource
);

// Claiming and reporting jobs is the agent protocol; humans don't do it.
@id("humans-not-agents")
forbid (
    principal is DevTrack::Human,
    action in [DevTrack::Action::"job:claim", DevTrack::Action::"job:report"],
    resource
);
