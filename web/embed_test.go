package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicShellIsExactAndHasNoRuntimeCredentials(t *testing.T) {
	for _, path := range []string{"/", "/styles.css", "/app.mjs", "/model.mjs", "/icon.svg"} {
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		if !Serve(w, r) || w.Code != 200 || w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(path, w.Code)
		}
		if strings.Contains(w.Body.String(), "PNL_OPERATOR_TOKEN=") || strings.Contains(w.Body.String(), "localStorage") || strings.Contains(w.Body.String(), "sessionStorage") {
			t.Fatal("credential storage/config entered static shell")
		}
	}
	for _, path := range []string{"/.env", "/model.test.mjs", "/testdata/csv/g-events.csv", "/unknown"} {
		if Serve(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil)) {
			t.Fatal("served an unlisted path", path)
		}
	}
}
