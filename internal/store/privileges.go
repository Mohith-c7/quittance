package store

import (
	"context"
	"fmt"
	"strings"
)

// PrivilegedRoleError reports that the runtime role could bypass row-level security, directly or by way of
// the files, programs or replication stream of the database server.
type PrivilegedRoleError struct {
	Role    string
	Reasons []string
}

func (e *PrivilegedRoleError) Error() string {
	return fmt.Sprintf("database role %q must not be used by the server: it %s", e.Role, strings.Join(e.Reasons, ", and it "))
}

// CheckRuntimeRole returns a *PrivilegedRoleError unless the connected role is subject to row-level
// security. Attributes and ownership count when they can be reached through role membership too, because
// the session could then assume them with SET ROLE. Both the session and the current role are examined:
// if a connection option switched to a harmless role, RESET ROLE would undo it.
func (s *Store) CheckRuntimeRole(ctx context.Context) error {
	var role string
	var super, bypass, replication, serverAccess, ownsTables, ownsSchema bool
	err := s.pool.QueryRow(ctx, `
		with reachable as (
			select oid, rolname, rolsuper, rolbypassrls, rolreplication
			from pg_catalog.pg_roles
			where pg_has_role(session_user, oid, 'MEMBER') or pg_has_role(current_user, oid, 'MEMBER')
		), app_schema as (
			select oid, nspowner from pg_catalog.pg_namespace where nspname = 'public'
		)
		select
			session_user::text,
			exists (select from reachable where rolsuper),
			exists (select from reachable where rolbypassrls),
			exists (select from reachable where rolreplication),
			exists (
				select from reachable
				where rolname in ('pg_read_server_files', 'pg_write_server_files', 'pg_execute_server_program')
			),
			exists (
				select from pg_catalog.pg_class c
				join app_schema n on n.oid = c.relnamespace
				join reachable r on r.oid = c.relowner
				where c.relkind in ('r', 'p')
			),
			exists (select from app_schema n join reachable r on r.oid = n.nspowner)`,
	).Scan(&role, &super, &bypass, &replication, &serverAccess, &ownsTables, &ownsSchema)
	if err != nil {
		return fmt.Errorf("inspect runtime role: %w", err)
	}

	var reasons []string
	if super {
		// A superuser is implicitly a member of every role, so the other findings would add nothing.
		reasons = append(reasons, "is a superuser or can become one")
	} else {
		if bypass {
			reasons = append(reasons, "has or can assume BYPASSRLS")
		}
		if replication {
			reasons = append(reasons, "has or can assume REPLICATION")
		}
		if serverAccess {
			reasons = append(reasons, "can access files or run programs on the database server through a predefined role")
		}
		if ownsTables {
			reasons = append(reasons, "owns or can assume ownership of tables in the application schema")
		}
		if ownsSchema {
			reasons = append(reasons, "owns or can assume ownership of the application schema or database")
		}
	}
	if len(reasons) > 0 {
		return &PrivilegedRoleError{Role: role, Reasons: reasons}
	}
	return nil
}
