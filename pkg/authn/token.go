package authn

import "regexp"

var syntax = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{32,256}$`)

func ValidateToken(value string) bool { return syntax.MatchString(value) }
