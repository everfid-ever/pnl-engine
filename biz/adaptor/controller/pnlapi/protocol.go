package pnlapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
)

type meta struct {
	RequestID   string `json:"request_id"`
	Version     string `json:"data_version,omitempty"`
	Rules       string `json:"rules_version,omitempty"`
	MetricBasis string `json:"metric_basis,omitempty"`
	ValueBasis  string `json:"value_basis,omitempty"`
}

type reply struct {
	status int
	data   any
	meta   meta
}

func versionMeta(v uint64, rules, basis string) meta {
	return meta{Version: uintString(v), Rules: rules, MetricBasis: basis}
}

func readMeta(m dto.ReadMeta, basis string) meta {
	return versionMeta(m.DataVersion, m.RulesVersion, basis)
}

type endpoint func(http.ResponseWriter, *http.Request) (reply, error)

func (a *API) route(pattern string, fn endpoint) {
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			a.failure(w, &apiError{"NOT_FOUND", "ROUTE", "", ""})
			return
		}
		result, err := fn(w, r)
		if err != nil {
			a.failure(w, err)
			return
		}
		result.meta.RequestID = w.Header().Get("X-Request-ID")
		if writer, ok := w.(*observedWriter); ok {
			writer.version = result.meta.Version
			writer.rules = result.meta.Rules
		}
		if result.status == 0 {
			result.status = 200
		}
		a.write(w, result.status, struct {
			Data any  `json:"data"`
			Meta meta `json:"meta"`
		}{result.data, result.meta})
	})
}

func (a *API) write(w http.ResponseWriter, status int, value any) {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"error":{"code":"INTERNAL_ERROR","message":"内部错误"},"request_id":"` + w.Header().Get("X-Request-ID") + `"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}

type apiError struct{ Code, Reason, Field, EventID string }

func (e *apiError) Error() string { return e.Code + ": " + e.Reason }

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

func (a *API) failure(w http.ResponseWriter, err error) {
	e := &apiError{Code: "INTERNAL_ERROR"}
	var own *apiError
	var usecase *service.Error
	if errors.As(err, &own) {
		e = own
	} else if errors.As(err, &usecase) {
		e = &apiError{usecase.Code, usecase.Reason, usecase.Field, usecase.EventID}
	} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		e = &apiError{Code: "UNAVAILABLE", Reason: "REQUEST_CANCELLED"}
	}
	status, ok := statuses[e.Code]
	if !ok {
		e = &apiError{Code: "INTERNAL_ERROR"}
		status = 500
	}
	if writer, ok := w.(*observedWriter); ok {
		writer.code = e.Code
		writer.reason = e.Reason
	}
	message := map[string]string{"INVALID_REQUEST": "请求格式错误", "UNAUTHORIZED": "认证失败", "NOT_FOUND": "资源不存在", "ACCOUNT_EXISTS": "账户名称冲突", "INPUT_CONFLICT": "输入内容冲突", "REVISION_CONFLICT": "修订号不连续", "DATA_CHANGED": "数据已变化，请从第一页重新查询", "BATCH_TOO_LARGE": "批次或正文超限", "VALIDATION_FAILED": "业务校验失败", "LIMIT_EXCEEDED": "超出配置限额", "FEATURE_UNAVAILABLE": "当前阶段尚未启用", "UNAVAILABLE": "服务暂不可用", "INTERNAL_ERROR": "内部错误"}[e.Code]
	var d *errorDetails
	if e.Code != "INTERNAL_ERROR" && (e.Reason != "" || e.Field != "" || e.EventID != "") {
		d = &errorDetails{e.Reason, e.Field, e.EventID}
	}
	a.write(w, status, errorEnvelope{errorContent{e.Code, message, d}, w.Header().Get("X-Request-ID")})
}
