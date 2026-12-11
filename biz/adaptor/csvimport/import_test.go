package csvimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const token = "csv-test-token-0123456789-abcdef-0123"

func eventsCSV(n int) string {
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	_ = w.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"})
	for i := 0; i < n; i++ {
		_ = w.Write([]string{fmt.Sprintf("flow-%03d", i), "1", "TRANSFER_IN", "2026-12-08T10:00:00Z", fmt.Sprint(i + 1), `{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}`})
	}
	w.Flush()
	return buffer.String()
}
func options(url string) Options { return Options{"events", "demo", url, token, time.Second} }
func success(w http.ResponseWriter, n int, version int) {
	fmt.Fprintf(w, `{"data":{"added":%d,"duplicates":0},"meta":{"data_version":"%d","rules_version":"test"}}`, n, version)
}

func TestBatchPrefixServerRowAndPhysicalMultiline(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/event/import" || r.URL.RawQuery != "" {
			t.Errorf("wrong import target: %s %s", r.Method, r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing auth")
		}
		var body struct {
			AccountID string            `json:"account_id"`
			Events    []json.RawMessage `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.AccountID != "demo" {
			t.Error("account_id missing from POST body")
		}
		if calls == 1 {
			if len(body.Events) != 500 {
				t.Error(len(body.Events))
			}
			success(w, 500, 1)
			return
		}
		w.WriteHeader(422)
		fmt.Fprint(w, `{"error":{"code":"VALIDATION_FAILED","details":{"reason":"INSUFFICIENT_BALANCE","field":"/events/0"}},"request_id":"req-0123456789abcdef0123456789abcdef"}`)
	}))
	defer server.Close()
	text := eventsCSV(501)
	result, err := Import(context.Background(), strings.NewReader(text), options(server.URL), nil)
	var failure *ImportError
	if !errors.As(err, &failure) || failure.Line != 502 || failure.Committed != 500 || result.Records != 500 || calls != 2 {
		t.Fatal(result, err, calls)
	}
	// BOM and blank lines retain physical positions; a quoted payload spans lines.
	calls = 1
	input := "\xef\xbb\xbf" + "event_id,revision,type,occurred_at,sequence,payload\n\n" + "multi,1,TRANSFER_IN,2026-12-08T10:00:00Z,1,\"{\n\"\"asset\"\":\"\"USDT\"\"}\"\n"
	_, err = Import(context.Background(), strings.NewReader(input), options(server.URL), nil)
	if !errors.As(err, &failure) || failure.Line != 3 {
		t.Fatal("multiline start", err)
	}
}
func TestRevisionBoundaryAndPriceDefault(t *testing.T) {
	counts := []int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string][]map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rows := body["events"]
		if rows == nil {
			rows = body["prices"]
			if rows[0]["voided"] != nil {
				t.Error("blank voided became explicit invalid value")
			}
		}
		counts = append(counts, len(rows))
		success(w, len(rows), len(counts))
	}))
	defer server.Close()
	input := eventsCSV(1)
	input += strings.Replace(strings.Split(eventsCSV(1), "\n")[1], ",1,TRANSFER_IN,", ",2,TRANSFER_IN,", 1) + "\n"
	result, err := Import(context.Background(), strings.NewReader(input), options(server.URL), nil)
	if err != nil || result.Batches != 2 || len(counts) != 2 {
		t.Fatal(result, err, counts)
	}
	o := options(server.URL)
	o.Kind = "prices"
	_, err = Import(context.Background(), strings.NewReader("price_usdt,asset,observed_at,voided,revision\n100,BTC,2026-12-08T10:00:00Z,,1\n"), o, nil)
	if err != nil {
		t.Fatal(err)
	}
}
func TestLocalFailureDiscardsPendingBatchAndNoSecrets(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; success(w, 1, 1) }))
	defer server.Close()
	for _, input := range []string{
		"event_id,event_id,type,occurred_at,sequence,payload\n",
		eventsCSV(1) + "bad,not-integer,VOID,,,\n",
		eventsCSV(1) + "bad,2,VOID,,,\xef\xbb\xbf\n",
		eventsCSV(1) + "\"unclosed\n",
	} {
		if _, err := Import(context.Background(), strings.NewReader(input), options(server.URL), nil); err == nil {
			t.Fatal("invalid CSV accepted")
		}
	}
	if calls != 0 {
		t.Fatal("pending prefix submitted after local failure", calls)
	}
	o := options(server.URL + "?token=" + token)
	if _, err := Import(context.Background(), strings.NewReader(eventsCSV(1)), o, nil); err == nil || strings.Contains(err.Error(), token) {
		t.Fatal("unsafe origin accepted or leaked")
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, server.URL, 307) }))
	defer redirect.Close()
	_, err := Import(context.Background(), strings.NewReader(eventsCSV(1)), options(redirect.URL), nil)
	if err == nil || calls != 0 {
		t.Fatal("followed authenticated redirect")
	}
}
func TestBodySplitsAndCancellation(t *testing.T) {
	counts := []int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []json.RawMessage `json:"events"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		counts = append(counts, len(body.Events))
		success(w, len(body.Events), len(counts))
	}))
	defer server.Close()
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	_ = w.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"})
	for i := range 3 {
		_ = w.Write([]string{fmt.Sprint("x", i), "1", "TRANSFER_IN", "2026-12-08T10:00:00Z", "1", `{"padding":"` + strings.Repeat("x", 900000) + `"}`})
	}
	w.Flush()
	result, err := Import(context.Background(), &buffer, options(server.URL), nil)
	if err != nil || result.Batches != 2 || counts[0] != 2 || counts[1] != 1 {
		t.Fatal(result, err, counts)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Import(ctx, strings.NewReader(eventsCSV(1)), options(server.URL), nil); err == nil {
		t.Fatal("cancelled import succeeded")
	}
}

