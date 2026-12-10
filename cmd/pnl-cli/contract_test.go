package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// Expectations are complete reports captured before the architecture migration.
func TestFrozenCLIReports(t *testing.T) {
	b, err := os.ReadFile("../../testdata/contract/cli-v0.3.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]any
	if err := json.Unmarshal(b, &golden); err != nil {
		t.Fatal(err)
	}
	for fixture, want := range golden {
		t.Run(fixture, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := run([]string{"replay", "--input", "../../testdata/" + fixture}, &stdout, &stderr); err != nil {
				t.Fatal(err, stderr.String())
			}
			var got any
			if json.Unmarshal(stdout.Bytes(), &got) != nil || !reflect.DeepEqual(want, got) {
				t.Fatalf("full CLI report differs from frozen baseline: %s", stdout.String())
			}
		})
	}
}
