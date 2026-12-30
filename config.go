package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type ServerConfig struct {
	Addr string `yaml:"addr" json:"addr"`
}

type SyncConfig struct {
	ReconcileEvery string `yaml:"reconcile_every" json:"reconcile_every"`
	MaxConcurrent  int    `yaml:"max_concurrent" json:"max_concurrent"`
	RetryMax       int    `yaml:"retry_max" json:"retry_max"`
}

type Endpoint struct {
	URL   string `yaml:"url" json:"url"`
	Token string `yaml:"token,omitempty" json:"-"`
	// Username 是 HTTPS 基本认证里显式指定的用户名；留空则按平台自动识别。
	Username string `yaml:"username,omitempty" json:"username,omitempty"`
}

type RefsConfig struct {
	Include []string `yaml:"include" json:"include"`
	Exclude []string `yaml:"exclude" json:"exclude"`
}

type Policy struct {
	OnConflict      string `yaml:"on_conflict" json:"on_conflict"`           // alarm | overwrite
	PropagateDelete bool   `yaml:"propagate_delete" json:"propagate_delete"` // 同步删除
	RewriteTag      string `yaml:"rewrite_tag" json:"rewrite_tag"`           // alarm | overwrite
	ForcePush       string `yaml:"force_push" json:"force_push"`             // follow | reject
	SkipCI          string `yaml:"skip_ci" json:"skip_ci"`                   // auto | on | off
}

type RepoConfig struct {
	ID      string     `yaml:"id" json:"id"`
	Name    string     `yaml:"name" json:"name"`
	Enabled bool       `yaml:"enabled" json:"enabled"`
	Source  Endpoint   `yaml:"source" json:"source"`
	Target  Endpoint   `yaml:"target" json:"target"`
	Refs    RefsConfig `yaml:"refs" json:"refs"`
	Policy  Policy     `yaml:"policy" json:"policy"`

	incRe []*regexp.Regexp
	excRe []*regexp.Regexp
}

// DefaultTokens 是设置页里配置的默认访问令牌：仓库自己没填令牌时自动使用。
// 同样以 dpapi: 加密保存；源 / 目标分开，互不混用。
type DefaultTokens struct {
	Source string `yaml:"source,omitempty" json:"-"`
	Target string `yaml:"target,omitempty" json:"-"`
}

// UIConfig 是界面外观配置；theme 取值 light（默认）或 dark。
type UIConfig struct {
	Theme string `yaml:"theme" json:"theme"`
}

type Config struct {
	Server        ServerConfig  `yaml:"server" json:"server"`
	Sync          SyncConfig    `yaml:"sync" json:"sync"`
	Proxy         ProxyConfig   `yaml:"proxy" json:"proxy"`
	UI            UIConfig      `yaml:"ui" json:"ui"`
	DefaultTokens DefaultTokens `yaml:"default_tokens,omitempty" json:"-"`
	Repos         []*RepoConfig `yaml:"repos" json:"repos"`
}

func defaultConfig() *Config {
	return &Config{
		Server: ServerConfig{Addr: "127.0.0.1:8899"},
		Sync:   SyncConfig{ReconcileEvery: "60s", MaxConcurrent: 2, RetryMax: 2},
		Proxy:  ProxyConfig{Mode: "system"},
		UI:     UIConfig{Theme: "light"},
	}
}

func loadConfig(path string) (*Config, error) {
	cfg := defaultConfig()
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		// 首次运行：写一份带注释的默认配置
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := saveConfig(path, cfg); err != nil {
			return nil, err
		}
		return cfg, nil
	}
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", path, err)
	}
	cfg.normalize()
	return cfg, nil
}

