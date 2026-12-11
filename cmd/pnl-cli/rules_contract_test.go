package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func TestV2ReplayDoesNotUseM1Calculator(t *testing.T) {
	var out, stderr bytes.Buffer
	err := run([]string{"replay", "--input", "../../testdata/g/input.json", "--rules", "../../testdata/rules/v2.json"}, &out, &stderr)
	if !errors.Is(err, pnl.ErrRulesNotImplemented) || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
}
