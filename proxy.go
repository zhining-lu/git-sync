package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// ProxyConfig 是 config.yaml 里 proxy 段的用户可见设置。
type ProxyConfig struct {
	Mode string `yaml:"mode" json:"mode"` // system | none | manual
	URL  string `yaml:"url,omitempty" json:"url"`
}

// EffectiveProxy 是解析后真正生效的网络出口，供界面展示、日志记录和 git 参数注入。
type EffectiveProxy struct {
	Mode    string `json:"mode"`     // system | none | manual
	Source  string `json:"source"`   // env | system | manual | none
	URL     string `json:"url"`      // 生效的代理地址，空表示直连
	NoProxy string `json:"no_proxy"` // 不走代理的主机列表
	Enabled bool   `json:"enabled"`
	Note    string `json:"note,omitempty"`
}

// gitConfigArgs 返回需要附加到 git 命令前的参数。
// 环境变量里的代理由 git/libcurl 自己读取，不需要注入；system/manual 的系统代理要显式告诉 git。
func (p EffectiveProxy) gitConfigArgs() []string {
	if p.Enabled && p.URL != "" && p.Source != "env" {
		return []string{"-c", "http.proxy=" + p.URL}
	}
	if p.Mode == "none" {
		// 明确要求直连：清空 http.proxy，避免被环境变量里的代理接管
		return []string{"-c", "http.proxy="}
	}
	return nil
}

// env 返回需要追加给 git 子进程的环境变量（主要是 NO_PROXY，让本地/内网地址直连）。
func (p EffectiveProxy) env() []string {
	if p.Enabled && p.Source != "env" && p.NoProxy != "" {
		return []string{"NO_PROXY=" + p.NoProxy, "no_proxy=" + p.NoProxy}
	}
	return nil
}

// Desc 给日志用的一句话描述。
func (p EffectiveProxy) Desc() string {
	switch {
	case p.Source == "env":
		return "使用环境变量代理 " + scrubURL(p.URL)
	case p.Enabled && p.Source == "manual":
		return "使用手动指定的代理 " + scrubURL(p.URL)
	case p.Enabled && p.Source == "system":
		return "使用系统代理 " + scrubURL(p.URL)
	case p.Mode == "none":
		return "直连（已关闭代理）"
	default:
		if p.Note != "" {
			return "直连（" + p.Note + "）"
		}
		return "直连（未启用系统代理）"
	}
}

// resolveProxy 根据配置算出本次实际使用的网络出口。
func resolveProxy(cfg ProxyConfig) EffectiveProxy {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	switch mode {
	case "none", "system", "manual":
	default:
		mode = "system"
	}
	switch mode {
	case "none":
		return EffectiveProxy{Mode: "none", Source: "none"}
	case "manual":
		u, err := normalizeProxyURL(cfg.URL)
		if err != nil {
			// 手动地址不合法就退回系统代理，并在界面上说明原因，避免同步直接不可用
			p := resolveSystemProxy()
			p.Mode = "manual"
			note := "手动代理地址无效（" + err.Error() + "），已退回"
			if p.Note != "" {
				note += "；" + p.Note
			}
			p.Note = note
			return p
		}
		return EffectiveProxy{Mode: "manual", Source: "manual", URL: u, Enabled: true, NoProxy: buildNoProxy("")}
	default:
		return resolveSystemProxy()
	}
}

// resolveSystemProxy 先看环境变量，再读 Windows「Internet 选项」里的系统代理。
func resolveSystemProxy() EffectiveProxy {
	p := EffectiveProxy{Mode: "system"}
	if v := firstEnv("HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"); v != "" {
		p.Source = "env"
		p.Enabled = true
		p.URL = v
		return p
	}
	sp := readSystemProxy()
	if sp.Enabled {
		p.Source = "system"
		p.Enabled = true
		p.URL = sp.URL
		p.NoProxy = buildNoProxy(sp.Bypass)
		p.Note = sp.Note
		return p
	}
	p.Source = "system"
	p.Note = sp.Note
	return p
}

