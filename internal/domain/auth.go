// Package domain holds core types shared by all layers.
package domain

import "slices"

// Role of an API client or an administrator account. Must match SQL role_permissions().
type Role string

const (
	// API clients (CHECK on api_clients.role)
	RoleAdmin    Role = "admin" // also an account role
	RoleImporter Role = "importer"
	RoleReviewer Role = "reviewer"
	RoleReader   Role = "reader"
	// administrator accounts (CHECK on admin_users.role)
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

var (
	// ClientRoles are the roles of API clients (tokens).
	ClientRoles = []Role{RoleAdmin, RoleImporter, RoleReviewer, RoleReader}
	// UserRoles are the roles of administrator accounts (login and password).
	UserRoles = []Role{RoleAdmin, RoleOperator, RoleViewer}
)

// Permission of a caller. Must match SQL all_permissions().
type Permission string

const (
	PermCatalogRead       Permission = "catalog:read"
	PermCatalogWrite      Permission = "catalog:write" // includes product:write
	PermProductWrite      Permission = "product:write" // products only: no categories, attributes or reference lists
	PermImportRead        Permission = "import:read"
	PermImportRun         Permission = "import:run"
	PermImportCancel      Permission = "import:cancel"
	PermMappingRead       Permission = "mapping:read"
	PermMappingConfirm    Permission = "mapping:confirm"
	PermTranslationReview Permission = "translation:review"
	PermClientsManage     Permission = "clients:manage"
	PermAuditRead         Permission = "audit:read"
	PermPurchaseRead      Permission = "purchase:read" // supplier purchase and minimum prices
)

// AllPermissions lists every permission.
var AllPermissions = []Permission{
	PermCatalogRead, PermCatalogWrite, PermProductWrite, PermImportRead, PermImportRun, PermImportCancel,
	PermMappingRead, PermMappingConfirm, PermTranslationReview, PermClientsManage, PermAuditRead,
	PermPurchaseRead,
}

// RolePermissions is the base permission set of each role (mirrors SQL role_permissions()).
var RolePermissions = map[Role][]Permission{
	RoleAdmin:    AllPermissions,
	RoleImporter: {PermCatalogRead, PermImportRead, PermImportRun, PermImportCancel, PermMappingRead},
	RoleReviewer: {PermCatalogRead, PermImportRead, PermMappingRead, PermMappingConfirm, PermTranslationReview, PermAuditRead},
	RoleReader:   {PermCatalogRead},
	RoleOperator: {PermCatalogRead, PermProductWrite, PermImportRead, PermImportRun, PermMappingRead},
	RoleViewer:   {PermCatalogRead, PermImportRead, PermMappingRead},
}

// Authentication types of a principal.
const (
	AuthToken   = "api_token"
	AuthSession = "session"
)

// Principal is an authenticated caller: an API token client, an administrator with a session, later an OIDC subject.
type Principal struct {
	ClientID    int64
	UserID      int64  // administrator account (AuthType session)
	SessionID   int64  // administrator session
	Name        string // client name or login
	DisplayName string
	Role        Role
	Permissions []Permission // role permissions + extra permissions
	AuthType    string       // api_token | bootstrap | session | oidc
}

// Can reports whether the principal holds permission p.
func (p Principal) Can(perm Permission) bool {
	return slices.Contains(p.Permissions, perm) ||
		perm == PermProductWrite && slices.Contains(p.Permissions, PermCatalogWrite)
}

// ActorType is the audit actor type (catalog_audit_logs.actor_type).
func (p Principal) ActorType() string {
	if p.AuthType == AuthSession {
		return "user"
	}
	return "api_client"
}

// Actor names the caller in import jobs and logs: "user:login" or "api_client:name".
func (p Principal) Actor() string { return p.ActorType() + ":" + p.Name }
