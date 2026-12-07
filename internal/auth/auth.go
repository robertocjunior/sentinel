// Package auth defines role/group-based permissions (RBAC) for sentinel.
package auth

// Permission identifiers assigned to groups.
const (
	PermServiceView        = "service.view"
	PermServiceStart       = "service.start"
	PermServiceStop        = "service.stop"
	PermServiceRestart     = "service.restart"
	PermServiceBulk        = "service.bulk"
	PermConfigServers      = "config.servers"
	PermConfigServices     = "config.services"
	PermConfigDependencies = "config.dependencies"
	PermAdminUsers         = "admin.users"
	PermAuditView          = "audit.view"
)

// AllPermissions lists every valid permission in display order.
var AllPermissions = []string{
	PermServiceView,
	PermServiceStart,
	PermServiceStop,
	PermServiceRestart,
	PermServiceBulk,
	PermConfigServers,
	PermConfigServices,
	PermConfigDependencies,
	PermAdminUsers,
	PermAuditView,
}

// IsValidPermission reports whether p is a known permission identifier.
func IsValidPermission(p string) bool {
	for _, known := range AllPermissions {
		if known == p {
			return true
		}
	}
	return false
}

// Principal represents the authenticated user and effective permissions for a session.
type Principal struct {
	UserID     int64
	Username   string
	IsAdmin    bool
	GroupNames []string
	Perms      map[string]bool
}

// Can reports whether the authenticated user holds the requested permission.
// Administrators always have all permissions.
func (p *Principal) Can(perm string) bool {
	if p == nil {
		return false
	}
	if p.IsAdmin {
		return true
	}
	return p.Perms[perm]
}
