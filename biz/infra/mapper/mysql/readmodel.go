package mysql

import (
	"context"
	"log"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/infra/readmodel"
)

// StartReadModels 在发布 Store 前调用一次。启动连接的上下文会在初始化完成后取消，
// 补送任务的生命周期由 Store.Close 管理。
func (s *Store) StartReadModels(models *readmodel.Models) {
	s.models = models
	ctx, cancel := context.WithCancel(context.Background())
	s.stopSync = cancel
	s.syncDone = make(chan struct{})
	go func() {
		defer close(s.syncDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		type synced struct {
			version uint64
			digest  string
			checked time.Time
		}
		last := make(map[string]synced)
		failed := make(map[string]bool)
		for {
			// 每轮从已提交的账户头发现新版本，重启后从头扫描。定期复核
			// 同版本，覆盖缓存淘汰、镜像丢失和同版本显式重建。
			accounts, err := s.ListAccounts(ctx)
			if err == nil {
				for _, account := range accounts {
					if ctx.Err() != nil {
						return
					}
					previous := last[account.ID]
					if previous.version == account.DataVersion && previous.digest == account.RulesDigest && time.Since(previous.checked) < time.Minute {
						continue
					}
					var image readmodel.Image
					snap, err := s.readSnapshot(ctx, account.ID, &image)
					if err != nil || !models.Sync(ctx, image) {
						if !failed[account.ID] && ctx.Err() == nil {
							log.Printf("读模型补送失败，等待重试 account_id=%q", account.ID)
							failed[account.ID] = true
						}
						continue
					}
					// 以实际读取的快照为准，扫描账户头后可能已有新事务提交。
					last[account.ID] = synced{snap.Account.DataVersion, snap.Account.RulesDigest, time.Now()}
					if failed[account.ID] {
						log.Printf("读模型补送恢复 account_id=%q", account.ID)
						delete(failed, account.ID)
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
