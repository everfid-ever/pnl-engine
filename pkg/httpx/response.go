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

type codeMetaInfo struct {
	Status    int
	Message   string
	Retryable bool
}

// codeMeta 是错误码到 HTTP 语义的唯一映射；新增 code 必须同时补齐状态、消息和可重试性。
var codeMeta = map[string]codeMetaInfo{
	errorx.CodeInvalidRequest:       {Status: 400, Message: "请求格式错误"},
	errorx.CodeUnauthorized:         {Status: 401, Message: "认证失败"},
	errorx.CodeRouteNotFound:        {Status: 404, Message: "请求路径不存在"},
	errorx.CodeNotFound:             {Status: 404, Message: "资源不存在"},
	errorx.CodeAccountConflict:      {Status: 409, Message: "账户名称冲突"},
	errorx.CodeInputConflict:        {Status: 409, Message: "输入内容冲突"},
	errorx.CodeRevisionConflict:     {Status: 409, Message: "修订号不连续"},
	errorx.CodeDataChanged:          {Status: 409, Message: "数据已变化，请从第一页重新查询"},
	errorx.CodeUnsupportedData:      {Status: 409, Message: "数据版本不受支持，请显式重建"},
	errorx.CodePayloadTooLarge:      {Status: 413, Message: "请求正文超限"},
	errorx.CodeValidationFailed:     {Status: 422, Message: "业务校验失败"},
	errorx.CodeLimitExceeded:        {Status: 422, Message: "超出配置限额"},
	errorx.CodeBatchLimitExceeded:   {Status: 422, Message: "批次数量超限"},
	errorx.CodeInternalError:        {Status: 500, Message: "内部错误"},
	errorx.CodeIntegrity:            {Status: 500, Message: "数据完整性校验失败"},
	errorx.CodeUnsupportedOperation: {Status: 501, Message: "当前入口不支持该操作"},
	errorx.CodeNotImplemented:       {Status: 501, Message: "当前阶段尚未启用"},
	errorx.CodeUnavailable:          {Status: 503, Message: "服务暂不可用", Retryable: true},
}

// Retryable 表示该错误码是否通常属于可重试的临时故障。
func Retryable(code string) bool {
	return codeMeta[code].Retryable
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
	meta, ok := codeMeta[e.Code]
	if !ok {
		e = errorx.New(errorx.CodeInternalError, "", "", "")
		meta = codeMeta[errorx.CodeInternalError]
	}
	var details *errorDetails
	if e.Code != errorx.CodeInternalError && (e.Reason != "" || e.Field != "" || e.EventID != "") {
		details = &errorDetails{e.Reason, e.Field, e.EventID}
	}
	return meta.Status, errorEnvelope{errorContent{e.Code, meta.Message, details}, id}, e.Code, e.Reason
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
