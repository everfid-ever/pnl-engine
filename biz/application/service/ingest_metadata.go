package service

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// inputFailure 把领域错误还原成请求中的具体行号/事件身份，
// 便于客户端定位；INTERNAL/UNAVAILABLE/NOT_FOUND 保持原样，避免泄露内部细节。
func inputFailure(err error, kind string, events []pnl.Event) error {
	var e *errorx.Error
	if !errors.As(err, &e) ||
		e.Code == errno.CodeInternalError ||
		e.Code == errno.CodeUnavailable ||
		e.Code == errno.CodeNotFound ||
		e.Code == errno.CodeIntegrity ||
		e.Code == errno.CodeUnsupportedData ||
		e.Code == errno.CodeUnsupportedOperation ||
		e.Code == errno.CodeNotImplemented {
		return err
	}
	field := "/" + kind
	for i, v := range events {
		if v.ID == e.EventID {
			field = fmt.Sprintf("/events/%d", i)
			break
		}
	}
	return errorx.New(e.Code, e.Reason, field, e.EventID)
}

// writeMeta 返回本次发布后的数据版本和规则身份，保证写入响应可被客户端确认。
func writeMeta(v portfolio.WriteResult) *base.Meta {
	m := &base.Meta{DataVersion: strconv.FormatUint(v.DataVersion, 10), RulesVersion: v.RulesVersion}
	m.RulesDigest = &v.RulesDigest
	m.AllocationPolicy = &v.AllocationPolicy
	return m
}
