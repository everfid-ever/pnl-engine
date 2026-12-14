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

// nonInputCodes 表示不应被改写成具体输入行/事件身份的错误类别。
var nonInputCodes = map[errno.Code]bool{
	errno.CodeInternalError:        true,
	errno.CodeUnavailable:          true,
	errno.CodeNotFound:             true,
	errno.CodeIntegrity:            true,
	errno.CodeUnsupportedData:      true,
	errno.CodeUnsupportedOperation: true,
	errno.CodeNotImplemented:       true,
}

// inputFailure 把领域错误还原成请求中的具体行号/事件身份，
// 便于客户端定位；内部/不可用/不支持类错误保持原样，避免泄露内部细节。
func inputFailure(err error, kind string, events []pnl.Event) error {
	var e *errorx.Error
	if !errors.As(err, &e) || nonInputCodes[e.Code] {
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
