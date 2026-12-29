package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestProviderKind(t *testing.T) {
	cases := map[string]string{
		"https://github.com/a/b.git":           "github",
		"https://gitlab.ehadoop.top/a/b.git":   "gitlab",
		"https://gitee.com/a/b.git":            "gitee",
		"https://bitbucket.org/a/b.git":        "bitbucket",
		"https://codeberg.org/a/b.git":         "gitea",
		"https://gitea.example.com/a/b.git":    "gitea",
		"https://git.corp.example.com/a/b.git": "",
		"C:/repos/app.git":                     "",
		"git@github.com:a/b.git":               "",
	}
	for raw, want := range cases {
		if got := providerKind(raw); got != want {
			t.Errorf("providerKind(%q) = %q，期望 %q", raw, got, want)
		}
	}
}

func TestAuthURLUsername(t *testing.T) {
	cases := []struct {
		raw, kind, explicit, wantUser string
	}{
		{"https://github.com/a/b.git", "github", "", "x-access-token"},
		{"https://gitlab.example.com/a/b.git", "gitlab", "", "oauth2"},
		{"https://gitee.com/a/b.git", "gitee", "", "oauth2"},
		{"https://bitbucket.org/a/b.git", "bitbucket", "", "x-token-auth"},
		{"https://git.corp.local/a/b.git", "", "", "oauth2"},
		{"https://git.corp.local/a/b.git", "", "deploy-bot", "deploy-bot"},
		{"https://github.com/a/b.git", "github", "custom", "custom"},
	}
	for _, c := range cases {
		got := authURL(c.raw, "tok_123", c.kind, c.explicit)
		u, err := url.Parse(got)
		if err != nil || u.User == nil {
			t.Fatalf("authURL(%q) 结果没有携带凭据: %q", c.raw, got)
		}
		pw, _ := u.User.Password()
		if u.User.Username() != c.wantUser || pw != "tok_123" {
			t.Errorf("authURL(%q, kind=%q, user=%q) 用户=%q 密码=%q，期望 %q/tok_123",
				c.raw, c.kind, c.explicit, u.User.Username(), pw, c.wantUser)
		}
		if strings.Contains(got, "tok_123/") || !strings.HasPrefix(got, "https://") {
			t.Errorf("authURL 结果格式不对: %q", got)
		}
	}
	for _, raw := range []string{"git@github.com:a/b.git", "ssh://git@example.com/a/b.git", "C:/repos/app.git", "/tmp/repo.git"} {
		if got := authURL(raw, "tok", "github", ""); got != raw {
			t.Errorf("非 http(s) 地址不应注入凭据: %q -> %q", raw, got)
		}
	}
	if got := authURL("https://github.com/a/b.git", "", "github", ""); got != "https://github.com/a/b.git" {
		t.Errorf("空令牌时地址不应改变: %q", got)
	}
	if got := authURL("https://user:old@github.com/a/b.git", "tok", "github", "x"); got != "https://user:old@github.com/a/b.git" {
		t.Errorf("地址已带用户信息时不应覆盖: %q", got)
	}
}

func TestValidateUsername(t *testing.T) {
	if err := validateUsername("", "x"); err != nil {
		t.Errorf("空用户名应允许: %v", err)
	}
	if err := validateUsername("oauth2", "x"); err != nil {
		t.Errorf("正常用户名被拒: %v", err)
	}
	for _, bad := range []string{"bad user", "a\nb", "a\tb"} {
		if err := validateUsername(bad, "x"); err == nil {
			t.Errorf("含空白的用户名 %q 应被拒绝", bad)
		}
	}
}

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
