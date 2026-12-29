package main

import (
	"strings"
	"testing"
)

func TestErrorHint(t *testing.T) {
	cases := []struct {
		stderr string
		side   string
		want   string
	}{
		{"fatal: could not read Username for 'http://gitlab.example.com': terminal prompts disabled", "目标仓库", "目标仓库需要用户名密码但没填令牌"},
		{"fatal: could not read Username for 'https://github.com': terminal prompts disabled", "源仓库", "源仓库需要认证但没填令牌"},
		{"remote: HTTP Basic: Access denied\nfatal: Authentication failed for 'http://gitlab.example.com/a/b.git/'", "目标仓库", "认证失败"},
		{"remote: GitLab: You are not allowed to push code to protected branches on this project.", "目标仓库", "保护分支"},
		{"fatal: unable to access 'https://gitlab.example.com/a/b.git/': The requested URL returned error: 403", "目标仓库", "权限不足"},
		{"remote: Repository not found.\nfatal: repository 'https://github.com/a/b.git/' not found", "目标仓库", "404"},
		{"fatal: unable to access 'https://github.com/x.git/': Failed to connect to 127.0.0.1 port 1 after 2000 ms", "目标仓库", "连不上"},
		{"fatal: unable to access 'https://github.com/x.git/': Could not resolve host: github.com", "源仓库", "连不上源仓库"},
		{"", "目标仓库", ""},
		{"something totally unexpected", "目标仓库", ""},
	}
	for _, c := range cases {
		got := errorHint(c.stderr, c.side)
		if c.want == "" {
			if got != "" {
				t.Errorf("errorHint(%q) = %q，期望空", c.stderr, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("errorHint(%q) = %q，期望包含 %q", c.stderr, got, c.want)
		}
	}
}

func TestWithHint(t *testing.T) {
	if got := withHint("base", ""); got != "base" {
		t.Errorf("空提示不应改变原文: %q", got)
	}
	if got := withHint("base", "hint"); got != "base；hint" {
		t.Errorf("拼接不对: %q", got)
	}
	if got := withHint("base；hint", "hint"); got != "base；hint" {
		t.Errorf("重复提示不应重复拼接: %q", got)
	}
}
