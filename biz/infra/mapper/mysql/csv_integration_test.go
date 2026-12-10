//go:build integration

package mysql

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	httpapi "github.com/everfid-ever/pnl-engine/biz/adaptor/controller/pnlapi"
	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	application "github.com/everfid-ever/pnl-engine/biz/application/service"
)

func csvOptions(server, account, kind string) csvimport.Options {
	return csvimport.Options{Kind: kind, Account: account, URL: server, Token: httpToken, Timeout: 30 * time.Second}
}
func TestCSVRealHTTPRetryCorrectionAndBatchFailure(t *testing.T) {
	d := newDatabase(t, true)
	api, err := httpapi.New(application.New(app(t, d.s)), httpToken, nil)
	must(t, err)
	server := httptest.NewServer(api)
	defer server.Close()
	httpCall(t, server, "POST", "/api/v1/accounts", `{"account_id":"demo","name":"CSV G"}`, 201)
	for _, part := range []struct{ file, kind string }{{"g-prices.csv", "prices"}, {"g-events.csv", "events"}, {"g-events.csv", "events"}, {"g-correction.csv", "events"}} {
		f, err := os.Open("../../../../testdata/csv/" + part.file)
		must(t, err)
		_, err = csvimport.Import(ctx, f, csvOptions(server.URL, "demo", part.kind), nil)
		f.Close()
		must(t, err)
	}
	result := httpCall(t, server, "GET", "/api/v1/accounts/demo/summary", "", 200)
	if httpField(result, "data.pnl_usdt") != "14" || httpField(result, "meta.data_version") != "3" {
		t.Fatal(result)
	}
	f, err := os.Open("../../../../testdata/csv/g-events.csv")
	must(t, err)
	repeat, err := csvimport.Import(ctx, f, csvOptions(server.URL, "demo", "events"), nil)
	f.Close()
	must(t, err)
	if repeat.Duplicates != 2 || repeat.Version != "3" {
		t.Fatal(repeat)
	}
	httpCall(t, server, "POST", "/api/v1/accounts", `{"account_id":"batch","name":"CSV batch"}`, 201)
	makeCSV := func(repaired bool) string {
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		_ = w.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"})
		for i := 0; i < 501; i++ {
			kind, q := "TRANSFER_IN", "1"
			if i == 500 {
				kind, q = "TRANSFER_OUT", "999"
				if repaired {
					q = "1"
				}
			}
			payload := fmt.Sprintf(`{"asset":"USDT","quantity":"%s","basis_mode":"PROVIDED","total_cost_usdt":"%s"}`, q, q)
			_ = w.Write([]string{fmt.Sprintf("flow-%04d", i), "1", kind, "2026-12-08T10:00:00Z", fmt.Sprint(i + 1), payload})
		}
		w.Flush()
		return b.String()
	}
	imported, err := csvimport.Import(ctx, strings.NewReader(makeCSV(false)), csvOptions(server.URL, "batch", "events"), nil)
	var failure *csvimport.ImportError
	if !errors.As(err, &failure) || failure.Line != 502 || failure.Committed != 500 || imported.Records != 500 {
		t.Fatal(imported, err)
	}
	snap, err := d.s.Snapshot(ctx, "batch")
	must(t, err)
	if snap.Account.DataVersion != 1 || len(snap.Events) != 500 {
		t.Fatal("bad second batch altered prefix")
	}
	imported, err = csvimport.Import(ctx, strings.NewReader(makeCSV(true)), csvOptions(server.URL, "batch", "events"), nil)
	must(t, err)
	if imported.Added != 1 || imported.Duplicates != 500 || imported.Version != "2" {
		t.Fatal(imported)
	}
}

func TestCSVMultilineBOMPhysicalErrorAndAtomicity(t *testing.T) {
	d := newDatabase(t, true)
	api, err := httpapi.New(application.New(app(t, d.s)), httpToken, nil)
	must(t, err)
	server := httptest.NewServer(api)
	defer server.Close()
	httpCall(t, server, "POST", "/api/v1/accounts", `{"account_id":"multi","name":"multi"}`, 201)
	var b bytes.Buffer
	b.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"})
	w.Flush()
	b.WriteString("\n")
	payload, err := json.MarshalIndent(map[string]string{"asset": "USDT", "quantity": "1", "basis_mode": "PROVIDED", "total_cost_usdt": "1"}, "", "  ")
	must(t, err)
	_ = w.Write([]string{"in", "1", "TRANSFER_IN", "2026-12-08T10:00:00Z", "1", string(payload)})
	_ = w.Write([]string{"out", "1", "TRANSFER_OUT", "2026-12-08T10:00:00Z", "2", `{"asset":"USDT","quantity":"2","basis_mode":"PROVIDED","total_cost_usdt":"2"}`})
	w.Flush()
	_, err = csvimport.Import(ctx, &b, csvOptions(server.URL, "multi", "events"), nil)
	var failure *csvimport.ImportError
	expected := 3 + strings.Count(string(payload), "\n") + 1
	if !errors.As(err, &failure) || failure.Line != expected || failure.First != 3 {
		t.Fatalf("want start %d, got %v", expected, err)
	}
	snap, err := d.s.Snapshot(ctx, "multi")
	must(t, err)
	if snap.Account.DataVersion != 0 || len(snap.Events) != 0 {
		t.Fatal("partial multiline batch committed")
	}
}
