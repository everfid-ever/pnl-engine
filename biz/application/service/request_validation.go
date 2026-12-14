package service

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

var assetSyntax = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)
var symbolSyntax = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}-[A-Z][A-Z0-9]{0,15}$`)
var timestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?Z$`)

func matchAsset(s string) bool  { return assetSyntax.MatchString(s) }
func matchSymbol(s string) bool { return symbolSyntax.MatchString(s) }

func invalid(field string) error {
	return errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, field, "")
}
func object(b []byte, allowed, required string, field string) (map[string]json.RawMessage, error) {
	m, err := jsonstrict.Object(b, strings.Fields(allowed), strings.Fields(required))
	if err != nil {
		return nil, invalid(field)
	}
	return m, nil
}
func stringField(m map[string]json.RawMessage, k, field string) (string, error) {
	var v string
	if len(m[k]) == 0 || json.Unmarshal(m[k], &v) != nil {
		return "", invalid(field + "/" + k)
	}
	return v, nil
}
func parseTime(s, field string) (time.Time, error) {
	if !timestamp.MatchString(s) {
		return time.Time{}, invalid(field)
	}
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || v.Year() < 1000 {
		return time.Time{}, invalid(field)
	}
	return v.UTC(), nil
}
func parameters(req requestSource, names string) (url.Values, error) {
	v, err := requestValues(req)
	if err != nil {
		return nil, invalid("query")
	}
	allowed := make(map[string]bool)
	for _, k := range strings.Fields(names) {
		allowed[k] = true
	}
	for k, values := range v {
		if !allowed[k] || len(values) != 1 {
			return nil, invalid("query")
		}
	}
	if allowed["account_id"] && v.Get("account_id") == "" {
		return nil, invalid("account_id")
	}
	return v, nil
}
func filter(v url.Values, name string, match func(string) bool) (string, error) {
	s, ok := v[name]
	if !ok {
		return "", nil
	}
	if !match(s[0]) {
		return "", invalid(name)
	}
	return s[0], nil
}