func saveConfig(path string, cfg *Config) error {
	cfg.normalize()
	body, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	head := "# git-sync 配置（管理界面会自动改写本文件，手工编辑前请先停掉程序）\n" +
		"# token / default_tokens 以 dpapi: 开头，表示用 Windows DPAPI 加密保存的凭据\n"
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append([]byte(head), body...), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (c *Config) normalize() {
	if strings.TrimSpace(c.Server.Addr) == "" {
		c.Server.Addr = "127.0.0.1:8899"
	}
	if _, err := parseFlexDuration(c.Sync.ReconcileEvery); err != nil {
		c.Sync.ReconcileEvery = "60s"
	}
	if c.Sync.MaxConcurrent < 1 {
		c.Sync.MaxConcurrent = 1
	}
	if c.Sync.MaxConcurrent > 16 {
		c.Sync.MaxConcurrent = 16
	}
	if c.Sync.RetryMax < 0 {
		c.Sync.RetryMax = 0
	}
	if c.Sync.RetryMax > 10 {
		c.Sync.RetryMax = 10
	}
	c.Proxy.Mode = strings.ToLower(strings.TrimSpace(c.Proxy.Mode))
	switch c.Proxy.Mode {
	case "system", "none", "manual":
	default:
		c.Proxy.Mode = "system"
	}
	c.Proxy.URL = strings.TrimSpace(c.Proxy.URL)
	if c.Proxy.Mode != "manual" {
		c.Proxy.URL = ""
	}
	c.UI.Theme = strings.ToLower(strings.TrimSpace(c.UI.Theme))
	switch c.UI.Theme {
	case "dark":
	default:
		c.UI.Theme = "light"
	}
	c.DefaultTokens.Source = strings.TrimSpace(c.DefaultTokens.Source)
	c.DefaultTokens.Target = strings.TrimSpace(c.DefaultTokens.Target)
	seen := map[string]bool{}
	for i, r := range c.Repos {
		if r == nil {
			continue
		}
		normalizeRepo(r)
		base := r.ID
		for n := 2; seen[r.ID]; n++ {
			r.ID = fmt.Sprintf("%s-%d", base, n)
		}
		seen[r.ID] = true
		c.Repos[i] = r
	}
}

func normalizeRepo(r *RepoConfig) {
	r.Name = strings.TrimSpace(r.Name)
	r.Source.URL = strings.TrimSpace(r.Source.URL)
	r.Target.URL = strings.TrimSpace(r.Target.URL)
	r.Source.Token = strings.TrimSpace(r.Source.Token)
	r.Target.Token = strings.TrimSpace(r.Target.Token)
	r.Source.Username = strings.TrimSpace(r.Source.Username)
	r.Target.Username = strings.TrimSpace(r.Target.Username)
	if r.Name == "" {
		if r.Target.URL != "" {
			r.Name = deriveName(r.Target.URL)
		} else {
			r.Name = deriveName(r.Source.URL)
		}
	}
	if r.ID == "" {
		r.ID = sanitizeID(r.Name)
	} else {
		r.ID = sanitizeID(r.ID)
	}
	if len(r.Refs.Include) == 0 {
		r.Refs.Include = []string{"refs/heads/*", "refs/tags/*"}
	}
	if r.Refs.Exclude == nil {
		r.Refs.Exclude = []string{}
	}
	p := &r.Policy
	switch p.OnConflict {
	case "alarm", "overwrite":
	default:
		p.OnConflict = "alarm"
	}
	switch p.RewriteTag {
	case "alarm", "overwrite":
	default:
		p.RewriteTag = "alarm"
	}
	switch p.ForcePush {
	case "follow", "reject":
	default:
		p.ForcePush = "follow"
	}
	switch p.SkipCI {
	case "auto", "on", "off":
	default:
		p.SkipCI = "auto"
	}
	r.compileRefs()
}

func (r *RepoConfig) clone() *RepoConfig {
	c := *r
	c.Refs.Include = append([]string{}, r.Refs.Include...)
	c.Refs.Exclude = append([]string{}, r.Refs.Exclude...)
	c.compileRefs()
	return &c
}

func (r *RepoConfig) compileRefs() {
	r.incRe = r.incRe[:0]
	r.excRe = r.excRe[:0]
	for _, p := range r.Refs.Include {
		if strings.TrimSpace(p) != "" {
			r.incRe = append(r.incRe, globToRegexp(strings.TrimSpace(p)))
		}
	}
	for _, p := range r.Refs.Exclude {
		if strings.TrimSpace(p) != "" {
			r.excRe = append(r.excRe, globToRegexp(strings.TrimSpace(p)))
		}
	}
}

// MatchRef 按 include/exclude 通配符判断某条 ref 是否在同步范围内。
// `*` 会跨过 `/` 匹配，所以 refs/heads/* 能覆盖 refs/heads/release/1.0。
func (r *RepoConfig) MatchRef(ref string) bool {
	if len(r.incRe) == 0 && len(r.excRe) == 0 {
		r.compileRefs()
	}
	hit := false
	for _, re := range r.incRe {
		if re.MatchString(ref) {
			hit = true
			break
		}
	}
	if !hit {
		return false
	}
	for _, re := range r.excRe {
		if re.MatchString(ref) {
			return false
		}
	}
	return true
}

func globToRegexp(p string) *regexp.Regexp {
	var sb strings.Builder
	sb.WriteString("^")
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '*':
			sb.WriteString(".*")
		case '?':
			sb.WriteString(".")
		default:
			sb.WriteString(regexp.QuoteMeta(string(p[i])))
		}
	}
	sb.WriteString("$")
	re, err := regexp.Compile(sb.String())
	if err != nil {
		return regexp.MustCompile("^$")
	}
	return re
}

var idUnsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func sanitizeID(s string) string {
	s = strings.TrimSpace(s)
	s = idUnsafe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-._")
	if s == "" {
		return "repo"
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// deriveName 从仓库地址里取 "owner/repo" 形式的名字。
func deriveName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "repo"
	}
	var p string
	switch {
	case strings.HasPrefix(s, "git@") && !strings.Contains(s, "://"):
		p = strings.Replace(s, ":", "/", 1)
	case strings.Contains(s, "://"):
		if u, err := url.Parse(s); err == nil {
			p = u.Path
		}
	default:
		p = filepath.ToSlash(s)
	}
	p = strings.TrimSuffix(strings.TrimRight(p, "/"), ".git")
	var clean []string
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || strings.Contains(seg, ":") {
			continue
		}
		clean = append(clean, seg)
	}
	switch len(clean) {
	case 0:
		return "repo"
	case 1:
		return clean[0]
	default:
		return clean[len(clean)-2] + "/" + clean[len(clean)-1]
	}
}

// hostOf 展示用的主机名，本地路径/文件协议显示“本地”。
func hostOf(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "git@") && !strings.Contains(s, "://") {
		if i := strings.Index(s, ":"); i > 4 {
			return s[4:i]
		}
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	return "本地"
}

// parseFlexDuration 让对账间隔同时支持 "60"、"60s"、"5m"、"1h"。
func parseFlexDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("空")
	}
	if n, err := time.ParseDuration(s); err == nil {
		return n, nil
	}
	var secs int
	if _, err := fmt.Sscanf(s, "%d", &secs); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second, nil
	}
	return 0, fmt.Errorf("无法解析时长: %q", s)
}

func reconcileInterval(cfg *Config) time.Duration {
	d, err := parseFlexDuration(cfg.Sync.ReconcileEvery)
	if err != nil || d < 5*time.Second {
		return 60 * time.Second
	}
	if d > 24*time.Hour {
		return 24 * time.Hour
	}
	return d
}