func TestMalformedHeaderUsesActualPhysicalStart(t *testing.T) {
	_, err := Import(context.Background(), strings.NewReader("\n\n\"unclosed header"), options("http://127.0.0.1:1"), nil)
	var failure *ImportError
	if !errors.As(err, &failure) || failure.Line != 3 {
		t.Fatal(err)
	}
}

func TestUncertainHTTPOutcomeKeepsOriginalIdentities(t *testing.T) {
	for _, status := range []int{200, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.WriteHeader(status)
				fmt.Fprint(w, "upstream response "+token)
			}))
			defer server.Close()
			result, err := Import(context.Background(), strings.NewReader(eventsCSV(1)), options(server.URL), nil)
			var failure *ImportError
			if !errors.As(err, &failure) || !failure.Unknown || result.Records != 0 || calls != 1 {
				t.Fatal(result, err, calls)
			}
			if strings.Contains(err.Error(), token) || !strings.Contains(err.Error(), "retry with original identities") {
				t.Fatal("unsafe retry guidance", err)
			}
		})
	}
}

// Two records fit the old envelope exactly; the public account_id must cause a split.
func TestAccountEnvelopeCountsTowardBodyLimit(t *testing.T) {
	account := strings.Repeat("a", 64)
	wire := `{"event_id":"edge-0","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-08T10:00:00Z","sequence":"1","payload":{"padding":""}}`
	padding := (maxBodyBytes-len(`{"events":[]}`)-1)/2 - len(wire)
	var input bytes.Buffer
	writer := csv.NewWriter(&input)
	_ = writer.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"})
	for i := 0; i < 2; i++ {
		_ = writer.Write([]string{fmt.Sprint("edge-", i), "1", "TRANSFER_IN", "2026-12-08T10:00:00Z", "1", `{"padding":"` + strings.Repeat("x", padding) + `"}`})
	}
	writer.Flush()
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if len(raw) > maxBodyBytes {
			t.Errorf("account envelope exceeded limit: %d", len(raw))
		}
		var body struct {
			AccountID string            `json:"account_id"`
			Events    []json.RawMessage `json:"events"`
		}
		if json.Unmarshal(raw, &body) != nil || body.AccountID != account || len(body.Events) != 1 {
			t.Error("wrong account carrier or batch size")
		}
		if r.URL.Path != "/event/import" || r.URL.RawQuery != "" {
			t.Error("wrong import URL")
		}
		success(w, len(body.Events), calls)
	}))
	defer server.Close()
	o := options(server.URL)
	o.Account = account
	result, err := Import(context.Background(), &input, o, nil)
	if err != nil || result.Records != 2 || result.Batches != 2 || calls != 2 {
		t.Fatal(result, err, calls)
	}
}

func TestOptionalPublishedRulesIdentity(t *testing.T) {
	for _, c := range []struct {
		name, digest, policy string
		ok                   bool
	}{
		{"legacy", "", "", true},
		{"v2", strings.Repeat("a", 64), "FIXED_WEIGHT_V1", true},
		{"missing_digest", "", "FIXED_WEIGHT_V1", false},
		{"missing_policy", strings.Repeat("a", 64), "", false},
		{"upper_digest", strings.Repeat("A", 64), "FIXED_WEIGHT_V1", false},
		{"unknown_policy", strings.Repeat("a", 64), "OTHER", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]int{"added": 1, "duplicates": 0}, "meta": map[string]string{"data_version": "1", "rules_version": "test", "rules_digest": c.digest, "allocation_policy": c.policy}})
			}))
			defer server.Close()
			var progress bytes.Buffer
			result, err := Import(context.Background(), strings.NewReader(eventsCSV(1)), options(server.URL), &progress)
			if c.ok {
				if err != nil || result.RulesDigest != c.digest || result.AllocationPolicy != c.policy {
					t.Fatal(result, err)
				}
				if c.digest == "" {
					b, err := json.Marshal(result)
					if err != nil || strings.Contains(string(b), "rules_digest") || strings.Contains(progress.String(), "allocation_policy") {
						t.Fatal("legacy CSV fields changed")
					}
				}
			} else {
				var failure *ImportError
				if !errors.As(err, &failure) || !failure.Unknown || result.Records != 0 {
					t.Fatal("invalid committed response identity accepted", result, err)
				}
			}
		})
	}
}
