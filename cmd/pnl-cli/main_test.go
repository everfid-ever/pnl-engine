package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndependentFixtures(t *testing.T) {
	root := filepath.Join("..", "..", "testdata")
	b, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Fixtures []struct {
			Input    string `json:"input"`
			Expected string `json:"expected"`
		} `json:"fixtures"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range manifest.Fixtures {
		t.Run(fixture.Input, func(t *testing.T) {
			var out, log bytes.Buffer
			err := run([]string{"replay", "--input", filepath.Join(root, fixture.Input), "--expect", filepath.Join(root, fixture.Expected), "--rules", filepath.Join("..", "..", "config", "rules.json")}, &out, &log)
			if err != nil {
				t.Fatal(err)
			}
			if !json.Valid(out.Bytes()) || !strings.Contains(log.String(), "verified expected fields") {
				t.Fatal("invalid CLI output")
			}
		})
	}
}

func TestInputAdapterRejectsAmbiguousJSON(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "g", "input.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		edit func(string) string
	}{
		{"duplicate field", func(s string) string { return strings.Replace(s, `"now":`, `"now":"2026-12-09T00:00:00Z","now":`, 1) }},
		{"unknown field", func(s string) string { return strings.Replace(s, `"now":`, `"surprise":true,"now":`, 1) }},
		{"nested duplicate", func(s string) string { return strings.Replace(s, `"price": "100"`, `"price":"100","price":"100"`, 1) }},
		{"numeric money", func(s string) string { return strings.Replace(s, `"quote_amount": "100"`, `"quote_amount": 100`, 1) }},
		{"null", func(s string) string { return strings.Replace(s, `"fee_amount": "1"`, `"fee_amount": null`, 1) }},
		{"sub microsecond", func(s string) string {
			return strings.Replace(s, "2026-12-08T10:00:00Z", "2026-12-08T10:00:00.0000000Z", 1)
		}},
		{"offset", func(s string) string {
			return strings.Replace(s, "2026-12-08T10:00:00Z", "2026-12-08T10:00:00+00:00", 1)
		}},
		{"missing fee", func(s string) string { return strings.Replace(s, `"fee_amount": "1"`, `"fee_category": "STANDARD"`, 1) }},
		{"revision overflow", func(s string) string { return strings.Replace(s, `"revision": 1`, `"revision": 4294967296`, 1) }},
		{"second value", func(s string) string { return s + "{}" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modified := tc.edit(string(b))
			if modified == string(b) {
				t.Fatal("test mutation did not match input")
			}
			if _, err := parseInput([]byte(modified)); err == nil {
				t.Fatal("accepted ambiguous input")
			}
		})
	}
}

func TestExpectedMismatchAndNullAreNotIgnored(t *testing.T) {
	dir := t.TempDir()
	expected := filepath.Join(dir, "expected.json")
	for _, body := range []string{`{"summary":{"pnl_usdt":"999"}}`, `{"summary":{"pnl_usdt":null}}`, `{"not_a_real_field":"9"}`, `{}`, `{"trades":[]}`} {
		if err := os.WriteFile(expected, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var out, log bytes.Buffer
		if err := run([]string{"replay", "--input", filepath.Join("..", "..", "testdata", "g", "input.json"), "--expect", expected}, &out, &log); err == nil {
			t.Fatalf("accepted wrong expected %s", body)
		}
		if out.Len() != 0 {
			t.Fatal("wrote successful-looking output before verification")
		}
	}
}
