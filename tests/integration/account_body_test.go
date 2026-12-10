//go:build integration

package integration

import (
	"encoding/json"
	"strings"
)

func accountBody(account, body string) string {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") {
		return body
	}
	id, _ := json.Marshal(account)
	suffix := trimmed[1:]
	if strings.TrimSpace(suffix) == "}" {
		return `{"account_id":` + string(id) + `}`
	}
	return `{"account_id":` + string(id) + `,` + suffix
}
