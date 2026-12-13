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

var statuses = map[string]int{
	errorx.CodeInvalidRequest:     400,
	errorx.CodeUnauthorized:       401,
	errorx.CodeNotFound:           404,
	errorx.CodeAccountExists:      409,
	errorx.CodeInputConflict:      409,
	errorx.CodeRevisionConflict:   409,
	errorx.CodeDataChanged:        409,
	errorx.CodeBatchTooLarge:      413,
	errorx.CodeValidationFailed:   422,
	errorx.CodeLimitExceeded:      422,
	errorx.CodeFeatureUnavailable: 503,
	errorx.CodeUnavailable:        503,
	errorx.CodeInternalError:      500,
}

var messages = map[string]string{
	errorx.CodeInvalidRequest:     "请求格式错误",
	errorx.CodeUnauthorized:       "认证失败",
	errorx.CodeNotFound:           "资源不存在",
	errorx.CodeAccountExists:      "账户名称冲突",
	errorx.CodeInputConflict:      "输入内容冲突",
	errorx.CodeRevisionConflict:   "修订号不连续",
	errorx.CodeDataChanged:        "数据已变化，请从第一页重新查询",
	errorx.CodeBatchTooLarge:      "批次或正文超限",
	errorx.CodeValidationFailed:   "业务校验失败",
	errorx.CodeLimitExceeded:      "超出配置限额",
	errorx.CodeFeatureUnavailable: "当前阶段尚未启用",
	errorx.CodeUnavailable:        "服务暂不可用",
	errorx.CodeInternalError:      "内部错误",
}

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

func ErrorResponse(err error, id string) (int, any, string, string) {
	e := errorx.New(errorx.CodeInternalError, "", "", "")
	var own *errorx.Error
	if errors.As(err, &own) {
		e = own
	} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		e = errorx.New(errorx.CodeUnavailable, ReasonRequestCancelled, "", "")
	}
	status, ok := statuses[e.Code]
	if !ok {
		e = errorx.New(errorx.CodeInternalError, "", "", "")
		status = 500
	}
	message := messages[e.Code]
	var details *errorDetails
	if e.Code != errorx.CodeInternalError && (e.Reason != "" || e.Field != "" || e.EventID != "") {
		details = &errorDetails{e.Reason, e.Field, e.EventID}
	}
	return status, errorEnvelope{errorContent{e.Code, message, details}, id}, e.Code, e.Reason
}
func Marshal(status int, value any, id string) (int, []byte) {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"error":{"code":"` + errorx.CodeInternalError + `","message":"内部错误"},"request_id":"` + id + `"}`)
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
		c.Set(ContextErrorCode, code)
		c.Set(ContextErrorReason, reason)
	} else if r, ok := resp.(Response); ok {
		if r.GetHTTPStatus() != 0 {
			status = int(r.GetHTTPStatus())
		}
		m := r.GetMeta()
		if m != nil {
			m.RequestID = id
			c.Set(ContextDataVersion, m.DataVersion)
			c.Set(ContextRulesVersion, m.RulesVersion)
		}
	}
	status, b := Marshal(status, value, id)
	c.Response.Header.Set("Content-Type", "application/json; charset=utf-8")
	c.SetStatusCode(status)
	c.Response.SetBody(b)
}
