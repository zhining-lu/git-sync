package main

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type GitInfo struct {
	Bin     string `json:"bin"`
	Version string `json:"version"`
	Source  string `json:"source"` // bundled | system | env
}

// findGit 依次找：环境变量 → 随包 MinGit（exe 同级 git 目录）→ 系统 PATH。
func findGit(exeDir string) *GitInfo {
	type cand struct{ path, source string }
	var cands []cand
	if v := strings.TrimSpace(os.Getenv("GITSYNC_GIT")); v != "" {
		cands = append(cands, cand{v, "env"})
	}
	cands = append(cands,
		cand{filepath.Join(exeDir, "git", "cmd", "git.exe"), "bundled"},
		cand{filepath.Join(exeDir, "git", "bin", "git.exe"), "bundled"},
		cand{filepath.Join(exeDir, "runtime", "mingit", "cmd", "git.exe"), "bundled"},
		cand{filepath.Join(exeDir, "..", "git", "cmd", "git.exe"), "bundled"},
	)
	if p, err := exec.LookPath("git"); err == nil {
		cands = append(cands, cand{p, "system"})
	}
	for _, c := range cands {
		st, err := os.Stat(c.path)
		if err != nil || st.IsDir() {
			continue
		}
		if ver := gitVersion(c.path); ver != "" {
			abs, _ := filepath.Abs(c.path)
			return &GitInfo{Bin: abs, Version: ver, Source: c.source}
		}
	}
	return nil
}

func gitVersion(bin string) string {
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	return strings.TrimSpace(strings.TrimPrefix(line, "git version"))
}

// authURL 把 token 以 https 基本认证的形式塞进地址；只处理 http(s)，ssh / 本地路径原样返回。
func authURL(raw, token, kind string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return raw
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" {
		return raw
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return raw
	}
	if u.User != nil {
		return raw
	}
	user := "oauth2"
	switch kind {
	case "github":
		user = "x-access-token"
	case "gitlab":
		user = "oauth2"
	}
	u.User = url.UserPassword(user, token)
	return u.String()
}

func providerKind(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case strings.Contains(h, "github"):
		return "github"
	case strings.Contains(h, "gitlab"):
		return "gitlab"
	}
	return ""
}

// sanitize 把错误文本里的 token（含 URL 转义形式）抹掉，避免写进日志或界面。
func sanitize(s string, tokens []string) string {
	for _, t := range tokens {
		if t == "" {
			continue
		}
		s = strings.ReplaceAll(s, t, "***")
		if esc := url.QueryEscape(t); esc != t {
			s = strings.ReplaceAll(s, esc, "***")
		}
		if esc := url.PathEscape(t); esc != t {
			s = strings.ReplaceAll(s, esc, "***")
		}
	}
	return s
}

var reURLCreds = regexp.MustCompile(`(https?://)[^/@\s]+@`)

// scrubURL 用于展示：去掉地址里可能带的凭据。
func scrubURL(raw string) string {
	return reURLCreds.ReplaceAllString(strings.TrimSpace(raw), "$1***@")
}

// errorHint 把 git 常见的英文报错翻译成可操作的中文提示；认不出来返回空串。
func errorHint(stderr, side string) string {
	s := strings.ToLower(stderr)
	switch {
	case strings.Contains(s, "could not read username") ||
		strings.Contains(s, "could not read password") ||
		strings.Contains(s, "terminal prompts disabled"):
		if side == "目标仓库" {
			return "目标仓库需要用户名密码但没填令牌：点「编辑」，在「目标仓库 → 访问令牌」填入有 write_repository 权限的令牌（GitLab 个人设置 → Access Tokens 里生成 glpat-…，或项目的 Access Token），保存后点「立即同步」"
		}
		return "源仓库需要认证但没填令牌：点「编辑」，在「源仓库 → 访问令牌」填入可读该仓库的令牌（GitHub 的 ghp_… 或 fine-grained token，Contents: Read-only）"
	case strings.Contains(s, "authentication failed") ||
		strings.Contains(s, "access denied") ||
		strings.Contains(s, "invalid username or password") ||
		strings.Contains(s, "http basic:") ||
		strings.Contains(s, "returned error: 401"):
		return side + "认证失败：令牌无效、已过期或没有该仓库权限，请重新生成后到「编辑」里更新"
	case strings.Contains(s, "protected branch") ||
		strings.Contains(s, "not allowed to push") ||
		strings.Contains(s, "pre-receive hook declined"):
		return "推送被拒绝：多见于保护分支或令牌权限不足。到 GitLab「项目 → 设置 → 仓库 → 保护分支」允许该令牌账号推送（源端重写历史时还需允许 force push）"
	case strings.Contains(s, "returned error: 403") || strings.Contains(s, "forbidden") || strings.Contains(s, "insufficient_scope"):
		return "权限不足（403）：目标令牌需要 write_repository 权限，且对应账号在项目里至少是 Maintainer"
	case strings.Contains(s, "repository not found") || strings.Contains(s, "project not found") || strings.Contains(s, "returned error: 404"):
		return "仓库不存在或令牌无权访问（404）：检查地址拼写，以及令牌对应账号能否访问该项目"
	case strings.Contains(s, "could not resolve host") || strings.Contains(s, "failed to connect") ||
		strings.Contains(s, "connection timed out") || strings.Contains(s, "connection refused") ||
		strings.Contains(s, "unable to access"):
		return "连不上" + side + "：检查地址、网络，以及「设置 → 网络代理」是否可用"
	}
	return ""
}

// withHint 把原始报错和中文提示拼成一句可读的话。
func withHint(msg, hint string) string {
	if hint == "" || strings.Contains(msg, hint) {
		return msg
	}
	return msg + "；" + hint
}

// gitErrText 把 stderr 压缩成一行可读的错误描述。
func gitErrText(stderr string, err error) string {
	msg := strings.TrimSpace(stderr)
	if msg != "" {
		lines := []string{}
		for _, ln := range strings.Split(msg, "\n") {
			ln = strings.TrimSpace(ln)
			if ln != "" {
				lines = append(lines, ln)
			}
		}
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		return strings.Join(lines, " | ")
	}
	if err != nil {
		return err.Error()
	}
	return "未知错误"
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	if s == "" {
		return "—"
	}
	return s
}

func formatDuration(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000)
}
