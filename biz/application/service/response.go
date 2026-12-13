package service

import (
	"strconv"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func readMeta(v portfolio.ReadMeta, basis string) *base.Meta {
	m := &base.Meta{DataVersion: strconv.FormatUint(v.DataVersion, 10), RulesVersion: v.RulesVersion, MetricBasis: basis}
	m.RulesDigest = &v.RulesDigest
	m.AllocationPolicy = &v.AllocationPolicy
	return m
}

func writeMeta(v portfolio.WriteResult) *base.Meta {
	m := &base.Meta{DataVersion: strconv.FormatUint(v.DataVersion, 10), RulesVersion: v.RulesVersion}
	m.RulesDigest = &v.RulesDigest
	m.AllocationPolicy = &v.AllocationPolicy
	return m
}
