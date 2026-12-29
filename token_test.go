package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveEffectiveToken(t *testing.T) {
	own, err := EncryptToken("ghp_own_token")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	def, err := EncryptToken("ghp_default_token")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	cases := []struct {
		name     string
		own, def string
		want     string
		from     string
	}{
		{"仓库自带令牌优先", own, def, "ghp_own_token", "repo"},
		{"仓库没填时用默认令牌", "", def, "ghp_default_token", "default"},
		{"都没有", "", "", "", ""},
		{"明文令牌兼容", "ghp_plain", def, "ghp_plain", "repo"},
		{"仓库令牌解不开时不回退默认", "dpapi:AAAA", def, "", "repo"},
		{"默认令牌解不开时为空", "", "dpapi:AAAA", "", ""},
	}
	for _, c := range cases {
		got, from := resolveEffectiveToken(c.own, c.def)
		if got != c.want || from != c.from {
			t.Errorf("%s: got (%q,%q)，期望 (%q,%q)", c.name, got, from, c.want, c.from)
		}
	}
}

func TestValidateToken(t *testing.T) {
	if err := validateToken("glpat-abc_123"); err != nil {
		t.Errorf("正常令牌被拒: %v", err)
	}
	for _, bad := range []string{"glpat abc", "glpat\nabc", "glpat\tabc"} {
		if err := validateToken(bad); err == nil {
			t.Errorf("含空白字符的令牌 %q 应被拒绝", bad)
		}
	}
	if err := validateToken(strings.Repeat("a", 5000)); err == nil {
		t.Error("超长令牌应被拒绝")
	}
}

func TestDefaultTokensConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	enc, err := EncryptToken("glpat-secret-default")
	if err != nil {
		t.Fatalf("加密失败: %v", err)
	}
	cfg := defaultConfig()
	cfg.DefaultTokens.Target = "  " + enc + "  "
	if err := saveConfig(path, cfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "glpat-secret-default") {
		t.Error("config.yaml 里不应出现明文令牌")
	}
	back, err := loadConfig(path)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if back.DefaultTokens.Target != enc {
		t.Errorf("默认令牌往返不一致: %q", back.DefaultTokens.Target)
	}
	if back.DefaultTokens.Source != "" {
		t.Errorf("未设置的默认源令牌应为空: %q", back.DefaultTokens.Source)
	}
}

func TestUpdateSettingsDefaultTokens(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("打开存储失败: %v", err)
	}
	defer store.Close()
	cfgPath := filepath.Join(dir, "config.yaml")
	cfg := defaultConfig()
	if err := saveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}
	e := NewEngine(cfg, cfgPath, dir, store, nil)

	base := func(def *DefaultTokensInput) SettingsInput {
		return SettingsInput{ReconcileEvery: "60s", MaxConcurrent: 2, RetryMax: 2, Proxy: ProxyConfig{Mode: "system"}, Defaults: def}
	}
	if err := e.UpdateSettings(base(&DefaultTokensInput{Source: "ghp_src_default", Target: "glpat_tgt_default"})); err != nil {
		t.Fatalf("保存默认令牌失败: %v", err)
	}
	if f := e.DefaultTokenFlags(); !f.Source || !f.Target {
		t.Errorf("设置后标记应为 true: %+v", f)
	}
	if got := e.DefaultToken("source"); got != "ghp_src_default" {
		t.Errorf("默认源令牌不对: %q", got)
	}
	if got := e.DefaultToken("target"); got != "glpat_tgt_default" {
		t.Errorf("默认目标令牌不对: %q", got)
	}

	// 仓库没填令牌 → 走默认；填了自己的 → 用自己的
	repo := &RepoConfig{Source: Endpoint{URL: "https://github.com/a/b.git"}, Target: Endpoint{URL: "http://gitlab.local/a/b.git"}}
	sec := e.secretsOf(repo)
	if sec.source != "ghp_src_default" || sec.sourceFrom != "default" || sec.target != "glpat_tgt_default" || sec.targetFrom != "default" {
		t.Errorf("空令牌仓库应使用默认令牌: %+v", sec)
	}
	ownEnc, _ := EncryptToken("glpat_own")
	repo.Target.Token = ownEnc
	sec = e.secretsOf(repo)
	if sec.target != "glpat_own" || sec.targetFrom != "repo" || sec.sourceFrom != "default" {
		t.Errorf("仓库专属令牌应优先: %+v", sec)
	}

	// 两个都留空 → 保持原值
	if err := e.UpdateSettings(base(&DefaultTokensInput{Source: "", Target: ""})); err != nil {
		t.Fatalf("空值更新失败: %v", err)
	}
	if f := e.DefaultTokenFlags(); !f.Source || !f.Target {
		t.Errorf("空值不应清空已保存的默认令牌: %+v", f)
	}

	// 配置文件里不能有明文
	raw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(raw), "ghp_src_default") || strings.Contains(string(raw), "glpat_tgt_default") {
		t.Error("config.yaml 里出现了明文默认令牌")
	}

	// 单独清除目标默认令牌
	if err := e.UpdateSettings(base(&DefaultTokensInput{ClearTarget: true})); err != nil {
		t.Fatalf("清除默认目标令牌失败: %v", err)
	}
	if f := e.DefaultTokenFlags(); !f.Source || f.Target {
		t.Errorf("只应清除目标默认令牌: %+v", f)
	}
	if got := e.DefaultToken("source"); got != "ghp_src_default" {
		t.Errorf("源默认令牌不应受影响: %q", got)
	}

	// 含空白字符的令牌应报错
	if err := e.UpdateSettings(base(&DefaultTokensInput{Source: "bad token"})); err == nil {
		t.Error("含空格的默认令牌应被拒绝")
	}
}
