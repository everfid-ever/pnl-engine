package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

var statuses = map[string]int{"INVALID_REQUEST": 400, "UNAUTHORIZED": 401, "NOT_FOUND": 404, "ACCOUNT_EXISTS": 409, "INPUT_CONFLICT": 409, "REVISION_CONFLICT": 409, "DATA_CHANGED": 409, "BATCH_TOO_LARGE": 413, "VALIDATION_FAILED": 422, "LIMIT_EXCEEDED": 422, "FEATURE_UNAVAILABLE": 503, "UNAVAILABLE": 503, "INTERNAL_ERROR": 500}

type errorDetails struct {
	Reason  string `json:"reason,omitempty"`
	Field   string `json:"field,omitempty"`
	EventID string `json:"event_id,omitempty"`
}

type errorContent struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details *errorDetails `json:"details,omitempty"`
}

type errorEnvelope struct {
	Error     errorContent `json:"error"`
	RequestID string       `json:"request_id"`
}

type classified interface{ Classification() *errorx.Error }

func ErrorResponse(err error, id string) (int, any, string, string) {
	e := errorx.New("INTERNAL_ERROR", "", "", "")
	var own *errorx.Error
	var typed classified
	if errors.As(err, &own) {
		e = own
	} else if errors.As(err, &typed) {
		e = typed.Classification()
	} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		e = errorx.New("UNAVAILABLE", "REQUEST_CANCELLED", "", "")
	}
	status, ok := statuses[e.Code]
	if !ok {
		e = errorx.New("INTERNAL_ERROR", "", "", "")
		status = 500
	}
	message := map[string]string{"INVALID_REQUEST": "请求格式错误", "UNAUTHORIZED": "认证失败", "NOT_FOUND": "资源不存在", "ACCOUNT_EXISTS": "账户名称冲突", "INPUT_CONFLICT": "输入内容冲突", "REVISION_CONFLICT": "修订号不连续", "DATA_CHANGED": "数据已变化，请从第一页重新查询", "BATCH_TOO_LARGE": "批次或正文超限", "VALIDATION_FAILED": "业务校验失败", "LIMIT_EXCEEDED": "超出配置限额", "FEATURE_UNAVAILABLE": "当前阶段尚未启用", "UNAVAILABLE": "服务暂不可用", "INTERNAL_ERROR": "内部错误"}[e.Code]
	var details *errorDetails
	if e.Code != "INTERNAL_ERROR" && (e.Reason != "" || e.Field != "" || e.EventID != "") {
		details = &errorDetails{e.Reason, e.Field, e.EventID}
	}
	return status, errorEnvelope{errorContent{e.Code, message, details}, id}, e.Code, e.Reason
}
func Marshal(status int, value any, id string) (int, []byte) {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"error":{"code":"INTERNAL_ERROR","message":"内部错误"},"request_id":"` + id + `"}`)
	}
	return status, append(b, '\n')
}
func Write(w http.ResponseWriter, status int, value any) {
	status, b := Marshal(status, value, w.Header().Get("X-Request-ID"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

type Response interface {
	GetMeta() *base.Meta
	GetHTTPStatus() int32
}

func PostProcess(ctx context.Context, c *app.RequestContext, req, resp any, err error) {
	id := string(c.Response.Header.Peek("X-Request-ID"))
	status := 200
	value := resp
	if err != nil {
		var code, reason string
		status, value, code, reason = ErrorResponse(err, id)
		c.Set("error_code", code)
		c.Set("error_reason", reason)
	} else if r, ok := resp.(Response); ok {
		if r.GetHTTPStatus() != 0 {
			status = int(r.GetHTTPStatus())
		}
		m := r.GetMeta()
		if m != nil {
			m.RequestID = id
			c.Set("data_version", m.DataVersion)
			c.Set("rules_version", m.RulesVersion)
		}
	}
	status, b := Marshal(status, value, id)
	c.Response.Header.Set("Content-Type", "application/json; charset=utf-8")
	c.SetStatusCode(status)
	c.Response.SetBody(b)
}
