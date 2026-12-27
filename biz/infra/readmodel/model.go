// Package readmodel 只保存 MySQL 已校验的投影，不参与金融计算或事务提交。
package readmodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/redis/go-redis/v9"
)

// Header 标识一次完整发布。稀疏追加保留的历史行可以早于这次发布。
type Header struct {
	AccountID       string `json:"account_id"`
	DataVersion     uint64 `json:"data_version,string"`
	RulesVersion    string `json:"rules_version"`
	RulesDigest     string `json:"rules_digest"`
	PublicationHash string `json:"publication_hash"`
	Through         string `json:"through"`
}

type Row struct {
	Kind       string `json:"kind"`
	Entity     string `json:"entity"`
	AsOf       string `json:"as_of"`
	RowVersion uint64 `json:"row_version,string"`
	Payload    string `json:"payload"`
}

type Image struct {
	Header
	Rows []Row `json:"rows"`
}

type Models struct {
	redis          *redis.Client
	clickhouse     *url.URL
	user, password string
	client         http.Client
}

func New(redisURL, clickhouseURL, user, password string) (*Models, error) {
	if redisURL == "" && clickhouseURL == "" {
		return nil, nil
	}
	m := &Models{user: user, password: password}
	if clickhouseURL != "" {
		u, err := url.Parse(clickhouseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return nil, fmt.Errorf("invalid PNL_CLICKHOUSE_URL")
		}
		m.clickhouse = u
		m.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	if redisURL != "" {
		opts, err := redis.ParseURL(redisURL)
		if err != nil {
			return nil, fmt.Errorf("invalid PNL_REDIS_URL")
		}
		// 读模型只使用 GET/SET，Redis 7 默认使用 RESP2，避免额外的维护通知握手。
		if opts.Protocol == 0 {
			opts.Protocol = 2
		}
		opts.MaxRetries = -1
		opts.ContextTimeoutEnabled = true
		opts.DialTimeout = 150 * time.Millisecond
		m.redis = redis.NewClient(opts)
	}
	return m, nil
}

func (m *Models) Close() {
	m.client.CloseIdleConnections()
	if m.redis != nil {
		_ = m.redis.Close()
	}
}

// Load 只接受与本次权威快照完全相同的内容。每个后端单独限时，
// 不能让缓存超时耗尽请求剩余时间，也不能把两个来源的行拼在一起。
func (m *Models) Load(ctx context.Context, image Image) []Row {
	data, err := json.Marshal(image)
	if err != nil || len(image.Rows) == 0 {
		return nil
	}
	id := fmt.Sprintf("%x", sha256.Sum256(data))
	if m.redis != nil {
		readCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		raw, err := m.redis.Get(readCtx, "pnl:projection:v1:"+id).Bytes()
		cancel()
		if err == nil && bytes.Equal(raw, data) {
			var cached Image
			if json.Unmarshal(raw, &cached) == nil {
				return cached.Rows
			}
		}
	}
	if m.clickhouse != nil {
		readCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		defer cancel()
		return m.mirror(readCtx, id, image)
	}
	return nil
}

// Sync 独立核对两个目标。只有两边都已收齐，调用方才记录本轮成功。
// 内容寻址使并发补送、旧版本迟到和同版本重建互不覆盖。
func (m *Models) Sync(ctx context.Context, image Image) bool {
	if len(image.Rows) == 0 {
		return true
	}
	data, err := json.Marshal(image)
	if err != nil {
		return false
	}
	id := fmt.Sprintf("%x", sha256.Sum256(data))
	redisOK, mirrorOK := true, true
	if m.redis != nil {
		key := "pnl:projection:v1:" + id
		writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		raw, err := m.redis.Get(writeCtx, key).Bytes()
		if err != nil || !bytes.Equal(raw, data) {
			// 写入确认后仍须检查实际内容，避免将已淘汰或被覆盖的值记为成功。
			redisOK = m.redis.Set(writeCtx, key, data, 10*time.Minute).Err() == nil
			if redisOK {
				raw, err = m.redis.Get(writeCtx, key).Bytes()
				redisOK = err == nil && bytes.Equal(raw, data)
			}
		}
		cancel()
	}
	if m.clickhouse != nil {
		writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		mirrorOK = m.mirror(writeCtx, id, image) != nil
		if !mirrorOK && m.insert(writeCtx, id, image) {
			// INSERT 成功不保证整个版本可读，补送后按查询路径复核行数和内容。
			mirrorOK = m.mirror(writeCtx, id, image) != nil
		}
	}
	return redisOK && mirrorOK
}
