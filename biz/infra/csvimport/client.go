package csvimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type client struct {
	http     *http.Client
	options  Options
	endpoint string
}

// ValidateURL 只接受纯 HTTP(S) origin：不允许凭据、查询串、路径或片段，
// 防止操作员把令牌或任意路径意外发送到非预期目标。
func ValidateURL(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.RawPath != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", errors.New("--url must be an HTTP(S) origin without credentials, query or path")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// newClient 校验记录类型、账户、目标地址、操作员令牌和超时；
// 禁用重定向，避免认证头被转发到其他主机。
func newClient(o Options) (*client, error) {
	if o.Kind != "events" && o.Kind != "prices" {
		return nil, errors.New("--kind must be events or prices")
	}
	if !accountID.MatchString(o.Account) {
		return nil, errors.New("invalid --account")
	}
	base, err := ValidateURL(o.URL)
	if err != nil {
		return nil, err
	}
	if len(o.Token) < 32 || len(o.Token) > 256 || strings.ContainsAny(o.Token, " \t\r\n") {
		return nil, errors.New("PNL_OPERATOR_TOKEN is required (32–256 characters)")
	}
	if o.Timeout <= 0 || o.Timeout > 5*time.Minute {
		return nil, errors.New("timeout must be positive and <=5m")
	}
	return &client{&http.Client{Timeout: o.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, o, base + map[string]string{"events": "/event/import", "prices": "/valuation_price/import"}[o.Kind]}, nil
}

var ruleIdentity = regexp.MustCompile(`^[a-f0-9]{64}$`)
var classification = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
var requestIdentity = regexp.MustCompile(`^req-[a-f0-9]{32}$`)

// body 生成与 HTTP 接口一致的批量请求体；JSON 原始载荷不重新解释。
func (c *client) body(values []json.RawMessage) ([]byte, error) {
	return json.Marshal(map[string]any{"account_id": c.options.Account, c.options.Kind: values})
}

// send 提交一个批次并严格解析写入响应。
// 成功响应必须满足 added+duplicates=本批行数并携带数据/规则版本；
// 网络中断、5xx 和不可解析响应会标记为 Unknown，表示服务端可能已提交。
func (c *client) send(ctx context.Context, rows []record) (Summary, error) {
	values := make([]json.RawMessage, len(rows))
	for i, r := range rows {
		values[i] = r.JSON
	}
	b, _ := c.body(values)
	e := &ImportError{First: rows[0].Line, Last: rows[len(rows)-1].Line, Code: "HTTP_ERROR", Reason: "INVALID_RESPONSE"}
	request, err := http.NewRequestWithContext(ctx, "POST", c.endpoint, bytes.NewReader(b))
	if err != nil {
		return Summary{}, e
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+c.options.Token)
	response, err := c.http.Do(request)
	if err != nil {
		e.Reason = "REQUEST_FAILED"
		e.Unknown = true
		return Summary{}, e
	}
	defer response.Body.Close()
	// 响应体最多读取 1MiB；超出视为异常响应，不能证明服务端结果的完整性。
	raw, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		e.Unknown = true
		return Summary{}, e
	}
	var body struct {
		Data struct {
			Added      *int `json:"added"`
			Duplicates *int `json:"duplicates"`
		} `json:"data"`
		Meta struct {
			Version          string `json:"data_version"`
			Rules            string `json:"rules_version"`
			RulesDigest      string `json:"rules_digest"`
			AllocationPolicy string `json:"allocation_policy"`
		} `json:"meta"`
		Error struct {
			Code    string `json:"code"`
			Details struct {
				Reason  string `json:"reason"`
				Field   string `json:"field"`
				EventID string `json:"event_id"`
			} `json:"details"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	if json.Unmarshal(raw, &body) != nil {
		e.Unknown = response.StatusCode >= 500 || (response.StatusCode >= 200 && response.StatusCode < 300)
		return Summary{}, e
	}
	if response.StatusCode != 200 {
		if classification.MatchString(body.Error.Code) {
			e.Code = body.Error.Code
		}
		if classification.MatchString(body.Error.Details.Reason) {
			e.Reason = body.Error.Details.Reason
		}
		if requestIdentity.MatchString(body.RequestID) {
			e.RequestID = body.RequestID
		}
		// 错误字段通常形如 /events/3 或 /prices/3；优先映射回物理行号，
		// 其次按 event_id 查找，方便定位 CSV 中的具体记录。
		parts := strings.Split(body.Error.Details.Field, "/")
		if len(parts) >= 3 && parts[1] == c.options.Kind {
			if i, err := strconv.Atoi(parts[2]); err == nil && i >= 0 && i < len(rows) {
				e.Line = rows[i].Line
			}
		}
		if e.Line == 0 && c.options.Kind == "events" {
			for _, r := range rows {
				if r.ID == body.Error.Details.EventID {
					e.Line = r.Line
					break
				}
			}
		}
		// 服务端可能已经提交事务，只是响应丢失后返回了 5xx；此时不能判定导入失败。
		e.Unknown = response.StatusCode >= 500
		return Summary{}, e
	}
	// 成功响应必须自洽：新增+重复恰好覆盖本批行数，且版本/规则可识别；
	// 否则无法确认整批均已提交，按 Unknown 处理。
	_, versionErr := strconv.ParseUint(body.Meta.Version, 10, 64)
	if body.Data.Added == nil || body.Data.Duplicates == nil || *body.Data.Added < 0 || *body.Data.Duplicates < 0 || *body.Data.Added+*body.Data.Duplicates != len(rows) || versionErr != nil || body.Meta.Rules == "" {
		e.Unknown = true
		return Summary{}, e
	}
	if body.Meta.RulesDigest != "" || body.Meta.AllocationPolicy != "" {
		if body.Meta.AllocationPolicy != "FIXED_WEIGHT_V1" || !ruleIdentity.MatchString(body.Meta.RulesDigest) {
			e.Unknown = true
			return Summary{}, e
		}
	}
	return Summary{Added: *body.Data.Added, Duplicates: *body.Data.Duplicates, Version: body.Meta.Version, Rules: body.Meta.Rules, RulesDigest: body.Meta.RulesDigest, AllocationPolicy: body.Meta.AllocationPolicy}, nil
}
