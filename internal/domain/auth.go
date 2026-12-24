// Package domain holds core types shared by all layers.
package domain

import "slices"

// Role of an API client. Must match CHECK on api_clients.role and SQL role_permissions().
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleImporter Role = "importer"
	RoleReviewer Role = "reviewer"
	RoleReader   Role = "reader"
)

// Permission of an API client. Must match CHECK on api_clients.permissions.
type Permission string

const (
	PermCatalogRead       Permission = "catalog:read"
	PermCatalogWrite      Permission = "catalog:write"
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
	PermCatalogRead, PermCatalogWrite, PermImportRead, PermImportRun, PermImportCancel,
	PermMappingRead, PermMappingConfirm, PermTranslationReview, PermClientsManage, PermAuditRead,
	PermPurchaseRead,
}

// RolePermissions is the base permission set of each role (mirrors SQL role_permissions()).
var RolePermissions = map[Role][]Permission{
	RoleAdmin:    AllPermissions,
	RoleImporter: {PermCatalogRead, PermImportRead, PermImportRun, PermImportCancel, PermMappingRead},
	RoleReviewer: {PermCatalogRead, PermImportRead, PermMappingRead, PermMappingConfirm, PermTranslationReview, PermAuditRead},
	RoleReader:   {PermCatalogRead},
}

// Principal is an authenticated caller: an API token client now, an OIDC subject later.
type Principal struct {
	ClientID    int64
	Name        string
	Role        Role
	Permissions []Permission // role permissions + extra permissions
	AuthType    string       // api_token | oidc
}

// Can reports whether the principal holds permission p.
func (p Principal) Can(perm Permission) bool { return slices.Contains(p.Permissions, perm) }