// SystemProxy 是从注册表读到的原始系统代理状态。
type SystemProxy struct {
	Enabled bool
	URL     string
	Bypass  string
	PACURL  string
	Note    string
}

const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// readSystemProxy 读取当前用户的 WinINET 代理设置（即「设置 → 网络和 Internet → 代理」）。
func readSystemProxy() SystemProxy {
	var sp SystemProxy
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		sp.Note = "读取系统代理设置失败"
		return sp
	}
	defer k.Close()

	enable, _, _ := k.GetIntegerValue("ProxyEnable")
	server, _, _ := k.GetStringValue("ProxyServer")
	bypass, _, _ := k.GetStringValue("ProxyOverride")
	pac, _, _ := k.GetStringValue("AutoConfigURL")
	sp.Bypass = bypass
	sp.PACURL = strings.TrimSpace(pac)
	server = strings.TrimSpace(server)

	if enable == 0 || server == "" {
		if sp.PACURL != "" {
			sp.Note = "系统启用了 PAC 自动配置脚本，暂不支持，请改用手动指定代理"
		}
		return sp
	}
	u, nerr := normalizeProxyServer(server)
	if nerr != nil {
		sp.Note = nerr.Error()
		return sp
	}
	sp.Enabled = true
	sp.URL = u
	if sp.PACURL != "" {
		sp.Note = "系统同时配置了 PAC 脚本，这里按代理服务器地址处理"
	}
	return sp
}

// normalizeProxyServer 解析注册表里的 ProxyServer。
// 可能形如 "127.0.0.1:7890"，也可能是按协议分开的 "http=127.0.0.1:7890;https=127.0.0.1:7890;socks=127.0.0.1:1080"。
func normalizeProxyServer(server string) (string, error) {
	server = strings.TrimSpace(server)
	if server == "" {
		return "", fmt.Errorf("系统代理地址为空")
	}
	if strings.Contains(server, "=") {
		m := map[string]string{}
		for _, part := range strings.Split(server, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) == 2 {
				m[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
			}
		}
		if v := m["https"]; v != "" {
			return normalizeProxyURLScheme(v, "http")
		}
		if v := m["http"]; v != "" {
			return normalizeProxyURLScheme(v, "http")
		}
		if v := m["socks"]; v != "" {
			return normalizeProxyURLScheme(v, "socks5")
		}
		return "", fmt.Errorf("无法解析系统代理配置：%s", server)
	}
	return normalizeProxyURL(server)
}

// normalizeProxyURL 规范化用户填写的代理地址，缺少协议时按 http 处理。
func normalizeProxyURL(raw string) (string, error) {
	return normalizeProxyURLScheme(raw, "http")
}

func normalizeProxyURLScheme(raw, defScheme string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("代理地址为空")
	}
	if !strings.Contains(raw, "://") {
		raw = defScheme + "://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("代理地址格式不对")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks", "socks5", "socks5h":
		return u.String(), nil
	default:
		return "", fmt.Errorf("只支持 http:// 或 socks5:// 代理")
	}
}

// buildNoProxy 把 Windows 的 ProxyOverride（如 "localhost;127.*;*.corp.com;<local>"）转成 NO_PROXY 列表。
// 本机地址永远直连。
func buildNoProxy(override string) string {
	items := []string{"localhost", "127.0.0.1", "::1"}
	seen := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		items = append(items, s)
	}
	for _, part := range strings.FieldsFunc(override, func(r rune) bool {
		return r == ';' || r == ',' || r == ' ' || r == '\t'
	}) {
		p := strings.TrimSpace(part)
		p = strings.TrimPrefix(p, "[")
		p = strings.TrimSuffix(p, "]")
		switch {
		case p == "":
		case strings.EqualFold(p, "<local>"):
			add(".local")
		case strings.HasPrefix(p, "*."):
			add(p[1:])
		case strings.Contains(p, "*"):
			// "127.*" 这类中缀通配 curl 不支持，本机地址本来就在默认列表里，直接跳过
		default:
			add(p)
		}
	}
	return strings.Join(items, ",")
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
