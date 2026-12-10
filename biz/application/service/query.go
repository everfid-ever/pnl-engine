package service

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

func uintString(v uint64) string { return strconv.FormatUint(v, 10) }
func parameters(req requestSource, names string) (url.Values, error) {
	v, err := url.ParseQuery(requestQuery(req))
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
func date(s, field string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.Year() < 1000 || t.Format(time.DateOnly) != s {
		return time.Time{}, invalid(field)
	}
	return t, nil
}
func dateQuery(v url.Values) (portfolio.Query, error) {
	q := portfolio.Query{}
	if s, ok := v["from_date"]; ok {
		t, err := date(s[0], "from_date")
		if err != nil {
			return q, err
		}
		q.From = &t
	}
	if s, ok := v["to_date"]; ok {
		t, err := date(s[0], "to_date")
		if err != nil {
			return q, err
		}
		q.To = &t
	}
	return q, nil
}
func cutoff(v url.Values) (*time.Time, error) {
	if s, ok := v["at"]; ok {
		t, err := parseTime(s[0], "at")
		return &t, err
	}
	return nil, nil
}
func filter(v url.Values, name string, pattern string) (string, error) {
	s, ok := v[name]
	if !ok {
		return "", nil
	}
	valid := false
	switch pattern {
	case "asset":
		valid = assetSyntax.MatchString(s[0])
	case "symbol":
		valid = symbolSyntax.MatchString(s[0])
	case "event":
		valid = eventSyntax.MatchString(s[0])
	}
	if !valid {
		return "", invalid(name)
	}
	return s[0], nil
}

func inputFailure(err error, kind string, events []pnl.Event) error {
	var e *errorx.Error
	if !errors.As(err, &e) || e.Code == "INTERNAL_ERROR" || e.Code == "UNAVAILABLE" || e.Code == "NOT_FOUND" {
		return err
	}
	field := "/" + kind
	for i, v := range events {
		if v.ID == e.EventID {
			field = fmt.Sprintf("/events/%d", i)
			break
		}
	}
	return &requestError{e.Code, e.Reason, field, e.EventID}
}
