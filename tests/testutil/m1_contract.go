package testutil

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	routes "github.com/everfid-ever/pnl-engine/biz/adaptor/router"
)

// M1Fixture keeps dependency fault injection in test code only.
type M1Fixture struct {
	Handler         http.Handler
	MakeUnavailable func() error
	MakeWriteFail   func() error
}
type contractRequest struct {
	Method   string          `json:"method"`
	Path     string          `json:"path"`
	Query    url.Values      `json:"query"`
	Headers  http.Header     `json:"headers"`
	Body     json.RawMessage `json:"body"`
	BodyText string          `json:"body_text,omitempty"`
}
type contractResponse struct {
	Status  int             `json:"status"`
	Headers http.Header     `json:"headers"`
	Body    json.RawMessage `json:"body"`
}
type contractStep struct {
	Request  contractRequest  `json:"request"`
	Response contractResponse `json:"response"`
}
type contractCase struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Setup       string            `json:"setup"`
	Request     contractRequest   `json:"request"`
	Response    contractResponse  `json:"response"`
	SQLResponse *contractResponse `json:"response_mysql,omitempty"`
	Review      string            `json:"review"`
	Checks      []contractStep    `json:"checks,omitempty"`
	Fault       string            `json:"fault,omitempty"`
}
type contractOperation struct {
	ID     string         `json:"api_id"`
	Stage  string         `json:"stage"`
	Method string         `json:"method"`
	Path   string         `json:"path"`
	Cases  []contractCase `json:"cases"`
}
type contractResult struct {
	API         string `json:"api_id"`
	Case        string `json:"case"`
	Stage       string `json:"stage"`
	Status      int    `json:"status"`
	RequestSHA  string `json:"request_sha256"`
	ExpectedSHA string `json:"expected_response_sha256"`
	ActualSHA   string `json:"actual_response_sha256"`
	Checks      int    `json:"postcondition_requests"`
}

