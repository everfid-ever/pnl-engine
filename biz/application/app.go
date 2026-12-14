// Package application 负责进程级依赖初始化和 Provider 发布。
package application

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/provider"
)

// Init 构造并发布进程 Provider；返回的 cleanup 必须在进程退出前调用。
// HTTP/CLI 入口只依赖本函数，不自行拼装 Mapper、Domain 或 Service。
func Init(ctx context.Context, c conf.Config) (func(), error) {
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, cleanup, err := provider.NewProvider(connectCtx, c)
	if err != nil {
		return nil, err
	}
	provider.Init(p)
	return cleanup, nil
}
