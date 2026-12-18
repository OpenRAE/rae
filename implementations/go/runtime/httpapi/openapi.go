package httpapi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

// openAPI is the reference application's description, captured from app.openapi()
// at 98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429. It contains no runtime values.
// Compatibility tests compare it with the independently recorded description.
//
//go:embed openapi.json
var openAPI []byte

var describedRoutes = sync.OnceValues(func() (map[string]bool, error) { //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.
	var description struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(openAPI, &description); err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for path, methods := range description.Paths {
		for method := range methods {
			if strings.HasPrefix(method, "x-") || method == "parameters" || method == "summary" || method == "description" {
				continue
			}
			keys[strings.ToUpper(method)+" "+path] = true
		}
	}
	return keys, nil
})

func validateRouteDescription(routes []route) error {
	described, err := describedRoutes()
	if err != nil || len(described) != len(routes) {
		return invalidConfig()
	}
	seen := map[string]bool{}
	for _, route := range routes {
		key := route.method + " " + route.path
		if seen[key] || !described[key] {
			return invalidConfig()
		}
		seen[key] = true
	}
	return nil
}

func (s *handlerState) serveOpenAPI(w http.ResponseWriter) {
	raw := openAPI
	if s.version != "0.0.0+unknown" {
		version, err := json.Marshal(s.version)
		if err != nil {
			writeError(w, 500, internalErrorDetail)
			return
		}
		raw = bytes.Replace(openAPI, []byte(`"version": "0.0.0+unknown"`), append([]byte(`"version": `), version...), 1)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
