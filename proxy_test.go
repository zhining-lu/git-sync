package main

import (
	"strings"
	"testing"
)

func TestNormalizeProxyServer(t *testing.T) {
	cases := []struct {
		in   string
		want string
		bad  bool
	}{
		{"127.0.0.1:7890", "http://127.0.0.1:7890", false},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891", "http://127.0.0.1:7891", false},
		{"socks=127.0.0.1:1080;http=127.0.0.1:7890", "http://127.0.0.1:7890", false},
		{"socks=127.0.0.1:1080", "socks5://127.0.0.1:1080", false},
		{"  http://proxy.corp:8080  ", "http://proxy.corp:8080", false},
		{"http://user:pass@127.0.0.1:7890", "http://user:pass@127.0.0.1:7890", false},
		{"", "", true},
		{"ftp=127.0.0.1:21", "", true},
	}
	for _, c := range cases {
		got, err := normalizeProxyServer(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("normalizeProxyServer(%q) 应该报错，实际得到 %q", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("normalizeProxyServer(%q) 报错: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("normalizeProxyServer(%q) = %q，期望 %q", c.in, got, c.want)
		}
	}
}

func TestNormalizeProxyURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		bad  bool
	}{
		{"127.0.0.1:7890", "http://127.0.0.1:7890", false},
		{"http://127.0.0.1:7890", "http://127.0.0.1:7890", false},
		{"socks5://127.0.0.1:1080", "socks5://127.0.0.1:1080", false},
		{"", "", true},
		{"ftp://127.0.0.1:21", "", true},
		{"http://", "", true},
	}
	for _, c := range cases {
		got, err := normalizeProxyURL(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("normalizeProxyURL(%q) 应该报错，实际得到 %q", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("normalizeProxyURL(%q) = %q, %v；期望 %q", c.in, got, err, c.want)
		}
	}
}

func TestBuildNoProxy(t *testing.T) {
	got := buildNoProxy("localhost;127.*;10.*;*.corp.com;[::1];<local>")
	for _, want := range []string{"localhost", "127.0.0.1", "::1", ".corp.com", ".local"} {
		if !strings.Contains(got, want) {
			t.Errorf("buildNoProxy 缺少 %q，实际 %q", want, got)
		}
	}
	if strings.Contains(got, "127.*") || strings.Contains(got, "10.*") || strings.Contains(got, "[::1]") {
		t.Errorf("输出里不应保留通配或方括号写法: %q", got)
	}
	if n := strings.Count(got, "::1"); n != 1 {
		t.Errorf("::1 应去重为 1 次，实际 %d 次: %q", n, got)
	}
	if got := buildNoProxy(""); got != "localhost,127.0.0.1,::1" {
		t.Errorf("空例外列表应只含本机，实际 %q", got)
	}
}

func TestResolveProxy(t *testing.T) {
	if p := resolveProxy(ProxyConfig{Mode: "none"}); p.Enabled || p.Source != "none" {
		t.Errorf("none 模式应直连: %+v", p)
	}
	if args := (EffectiveProxy{Mode: "none"}).gitConfigArgs(); len(args) != 2 || args[1] != "http.proxy=" {
		t.Errorf("none 模式应清空 http.proxy: %v", args)
	}

	p := resolveProxy(ProxyConfig{Mode: "manual", URL: "127.0.0.1:7890"})
	if !p.Enabled || p.URL != "http://127.0.0.1:7890" || p.Source != "manual" {
		t.Errorf("manual 解析不对: %+v", p)
	}
	if args := p.gitConfigArgs(); len(args) != 2 || args[1] != "http.proxy=http://127.0.0.1:7890" {
		t.Errorf("manual 应注入 http.proxy: %v", args)
	}
	if env := p.env(); len(env) != 2 || !strings.HasPrefix(env[0], "NO_PROXY=localhost,127.0.0.1,::1") {
		t.Errorf("manual 应注入 NO_PROXY: %v", env)
	}

	// 手动地址写错时退回系统代理，并带上提示
	bad := resolveProxy(ProxyConfig{Mode: "manual", URL: "ftp://x"})
	if bad.Note == "" || bad.Enabled && bad.URL == "ftp://x" {
		t.Errorf("非法手动地址应退回并提示: %+v", bad)
	}
	// 环境变量代理不注入参数，交给 git 自己读
	envProxy := EffectiveProxy{Mode: "system", Source: "env", Enabled: true, URL: "http://127.0.0.1:61278"}
	if args := envProxy.gitConfigArgs(); len(args) != 0 {
		t.Errorf("env 代理不应注入 git 参数: %v", args)
	}
	if env := envProxy.env(); len(env) != 0 {
		t.Errorf("env 代理不应改写 NO_PROXY: %v", env)
	}
}

func TestReadSystemProxyDoesNotPanic(t *testing.T) {
	sp := readSystemProxy()
	if sp.Enabled && sp.URL == "" {
		t.Errorf("启用系统代理却没有解析出地址: %+v", sp)
	}
	t.Logf("当前系统代理: enabled=%v url=%q pac=%q note=%q", sp.Enabled, sp.URL, sp.PACURL, sp.Note)
}
