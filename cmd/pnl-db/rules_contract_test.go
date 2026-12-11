package main

import (
	"bytes"
	"context"
	"testing"
)

func TestV2RebuildRequiresExplicitDatabase(t *testing.T) {
	var out, stderr bytes.Buffer
	err := run(context.Background(), []string{"rebuild", "--account", "demo", "--rules", "../../testdata/rules/v2.json"}, &out, &stderr, func(string) string { return "" })
	if err == nil || err.Error() != "PNL_MYSQL_DSN is required" || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
}
