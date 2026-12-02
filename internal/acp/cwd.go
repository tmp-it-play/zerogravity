package acp

import (
	"net/url"
	"path/filepath"
	"strings"
)

// NormalizeACPCwd turns an agy cwd (URL-encoded POSIX form such as
// "/C:/Users/a/%EB%AC%B8%EC%84%9C/x") or a native path into a comparable key:
// unescaped, forward slashes, no leading slash before a drive letter, no trailing
// slash, lower-cased.
func NormalizeACPCwd(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "file://")
	if u, err := url.PathUnescape(s); err == nil {
		s = u
	}
	s = filepath.ToSlash(s)
	if len(s) >= 3 && s[0] == '/' && s[2] == ':' {
		s = s[1:]
	}
	if len(s) > 1 {
		s = strings.TrimRight(s, "/")
	}
	return strings.ToLower(s)
}