func loadContract(t *testing.T, path string, target any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(target); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if d.Decode(new(any)) != io.EOF {
		t.Fatalf("%s: trailing JSON", path)
	}
}
func contractValue(t *testing.T, b []byte) any {
	t.Helper()
	var value any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		t.Fatalf("invalid JSON: %v: %s", err, b)
	}
	if d.Decode(new(any)) != io.EOF {
		t.Fatal("multiple response JSON values")
	}
	return value
}
func contractHash(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// RunM1APIContracts replays checked-in requests against real TCP HTTP and compares
// every response JSON field. It never captures or rewrites expected fixtures.
func RunM1APIContracts(t *testing.T, dir, token, backend string, fixture func(*testing.T) M1Fixture) {
	t.Helper()
	var setup struct {
		Clock  string                    `json:"clock"`
		Setups map[string][]contractStep `json:"setups"`
	}
	loadContract(t, filepath.Join(dir, "setups.json"), &setup)
	if _, err := time.Parse(time.RFC3339, setup.Clock); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "api-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"GET /healthz": true, "GET /readyz": true}
	for _, d := range routes.Definitions() {
		if d.Action != "stream" && d.Action != "notFound" {
			want[d.Pattern] = true
		}
	}
	results := []contractResult{}
	seenID := map[string]bool{}
	for _, path := range files {
		var op contractOperation
		loadContract(t, path, &op)
		if seenID[op.ID] {
			t.Fatalf("duplicate operation %s", op.ID)
		}
		seenID[op.ID] = true
		key := op.Method + " " + op.Path
		if op.Stage == "M1" {
			if !want[key] {
				t.Fatalf("unknown/duplicate M1 operation %s", key)
			}
			delete(want, key)
			success, failure := false, false
			for _, c := range op.Cases {
				success = success || c.Response.Status < 300
				failure = failure || c.Response.Status >= 400
			}
			if !success || !failure {
				t.Fatalf("%s needs success and failure cases", op.ID)
			}
		} else if op.ID != "API-15" || op.Stage != "M3_PLACEHOLDER" || key != "GET /notification/stream" {
			t.Fatalf("unexpected stage %s", op.ID)
		}
		seenCase := map[string]bool{}
		for _, c := range op.Cases {
			if c.SQLResponse != nil && backend == "MySQL+TCP" {
				c.Response = *c.SQLResponse
			}
			if c.ID == "" || c.Title == "" || c.Review == "" || seenCase[c.ID] {
				t.Fatalf("invalid/duplicate case in %s", op.ID)
			}
			seenCase[c.ID] = true
			if c.Request.Method != op.Method || c.Request.Path != op.Path {
				t.Fatalf("case %s route differs from operation", c.ID)
			}
			steps, ok := setup.Setups[c.Setup]
			if !ok {
				t.Fatalf("unknown setup %s", c.Setup)
			}
			t.Run(op.ID+"/"+c.ID, func(t *testing.T) {
				f := fixture(t)
				server := httptest.NewServer(f.Handler)
				t.Cleanup(server.Close)
				client := server.Client()
				client.Timeout = 10 * time.Second
				client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
				for i, s := range steps {
					t.Run(fmt.Sprintf("setup_%02d", i+1), func(t *testing.T) { checkContract(t, client, server.URL, token, s) })
				}
				if t.Failed() {
					return
				}
				switch c.Fault {
				case "":
				case "storage_unready":
					if f.MakeUnavailable == nil {
						t.Fatal("fixture has no dependency fault")
					}
					if err := f.MakeUnavailable(); err != nil {
						t.Fatal(err)
					}
				case "write_failure":
					if f.MakeWriteFail == nil {
						t.Fatal("fixture has no write failure")
					}
					if err := f.MakeWriteFail(); err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatalf("unknown fault %s", c.Fault)
				}
				actual := checkContract(t, client, server.URL, token, contractStep{c.Request, c.Response})
				for i, s := range c.Checks {
					t.Run(fmt.Sprintf("postcondition_%02d", i+1), func(t *testing.T) { checkContract(t, client, server.URL, token, s) })
				}
				if !t.Failed() {
					results = append(results, contractResult{op.ID, c.ID, op.Stage, c.Response.Status, contractHash(c.Request), contractHash(contractValue(t, c.Response.Body)), contractHash(actual), len(c.Checks)})
				}
			})
		}
	}
	if len(want) > 0 {
		t.Fatalf("M1 operations missing cases: %v", want)
	}
	if report := os.Getenv("PNL_M1_API_REPORT"); report != "" && !t.Failed() {
		b, err := json.MarshalIndent(struct {
			Backend       string           `json:"backend"`
			Clock         string           `json:"fixture_clock"`
			M1Operations  int              `json:"m1_operations"`
			Normalization string           `json:"normalization"`
			Cases         []contractResult `json:"cases"`
		}{backend, setup.Clock, 14, "Only validated service-generated request_id is replaced with <request_id>; transport Date/Content-Length are not JSON protocol fields.", results}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(report, append(b, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

var contractRequestID = regexp.MustCompile(`^req-[0-9a-f]{32}$`)

func checkContract(t *testing.T, client *http.Client, origin, token string, step contractStep) any {
	t.Helper()
	var body io.Reader
	if step.Request.BodyText != "" {
		body = strings.NewReader(step.Request.BodyText)
	} else if len(step.Request.Body) > 0 && string(step.Request.Body) != "null" {
		body = bytes.NewReader(step.Request.Body)
	}
	target := origin + step.Request.Path
	if query := step.Request.Query.Encode(); query != "" {
		target += "?" + query
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, step.Request.Method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	for k, values := range step.Request.Headers {
		for _, v := range values {
			request.Header.Add(k, strings.ReplaceAll(v, "<operator-token>", token))
		}
	}
	result, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(result.Body, 4<<20))
	if err != nil {
		t.Fatal(err)
	}
	if result.StatusCode != step.Response.Status {
		t.Fatalf("%s %s status=%d want=%d body=%s", request.Method, step.Request.Path, result.StatusCode, step.Response.Status, raw)
	}
	id := result.Header.Get("X-Request-ID")
	if !contractRequestID.MatchString(id) {
		t.Fatalf("invalid request ID %q", id)
	}
	for k, want := range step.Response.Headers {
		got := result.Header.Values(k)
		if strings.EqualFold(k, "X-Request-ID") {
			got = []string{"<request_id>"}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("header %s got=%v want=%v", k, got, want)
		}
	}
	actual := contractValue(t, raw)
	object, ok := actual.(map[string]any)
	if !ok {
		t.Fatal("response root must be object")
	}
	if m, ok := object["meta"].(map[string]any); ok {
		if m["request_id"] != id {
			t.Fatal("meta.request_id differs from header")
		}
		m["request_id"] = "<request_id>"
	} else if _, ok := object["error"]; ok {
		if object["request_id"] != id {
			t.Fatal("error request_id differs from header")
		}
		object["request_id"] = "<request_id>"
	}
	want := contractValue(t, step.Response.Body)
	if !reflect.DeepEqual(actual, want) {
		a, _ := json.MarshalIndent(actual, "", "  ")
		w, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("%s %s complete response differs\nactual=%s\nexpected=%s", request.Method, step.Request.Path, a, w)
	}
	return actual
}
