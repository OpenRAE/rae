package httpapi

import "testing"

func TestRouteDescriptionRejectsMissingExtraAndDuplicateRoutes(t *testing.T) {
	routes := buildRoutes()
	if err := validateRouteDescription(routes); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]route{
		routes[1:],
		append(append([]route{}, routes...), routes[0]),
		append(append([]route{}, routes...), route{path: "/unpublished", method: "POST"}),
	} {
		if err := validateRouteDescription(bad); err == nil {
			t.Fatal("route table diverged from its published description")
		}
	}
}
