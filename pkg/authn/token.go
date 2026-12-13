package authn

import "regexp"

var syntax = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{32,256}$`)

// ValidateToken 只校验令牌的形状（32–256 个安全字符），
// 不代表令牌已被授权；认证比较由 HTTP 层用固定时间比较完成。
func ValidateToken(value string) bool { return syntax.MatchString(value) }
