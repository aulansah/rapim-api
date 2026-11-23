package server

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/aulansah/rapim-api/internal/config"
	"github.com/aulansah/rapim-api/internal/platform/cache"
)

// TestOpenAPIMatchesRoutes keeps the spec honest: every /api route registered
// in Fiber must be documented, and every documented operation must exist.
// No database is needed: building the router does not touch it.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	app := New(Deps{Cfg: config.Config{JWTSecret: "x", CORSOrigins: "*"}, Log: zap.NewNop(), Cache: cache.Noop{}})

	var spec struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	require.NoError(t, json.Unmarshal(openAPISpec, &spec))

	documented := map[string]bool{}
	for path, ops := range spec.Paths {
		for method := range ops {
			documented[strings.ToUpper(method)+" "+path] = true
		}
	}

	registered := map[string]bool{}
	for _, r := range app.GetRoutes(true) {
		if !strings.HasPrefix(r.Path, "/api/") || r.Method == "HEAD" || r.Method == "OPTIONS" {
			continue
		}
		// Fiber writes params as :id; OpenAPI as {id}.
		parts := strings.Split(r.Path, "/")
		for i, p := range parts {
			if strings.HasPrefix(p, ":") {
				parts[i] = "{" + p[1:] + "}"
			}
		}
		registered[r.Method+" "+strings.Join(parts, "/")] = true
	}

	var missing, stale []string
	for k := range registered {
		if !documented[k] {
			missing = append(missing, k)
		}
	}
	for k := range documented {
		if !registered[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	require.Empty(t, missing, "routes missing from openapi.json (run scripts/gen_openapi.py)")
	require.Empty(t, stale, "openapi.json documents routes that do not exist")
	require.Len(t, registered, 40)
}
