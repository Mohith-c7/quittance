package auth

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/Mohith-c7/quittance/internal/httpx"
)

// Access says who may use a route. Every route has exactly one.
type Access struct {
	kind       accessKind
	permission Permission
}

type accessKind int

const (
	accessUndeclared accessKind = iota
	accessPublic
	accessSignedIn
	accessPasswordChange
	accessPermission
	accessVantage
)

// Public routes need no credentials, and ignore any that are sent.
func Public() Access { return Access{kind: accessPublic} }

// SignedIn routes are for every signed-in person, whatever their role. An API key cannot use them.
func SignedIn() Access { return Access{kind: accessSignedIn} }

// SignedInWithAnyPassword is SignedIn, and also admits a person who must change their password first.
func SignedInWithAnyPassword() Access { return Access{kind: accessPasswordChange} }

// Require admits callers that hold the permission.
func Require(p Permission) Access { return Access{kind: accessPermission, permission: p} }

// VantagePoint routes are for enrolled vantage points, which identify themselves with their credential. No person and no API
// key can use them. VantageFrom returns the caller.
func VantagePoint() Access { return Access{kind: accessVantage} }

func (a Access) String() string {
	switch a.kind {
	case accessPublic:
		return "public"
	case accessSignedIn:
		return "signed in"
	case accessPasswordChange:
		return "signed in (also before a required password change)"
	case accessPermission:
		return string(a.permission)
	case accessVantage:
		return "credential of a vantage point"
	}
	return "undeclared"
}

// Route is one row of the route table.
type Route struct {
	Pattern string
	Access  Access
}

// Routes registers handlers behind the guard. The API is built only through it, so no handler can be
// reached without a declared access.
type Routes struct {
	router *httpx.Router
	guard  func(Access, http.Handler) http.Handler
	list   []Route
}

// NewRoutes returns an empty route table.
func (s *Service) NewRoutes() *Routes { return &Routes{router: httpx.NewRouter(), guard: s.protect} }

// Handle registers a handler. Like httpx.Router.Handle it panics on a programming error, here also on an
// undeclared access or a permission that is not in the table; tests build the full table.
func (rt *Routes) Handle(pattern string, access Access, h http.Handler) {
	if access.kind == accessUndeclared {
		panic("auth: route " + pattern + " declares no access")
	}
	if _, ok := grantFor(access.permission); access.kind == accessPermission && !ok {
		panic(fmt.Sprintf("auth: route %s requires %q, which is not in the permission table", pattern, access.permission))
	}
	rt.router.Handle(pattern, rt.guard(access, h))
	rt.list = append(rt.list, Route{Pattern: pattern, Access: access})
}

// List returns the routes in registration order.
func (rt *Routes) List() []Route { return slices.Clone(rt.list) }

// Router returns the router that serves the routes.
func (rt *Routes) Router() *httpx.Router { return rt.router }
