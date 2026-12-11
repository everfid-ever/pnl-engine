package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestInvalidMaintenanceArgumentsDoNotReadSecrets(t *testing.T) {
	for _, args := range [][]string{nil, {"drop"}, {"migrate", "--account", "a"}, {"rebuild"}, {"verify-recovery"}, {"verify-recovery", "--account", "a", "--rules", "missing-file"}, {"migrate", "extra"}, {"migrate", "--timeout", "0s"}} {
		var out, stderr bytes.Buffer
		err := run(context.Background(), args, &out, &stderr, func(string) string { t.Fatal("read credentials before validating arguments"); return "" })
		if err == nil || out.Len() != 0 {
			t.Fatal(args, err, out.String())
		}
	}
}
func TestMalformedDSNIsNeverPrinted(t *testing.T) {
	secret := "sensitive-password-do-not-print"
	var out, stderr bytes.Buffer
	err := run(context.Background(), []string{"migrate"}, &out, &stderr, func(string) string { return "user:" + secret + "@broken" })
	if err == nil || strings.Contains(err.Error()+stderr.String()+out.String(), secret) {
		t.Fatal("configuration error disclosed credentials")
	}
}
