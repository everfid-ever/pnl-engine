package httpcompat

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"

	manifest "github.com/everfid-ever/pnl-engine/biz/adaptor/router"
)

func TestGeneratedRoutesMatchPublishedManifest(t *testing.T) {
	h := server.New(server.WithDisablePrintRoute(true))
	manifest.GeneratedRegister(h)
	// Health/stream/fallback are explicit fixed-protocol custom routes.
	want := map[string]bool{}
	for _, d := range manifest.Definitions() {
		if d.Action != "stream" && d.Action != "notFound" {
			want[d.Pattern] = true
		}
	}
	for _, route := range h.Routes() {
		key := route.Method + " " + route.Path
		if !want[key] {
			t.Errorf("unexpected generated route %s", key)
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Fatalf("published routes missing from IDL: %v", want)
	}
}
