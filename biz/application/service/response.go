package service

import (
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

func versionMeta(v uint64, rules, basis string) *base.Meta {
	return &base.Meta{DataVersion: uintString(v), RulesVersion: rules, MetricBasis: basis}
}
func readMeta(v portfolio.ReadMeta, basis string) *base.Meta {
	m := versionMeta(v.DataVersion, v.RulesVersion, basis)
	if v.AllocationPolicy != "" {
		m.RulesDigest = &v.RulesDigest
		m.AllocationPolicy = &v.AllocationPolicy
	}
	return m
}
func accountDTO(a portfolio.Account) *account.Account {
	return &account.Account{AccountID: a.ID, Name: a.Name, DataVersion: uintString(a.DataVersion), CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339Nano)}
}

type requestError struct{ Code, Reason, Field, EventID string }

func (e *requestError) Error() string { return e.Code + ": " + e.Reason }
func (e *requestError) Classification() *errorx.Error {
	return errorx.New(e.Code, e.Reason, e.Field, e.EventID)
}

func writeMeta(v portfolio.WriteResult) *base.Meta {
	return readMeta(portfolio.ReadMeta{DataVersion: v.DataVersion, RulesVersion: v.RulesVersion, RulesDigest: v.RulesDigest, AllocationPolicy: v.AllocationPolicy}, "")
}
