package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func TestV2RebuildIsBlockedBeforeCredentials(t *testing.T) {
	var out, stderr bytes.Buffer
	err := run(context.Background(), []string{"rebuild", "--account", "demo", "--rules", "../../testdata/rules/v2.json"}, &out, &stderr, func(string) string { t.Fatal("read credentials for unavailable v2 calculator"); return "" })
	if !errors.Is(err, pnl.ErrRulesNotImplemented) || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
}
