package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigurationAndNoCredentialDisclosure(t *testing.T) {
	env := map[string]string{"PNL_MYSQL_DSN": "user:private-dsn-password@tcp(localhost:3306)/pnl", "PNL_OPERATOR_TOKEN": "private-operator-token-0123456789abcdef", "PNL_RULES_FILE": "../../config/rules.json"}
	get := func(k string) string { return env[k] }
	c, err := loadConfig(get)
	if err != nil {
		t.Fatal(err)
	}
	if c.Address != "127.0.0.1:8080" || c.Rules.Version != "zeng-pnl-v1" {
		t.Fatal("unexpected default config")
	}
	for _, test := range []struct{ key, value string }{{"PNL_ADDR", "bad-address"}, {"PNL_MYSQL_DSN", ""}, {"PNL_OPERATOR_TOKEN", "short"}, {"PNL_REQUEST_TIMEOUT", "0s"}, {"PNL_SHUTDOWN_TIMEOUT", "6m"}, {"PNL_RULES_FILE", "does-not-exist"}} {
		old := env[test.key]
		env[test.key] = test.value
		_, err := loadConfig(get)
		env[test.key] = old
		if err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal(test.key, err)
		}
	}
}
func TestRulesFileStrictAndBounded(t *testing.T) {
	env := map[string]string{"PNL_MYSQL_DSN": "test-db", "PNL_OPERATOR_TOKEN": "test-operator-token-0123456789abcdef"}
	p := filepath.Join(t.TempDir(), "rules.json")
	env["PNL_RULES_FILE"] = p
	for _, b := range []string{`{"rules_version":"a","rules_version":"b"}`, `null`, `{} {}`, strings.Repeat(" ", (1<<20)+1), `{"unknown":1}`} {
		if err := os.WriteFile(p, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadConfig(func(k string) string { return env[k] }); err == nil {
			t.Fatal("bad rules accepted")
		}
	}
}
