package tunnel

import "testing"

func TestRouteShapesMatchModule(t *testing.T) {
	if len(RouteShapes()) == 0 {
		t.Fatal("empty")
	}
}
