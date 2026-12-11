package pnl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// RulesDigest binds version, assets, symbols, valuation limits and normalized
// allocation weights. Map keys are sorted by encoding/json; format is versioned.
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

// CheckRulesIdentity validates a published binding. Persistence and rebuild
// integration are P08.3; a digest mismatch never authorizes a silent rule change.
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
