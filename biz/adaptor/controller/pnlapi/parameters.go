package pnlapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
)

func uintString(v uint64) string { return strconv.FormatUint(v, 10) }

func parameters(r *http.Request, names string) (url.Values, error) {
	v, err := url.ParseQuery(r.URL.RawQuery)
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
	return v, nil
}

func date(s, field string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.Year() < 1000 || t.Format(time.DateOnly) != s {
		return time.Time{}, invalid(field)
	}
	return t, nil
}

func dateQuery(v url.Values) (dto.Query, error) {
	q := dto.Query{}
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
