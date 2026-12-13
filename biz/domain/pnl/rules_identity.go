package pnl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// RulesDigest 将版本、资产、币对、估值年龄和规范化权重绑定到同一摘要。
// 映射键由 encoding/json 排序，摘要格式本身也有版本。
func RulesDigest(r Rules) (string, error) {
	normalized, err := NormalizedRules(r)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(struct {
		Format string `json:"format"`
		Rules  Rules  `json:"rules"`
	}{"pnl-rules-v1", normalized})
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// CheckRulesIdentity 校验已发布规则的版本和内容指纹。
// 指纹不一致只能明确拒绝，不能据此静默切换规则或修复派生数据。
func CheckRulesIdentity(r Rules, version, digest string) error {
	actual, err := RulesDigest(r)
	if err != nil {
		return err
	}
	if r.Version != version || actual != digest {
		return fmt.Errorf("rules identity mismatch; explicit rebuild required")
	}
	return nil
}
