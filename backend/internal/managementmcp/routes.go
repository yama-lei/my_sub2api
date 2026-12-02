package managementmcp

import (
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
)

// The route index is the code-mode sandbox's view of the management API: every
// route registered on the private dispatcher, minus account-security routes.
// Calls still pass through the same in-process router, so JWT-role checks,
// ownership checks, audit logging, step-up gates (which always refuse machine
// credentials) and read-only grants keep applying unchanged.
const (
	apiPrefix            = "/api/v1"
	maxGenericPathLength = 512
)

// genericDeniedPrefixes are account-security and credential-delegation routes an
// MCP grant must never drive, even with admin scope: they would let a machine
// credential approve new grants, change login factors or take over identity.
var genericDeniedPrefixes = []string{
	"/user/mcp",
	"/user/password",
	"/user/totp",
	"/user/passkeys",
	"/user/account-bindings",
	"/user/auth-identities",
}

var genericSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9._~:@+\-]+$`)

type genericRoute struct {
	Method   string
	Path     string // full gin template, including /api/v1
	Handler  string
	segments []string
}

type routeIndex struct{ routes []genericRoute }

func newRouteIndex(dispatcher http.Handler) *routeIndex {
	engine, ok := dispatcher.(*gin.Engine)
	if !ok {
		return nil
	}
	idx := &routeIndex{}
	for _, r := range engine.Routes() {
		if !strings.HasPrefix(r.Path, apiPrefix+"/") || genericRouteDenied(r.Path) {
			continue
		}
		idx.routes = append(idx.routes, genericRoute{
			Method: r.Method, Path: r.Path, Handler: shortHandlerName(r.Handler),
			segments: strings.Split(strings.TrimPrefix(r.Path, "/"), "/"),
		})
	}
	sort.Slice(idx.routes, func(i, j int) bool {
		if idx.routes[i].Path != idx.routes[j].Path {
			return idx.routes[i].Path < idx.routes[j].Path
		}
		return idx.routes[i].Method < idx.routes[j].Method
	})
	if len(idx.routes) == 0 {
		return nil
	}
	return idx
}

func genericRouteDenied(path string) bool {
	rel := strings.TrimPrefix(path, apiPrefix)
	for _, prefix := range genericDeniedPrefixes {
		if rel == prefix || strings.HasPrefix(rel, prefix+"/") {
			return true
		}
	}
	// WebSocket upgrades cannot be served through a buffered tool call.
	return strings.Contains(rel+"/", "/ws/")
}

// shortHandlerName turns "github.com/x/internal/handler/admin.(*AccountHandler).Create-fm"
// into "admin.AccountHandler.Create", which hints the agent at the operation.
func shortHandlerName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSuffix(name, "-fm")
	return strings.NewReplacer("(*", "", ")", "").Replace(name)
}

func genericAdminPath(template string) bool {
	return template == apiPrefix+"/admin" || strings.HasPrefix(template, apiPrefix+"/admin/")
}

// match resolves a concrete path to its gin template using gin's precedence:
// at the first differing segment, a static segment beats a parameter, which
// beats a catch-all. DispatchAuth re-checks the template against c.FullPath(),
// so any disagreement with gin fails closed.
func (idx *routeIndex) match(method, path string) (genericRoute, bool) {
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var best genericRoute
	var bestRank []int
	for _, route := range idx.routes {
		if route.Method != method {
			continue
		}
		rank, ok := matchSegments(route.segments, segments)
		if !ok {
			continue
		}
		if bestRank == nil || lessRank(rank, bestRank) {
			best, bestRank = route, rank
		}
	}
	return best, bestRank != nil
}

func matchSegments(template, concrete []string) ([]int, bool) {
	rank := make([]int, 0, len(template))
	for i, seg := range template {
		if strings.HasPrefix(seg, "*") {
			if i >= len(concrete) {
				return nil, false
			}
			return append(rank, 2), true
		}
		if i >= len(concrete) {
			return nil, false
		}
		switch {
		case strings.HasPrefix(seg, ":"):
			if concrete[i] == "" {
				return nil, false
			}
			rank = append(rank, 1)
		case seg == concrete[i]:
			rank = append(rank, 0)
		default:
			return nil, false
		}
	}
	return rank, len(template) == len(concrete)
}

func lessRank(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) > len(b)
}

func normalizeGenericPath(raw string) (string, bool) {
	path := strings.TrimSpace(raw)
	if !strings.HasPrefix(path, apiPrefix+"/") {
		path = apiPrefix + path
	}
	if len(path) > maxGenericPathLength || !strings.HasPrefix(path, apiPrefix+"/") {
		return "", false
	}
	for _, seg := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if seg == "." || seg == ".." || (seg != "" && !genericSegmentPattern.MatchString(seg)) {
			return "", false
		}
	}
	if strings.Contains(path, "//") {
		return "", false
	}
	return path, true
}

func genericSpec(r genericRoute) ToolSpec {
	return ToolSpec{
		Name: ExecuteTool, Method: r.Method, Path: r.Path,
		Admin: genericAdminPath(r.Path), ReadOnly: r.Method == http.MethodGet,
		// Creating an API key is the one place a secret is returned on purpose.
		RevealCreatedKey: r.Method == http.MethodPost && r.Path == apiPrefix+"/keys",
	}
}

// ToolSpec is the authorization unit DispatchAuth checks for each sandboxed
// API call: one HTTP method on one gin route template.
type ToolSpec struct {
	Name             string
	Method           string
	Path             string
	Admin            bool
	ReadOnly         bool
	RevealCreatedKey bool
}

func (idx *routeIndex) find(method, template string) (genericRoute, bool) {
	want := normalizeTemplate(template)
	for _, r := range idx.routes {
		if r.Method == method && normalizeTemplate(r.Path) == want {
			return r, true
		}
	}
	return genericRoute{}, false
}

// normalizeTemplate erases parameter names so /a/:id and /a/:param compare equal.
func normalizeTemplate(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ":") {
			parts[i] = ":"
		} else if strings.HasPrefix(p, "*") {
			parts[i] = "*"
		}
	}
	return strings.Join(parts, "/")
}
