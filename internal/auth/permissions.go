// Package auth decides who is calling and what they may do: passwords, sessions, API keys, the permission
// table, and the guard that every route passes through.
package auth

import "slices"

// Role is what a member may do in one organisation.
type Role string

const (
	Admin    Role = "admin"
	Approver Role = "approver"
	Analyst  Role = "analyst"
	Viewer   Role = "viewer"
)

var roles = []Role{Admin, Approver, Analyst, Viewer}

// Roles returns every role, the most powerful first.
func Roles() []Role { return slices.Clone(roles) }

// ValidRole reports whether r is one of the roles.
func ValidRole(r Role) bool { return slices.Contains(roles, r) }

// Permission names one thing that a caller may be allowed to do.
type Permission string

const (
	MemberRead         Permission = "member.read"
	MemberManage       Permission = "member.manage"
	MemberAddExisting  Permission = "member.add_existing"
	APIKeyRead         Permission = "api_key.read"
	APIKeyManage       Permission = "api_key.manage"
	AuditRead          Permission = "audit.read"
	OrganizationList   Permission = "organization.list"
	OrganizationCreate Permission = "organization.create"

	LedgerRead            Permission = "ledger.read"
	LedgerIssueCheckpoint Permission = "ledger.issue_checkpoint"
	LedgerRotateKey       Permission = "ledger.rotate_key"
	PolicyRead            Permission = "policy.read"
	PolicyManage          Permission = "policy.manage"
	PackExport            Permission = "pack.export"

	DomainRead   Permission = "domain.read"
	DomainManage Permission = "domain.manage"
	DomainRemove Permission = "domain.remove"
	RunRead      Permission = "run.read"

	CaseRead      Permission = "case.read"
	CaseWork      Permission = "case.work"
	FindingCreate Permission = "finding.create"

	VantageRead   Permission = "vantage.read"
	VantageManage Permission = "vantage.manage"

	// The endpoints of these three arrive in later phases. They are defined now so that no API key can be
	// issued under rules that would let it hold them.
	ActionApprove     Permission = "action.approve"
	CaseAcceptRisk    Permission = "case.accept_risk"
	CaseAttestClosure Permission = "case.attest_closure"
)

// Grant is one row of the permission table.
type Grant struct {
	Permission  Permission
	Description string
	// Roles hold the permission in their organisation.
	Roles []Role
	// Operator permissions concern the installation. They belong to users with the operator flag, whatever
	// their role, and never to a role.
	Operator bool
	// SessionOnly permissions need a signed-in person. An API key never holds them, whatever its role.
	SessionOnly bool
}

// grants is the only place that says who may do what. docs/security/permissions.md is generated from it.
//
// Managing members and keys is session-only because it leads to the other session-only permissions: a key
// that could create a user could sign in as that user.
//
// Accounts are shared by all organisations, and whoever creates one chooses its first password without proving
// whose address it is. So an admin alone may not bring an existing account into an organisation: the operator,
// whom all organisations trust, must have checked whose it is.
//
// Every member may ask for a checkpoint. It protects against whoever can rewrite the ledger, so nobody should need
// their permission. Rotating the key and changing the policy are session-only: a leaked key must not be able to lower
// the quorum or switch four eyes off, and the ledger names the person who did.
//
// Removing a domain is for admins in a session, because it ends every check of its host names, also those that watch over
// closed cases.
//
// Vantage points belong to the installation, and the evidence of every organisation rests on them. So operators enrol and
// revoke them, in a session, and every member sees them.
var grants = []Grant{
	{Permission: MemberRead, Description: "List the members of the organisation", Roles: []Role{Admin}},
	{Permission: MemberManage, Description: "Add members with a new account, change their role, disable and enable them", Roles: []Role{Admin}, SessionOnly: true},
	{Permission: MemberAddExisting, Description: "With `member.manage`: add a person who has an account already", Operator: true, SessionOnly: true},
	{Permission: APIKeyRead, Description: "List the API keys of the organisation (never their secrets)", Roles: []Role{Admin}},
	{Permission: APIKeyManage, Description: "Create and revoke API keys", Roles: []Role{Admin}, SessionOnly: true},
	{Permission: AuditRead, Description: "Read the audit log of the organisation", Roles: []Role{Admin}},
	{Permission: OrganizationList, Description: "List all organisations of the installation", Operator: true, SessionOnly: true},
	{Permission: OrganizationCreate, Description: "Create an organisation", Operator: true, SessionOnly: true},
	{Permission: LedgerRead, Description: "Read the ledger, its keys and issued checkpoints", Roles: roles},
	{Permission: LedgerIssueCheckpoint, Description: "Issue a signed checkpoint of the ledger", Roles: roles},
	{Permission: LedgerRotateKey, Description: "Replace the ledger key", Roles: []Role{Admin}, SessionOnly: true},
	{Permission: PolicyRead, Description: "Read the policy of the organisation", Roles: roles},
	{Permission: PolicyManage, Description: "Change the policy of the organisation", Roles: []Role{Admin}, SessionOnly: true},
	{Permission: DomainRead, Description: "Read domains, their proofs and their host names", Roles: roles},
	{Permission: DomainManage, Description: "Add domains, check their proofs now, add and remove host names", Roles: []Role{Admin, Approver, Analyst}},
	{Permission: DomainRemove, Description: "Remove a domain with its host names", Roles: []Role{Admin}, SessionOnly: true},
	{Permission: RunRead, Description: "Read runs and the signed observations in them", Roles: roles},
	{Permission: CaseRead, Description: "Read cases with their findings, runs and entries", Roles: roles},
	{Permission: CaseWork, Description: "Start and withdraw work on a case, claim a fix, check a new case again", Roles: []Role{Admin, Approver, Analyst}},
	{Permission: FindingCreate, Description: "Add findings by hand and by upload", Roles: []Role{Admin, Approver, Analyst}},
	{Permission: VantageRead, Description: "See the vantage points of the installation and what they did for the organisation", Roles: roles},
	{Permission: VantageManage, Description: "Create enrolment tokens and revoke vantage points", Operator: true, SessionOnly: true},
	{Permission: PackExport, Description: "Create, list and download evidence packs", Roles: []Role{Admin, Approver}},
	{Permission: ActionApprove, Description: "Approve a proposed action (phase 6)", Roles: []Role{Admin, Approver}, SessionOnly: true},
	{Permission: CaseAcceptRisk, Description: "Accept the risk of a case (phase 5)", Roles: []Role{Admin, Approver}, SessionOnly: true},
	{Permission: CaseAttestClosure, Description: "Attest the closure of a case (phase 5)", Roles: []Role{Admin, Approver}, SessionOnly: true},
}

// Grants returns the permission table.
func Grants() []Grant {
	out := slices.Clone(grants)
	for i := range out {
		out[i].Roles = slices.Clone(out[i].Roles)
	}
	return out
}

// RolesWith returns the roles that hold a permission, the most powerful first.
func RolesWith(p Permission) []Role {
	g, _ := grantFor(p)
	return slices.Clone(g.Roles)
}

func grantFor(p Permission) (Grant, bool) {
	i := slices.IndexFunc(grants, func(g Grant) bool { return g.Permission == p })
	if i < 0 {
		return Grant{}, false
	}
	return grants[i], true
}
