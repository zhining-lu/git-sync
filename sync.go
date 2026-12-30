package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// SSE 事件中心：任何客户端（浏览器）都能实时收到日志和状态变化
// ---------------------------------------------------------------------------

type Hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

func NewHub() *Hub { return &Hub{clients: map[chan []byte]struct{}{}} }

func (h *Hub) Subscribe() chan []byte {
	ch := make(chan []byte, 64)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsubscribe(ch chan []byte) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
}

func (h *Hub) Broadcast(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- b:
		default: // 慢客户端直接丢事件，界面靠刷新兜底
		}
	}
}

// ---------------------------------------------------------------------------
// 日志环形缓冲：每个仓库保留最近若干行，页面打开时先补历史再接 SSE
// ---------------------------------------------------------------------------

type LogRing struct {
	mu    sync.Mutex
	lines []string
	max   int
}

func (r *LogRing) Add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.max == 0 {
		r.max = 400
	}
	r.lines = append(r.lines, s)
	if len(r.lines) > r.max {
		r.lines = r.lines[len(r.lines)-r.max:]
	}
}

func (r *LogRing) Lines() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.lines))
	copy(out, r.lines)
	return out
}

// ---------------------------------------------------------------------------
// 引擎
// ---------------------------------------------------------------------------

type RepoRuntime struct {
	Running   bool
	Pending   bool
	Activity  string
	LastRun   *RunRecord
	Attempts  int
	NextRetry string
}

type Engine struct {
	mu            sync.RWMutex
	cfg           *Config
	cfgPath       string
	dataDir       string
	store         *Store
	git           *GitInfo
	hub           *Hub
	logs          map[string]*LogRing
	runtime       map[string]*RepoRuntime
	sem           chan struct{}
	paused        bool
	lastReconcile time.Time
	stopCh        chan struct{}
	stopOnce      sync.Once
	wg            sync.WaitGroup
	Console       func(format string, args ...any)
}

func NewEngine(cfg *Config, cfgPath, dataDir string, store *Store, git *GitInfo) *Engine {
	e := &Engine{
		cfg:     cfg,
		cfgPath: cfgPath,
		dataDir: dataDir,
		store:   store,
		git:     git,
		hub:     NewHub(),
		logs:    map[string]*LogRing{},
		runtime: map[string]*RepoRuntime{},
		stopCh:  make(chan struct{}),
		paused:  store.GetMeta("paused") == "1",
	}
	n := cfg.Sync.MaxConcurrent
	if n < 1 {
		n = 1
	}
	e.sem = make(chan struct{}, n)
	for _, r := range cfg.Repos {
		e.logs[r.ID] = &LogRing{}
		e.runtime[r.ID] = &RepoRuntime{LastRun: store.LastRun(r.ID)}
	}
	return e
}

func (e *Engine) DataDir() string { return e.dataDir }

func (e *Engine) MirrorDir(id string) string {
	return filepath.Join(e.dataDir, "mirrors", id+".git")
}

// Repos 返回所有仓库配置的副本，按名称排序。
func (e *Engine) Repos() []*RepoConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*RepoConfig, 0, len(e.cfg.Repos))
	for _, r := range e.cfg.Repos {
		out = append(out, r.clone())
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func (e *Engine) Repo(id string) *RepoConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, r := range e.cfg.Repos {
		if r.ID == id {
			return r.clone()
		}
	}
	return nil
}

func (e *Engine) Addr() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.Server.Addr
}

func (e *Engine) Paused() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.paused
}

func (e *Engine) LastReconcile() time.Time {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.lastReconcile
}

func (e *Engine) SyncSettings() (every string, maxConc, retryMax int) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.Sync.ReconcileEvery, e.cfg.Sync.MaxConcurrent, e.cfg.Sync.RetryMax
}

// SaveRepo 新增或更新仓库配置。token 的处理（加密/保留旧值）由调用方完成。
func (e *Engine) SaveRepo(rc *RepoConfig, isNew bool) (*RepoConfig, error) {
	if strings.TrimSpace(rc.Name) == "" {
		return nil, errors.New("请填写仓库名称")
	}
	if strings.TrimSpace(rc.Source.URL) == "" {
		return nil, errors.New("请填写源仓库地址")
	}
	if strings.TrimSpace(rc.Target.URL) == "" {
		return nil, errors.New("请填写目标仓库地址")
	}
	normalizeRepo(rc)

	e.mu.Lock()
	defer e.mu.Unlock()
	idx := -1
	for i, r := range e.cfg.Repos {
		if r.ID == rc.ID {
			idx = i
			break
		}
	}
	if isNew && idx >= 0 {
		base := rc.ID
		for n := 2; ; n++ {
			cand := fmt.Sprintf("%s-%d", base, n)
			exists := false
			for _, r := range e.cfg.Repos {
				if r.ID == cand {
					exists = true
					break
				}
			}
			if !exists {
				rc.ID = cand
				break
			}
		}
	}
	if !isNew && idx < 0 {
		return nil, errors.New("仓库不存在")
	}
	if idx >= 0 {
		e.cfg.Repos[idx] = rc
	} else {
		e.cfg.Repos = append(e.cfg.Repos, rc)
	}
	if e.runtime[rc.ID] == nil {
		e.runtime[rc.ID] = &RepoRuntime{}
	}
	if e.logs[rc.ID] == nil {
		e.logs[rc.ID] = &LogRing{}
	}
	if err := saveConfig(e.cfgPath, e.cfg); err != nil {
		return nil, fmt.Errorf("保存配置失败: %w", err)
	}
	e.hub.Broadcast(map[string]any{"type": "repo", "id": rc.ID})
	e.hub.Broadcast(map[string]any{"type": "overview"})
	return rc.clone(), nil
}

func (e *Engine) DeleteRepo(id string) error {
	e.mu.Lock()
	idx := -1
	for i, r := range e.cfg.Repos {
		if r.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		e.mu.Unlock()
		return errors.New("仓库不存在")
	}
	e.cfg.Repos = append(e.cfg.Repos[:idx], e.cfg.Repos[idx+1:]...)
	delete(e.runtime, id)
	delete(e.logs, id)
	err := saveConfig(e.cfgPath, e.cfg)
	e.mu.Unlock()
	if err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	_ = e.store.DeleteRepoState(id)
	// 镜像目录可能被占用的文件占着，删不掉就留着，不影响功能
	_ = os.RemoveAll(e.MirrorDir(id))
	e.hub.Broadcast(map[string]any{"type": "repo", "id": id})
	e.hub.Broadcast(map[string]any{"type": "overview"})
	return nil
}

// DefaultTokensInput 是设置页提交的默认令牌。空字符串表示“保持原值”，
// 要清空必须显式带 clear_*_token: true。
type DefaultTokensInput struct {
	Source      string `json:"source_token"`
	Target      string `json:"target_token"`
	ClearSource bool   `json:"clear_source_token"`
	ClearTarget bool   `json:"clear_target_token"`
}

// SettingsInput 是设置页提交的全部内容：对账节奏 + 网络代理 + 默认令牌。
type SettingsInput struct {
	ReconcileEvery string              `json:"reconcile_every"`
	MaxConcurrent  int                 `json:"max_concurrent"`
	RetryMax       int                 `json:"retry_max"`
	Proxy          ProxyConfig         `json:"proxy"`
	Theme          string              `json:"theme"`
	Defaults       *DefaultTokensInput `json:"defaults"`
}

func (e *Engine) UpdateSettings(in SettingsInput) error {
	every := strings.TrimSpace(in.ReconcileEvery)
	d, err := parseFlexDuration(every)
	if err != nil {
		return errors.New("对账间隔格式不对，示例：60s、5m、1h")
	}
	if d < 5*time.Second || d > 24*time.Hour {
		return errors.New("对账间隔需在 5 秒到 24 小时之间")
	}
	if in.MaxConcurrent < 1 || in.MaxConcurrent > 16 {
		return errors.New("并发数需在 1 到 16 之间")
	}
	if in.RetryMax < 0 || in.RetryMax > 10 {
		return errors.New("重试次数需在 0 到 10 之间")
	}
	proxy := ProxyConfig{Mode: strings.ToLower(strings.TrimSpace(in.Proxy.Mode)), URL: strings.TrimSpace(in.Proxy.URL)}
	switch proxy.Mode {
	case "", "system":
		proxy = ProxyConfig{Mode: "system"}
	case "none":
		proxy = ProxyConfig{Mode: "none"}
	case "manual":
		u, perr := normalizeProxyURL(proxy.URL)
		if perr != nil {
			return fmt.Errorf("手动代理地址无效：%s", perr.Error())
		}
		proxy.URL = u
	default:
		return errors.New("代理模式只能是 system（跟随系统）/ none（直连）/ manual（手动指定）")
	}
	theme := strings.ToLower(strings.TrimSpace(in.Theme))
	switch theme {
	case "":
		// 旧版请求不带 theme：保持当前值
		theme = e.cfg.UI.Theme
		if theme == "" {
			theme = "light"
		}
	case "light", "dark":
	default:
		return errors.New("主题只能是 light（浅色）/ dark（深色）")
	}
	e.mu.Lock()
	newDef := e.cfg.DefaultTokens
	if in.Defaults != nil {
		applyDef := func(inTok string, clear bool, cur, label string) (string, error) {
			if clear {
				return "", nil
			}
			t := strings.TrimSpace(inTok)
			if t == "" || t == "********" {
				return cur, nil
			}
			if err := validateToken(t); err != nil {
				return "", fmt.Errorf("%s：%s", label, err.Error())
			}
			enc, eerr := EncryptToken(t)
			if eerr != nil {
				return "", fmt.Errorf("加密%s失败：%v", label, eerr)
			}
			return enc, nil
		}
		var derr error
		if newDef.Source, derr = applyDef(in.Defaults.Source, in.Defaults.ClearSource, newDef.Source, "默认源仓库令牌"); derr != nil {
			e.mu.Unlock()
			return derr
		}
		if newDef.Target, derr = applyDef(in.Defaults.Target, in.Defaults.ClearTarget, newDef.Target, "默认目标仓库令牌"); derr != nil {
			e.mu.Unlock()
			return derr
		}
	}
	e.cfg.Sync.ReconcileEvery = every
	e.cfg.Sync.MaxConcurrent = in.MaxConcurrent
	e.cfg.Sync.RetryMax = in.RetryMax
	e.cfg.Proxy = proxy
	e.cfg.UI.Theme = theme
	e.cfg.DefaultTokens = newDef
	err = saveConfig(e.cfgPath, e.cfg)
	e.mu.Unlock()
	if err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	e.hub.Broadcast(map[string]any{"type": "overview"})
	e.hub.Broadcast(map[string]any{"type": "settings"})
	return nil
}

// Theme 返回当前界面主题（light / dark）。
func (e *Engine) Theme() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.cfg.UI.Theme == "dark" {
		return "dark"
	}
	return "light"
}

// ProxySettings 返回配置里保存的代理设置（给设置页回显用）。
func (e *Engine) ProxySettings() ProxyConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.Proxy
}

// EffectiveProxy 返回当前真正生效的网络出口（按配置 + 系统代理 + 环境变量解析）。
func (e *Engine) EffectiveProxy() EffectiveProxy {
	e.mu.RLock()
	cfg := e.cfg.Proxy
	e.mu.RUnlock()
	return resolveProxy(cfg)
}

func (e *Engine) SetPaused(paused bool) {
	e.mu.Lock()
	e.paused = paused
	e.mu.Unlock()
	v := "0"
	if paused {
		v = "1"
	}
	_ = e.store.SetMeta("paused", v)
	e.hub.Broadcast(map[string]any{"type": "overview"})
}

func (e *Engine) Runtime(id string) RepoRuntime {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if rt := e.runtime[id]; rt != nil {
		cp := *rt
		return cp
	}
	return RepoRuntime{}
}

func (e *Engine) LogsFor(id string) *LogRing {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.logs[id]
	if r == nil {
		r = &LogRing{}
		e.logs[id] = r
	}
	return r
}

func (e *Engine) LogLines(id string) []string { return e.LogsFor(id).Lines() }

func (e *Engine) logf(repoID, format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...)
	e.LogsFor(repoID).Add(line)
	e.hub.Broadcast(map[string]any{"type": "log", "repo": repoID, "line": line})
	if e.Console != nil {
		e.Console("[%s] %s", repoID, line)
	}
}

func (e *Engine) setActivity(repoID, act string) {
	e.mu.Lock()
	if rt := e.runtime[repoID]; rt != nil {
		rt.Activity = act
	}
	e.mu.Unlock()
}

// ---------------------------------------------------------------------------
// 调度：按仓库串行 + 全局并发上限 + 失败退避重试 + 定时全量对账
// ---------------------------------------------------------------------------

func triggerLabel(t string) string {
	switch t {
	case "manual":
		return "手动"
	case "schedule":
		return "定时对账"
	case "start":
		return "启动同步"
	case "retry":
		return "自动重试"
	case "pending":
		return "排队补跑"
	case "resolve":
		return "冲突处理"
	}
	return t
}

func retryBackoff(attempt int) time.Duration {
	d := 5 * time.Second
	for i := 1; i < attempt && i < 6; i++ {
		d *= 2
	}
	if d > time.Minute {
		d = time.Minute
	}
	return d
}

func (e *Engine) acquire() bool {
	select {
	case e.sem <- struct{}{}:
		return true
	case <-e.stopCh:
		return false
	}
}

func (e *Engine) release() {
	select {
	case <-e.sem:
	default:
	}
}

// Enqueue 触发某个仓库的同步。同一仓库正在跑时只记一个“待补跑”，不会并发操作同一镜像。
func (e *Engine) Enqueue(repoID, trigger string) bool {
	e.mu.Lock()
	rt := e.runtime[repoID]
	if rt == nil {
		e.mu.Unlock()
		return false
	}
	if rt.Running {
		rt.Pending = true
		e.mu.Unlock()
		return true
	}
	rt.Running = true
	rt.Pending = false
	rt.NextRetry = ""
	rt.Activity = "准备"
	e.mu.Unlock()
	e.hub.Broadcast(map[string]any{"type": "repo", "id": repoID})

	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		trig := trigger
		for {
			if !e.acquire() {
				e.mu.Lock()
				if rt := e.runtime[repoID]; rt != nil {
					rt.Running = false
				}
				e.mu.Unlock()
				return
			}
			run := e.SyncNow(context.Background(), repoID, trig)
			e.release()

			var retryAfter time.Duration
			e.mu.Lock()
			rt := e.runtime[repoID]
			if rt == nil {
				e.mu.Unlock()
				return
			}
			if run.Status == "failed" {
				if rt.Attempts < e.cfg.Sync.RetryMax {
					rt.Attempts++
					retryAfter = retryBackoff(rt.Attempts)
					rt.NextRetry = time.Now().Add(retryAfter).Format(time.RFC3339)
				} else {
					rt.Attempts = 0
				}
			} else {
				rt.Attempts = 0
			}
			if rt.Pending {
				rt.Pending = false
				trig = "pending"
				e.mu.Unlock()
				continue
			}
			rt.Running = false
			rt.Activity = ""
			e.mu.Unlock()
			e.hub.Broadcast(map[string]any{"type": "repo", "id": repoID})
			if retryAfter > 0 {
				time.AfterFunc(retryAfter, func() { e.Enqueue(repoID, "retry") })
			}
			return
		}
	}()
	return true
}

func (e *Engine) Start() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		time.AfterFunc(1200*time.Millisecond, func() { e.reconcile("start") })
		for {
			e.mu.RLock()
			d := reconcileInterval(e.cfg)
			e.mu.RUnlock()
			select {
			case <-e.stopCh:
				return
			case <-time.After(d):
				e.reconcile("schedule")
			}
		}
	}()
}

func (e *Engine) Stop() {
	e.stopOnce.Do(func() { close(e.stopCh) })
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
	}
}

func (e *Engine) reconcile(trigger string) {
	e.mu.Lock()
	paused := e.paused
	if !paused {
		e.lastReconcile = time.Now()
	}
	e.mu.Unlock()
	if paused {
		return
	}
	for _, r := range e.Repos() {
		if r.Enabled {
			e.Enqueue(r.ID, trigger)
		}
	}
	e.hub.Broadcast(map[string]any{"type": "overview"})
}

func (e *Engine) finishRun(repoID string, run *RunRecord) {
	_ = e.store.SaveRun(run)
	e.mu.Lock()
	if rt := e.runtime[repoID]; rt != nil {
		rt.LastRun = run
		rt.Activity = ""
	}
	e.mu.Unlock()
	e.hub.Broadcast(map[string]any{"type": "repo", "id": repoID})
	e.hub.Broadcast(map[string]any{"type": "overview"})
}

// ---------------------------------------------------------------------------
// 单次同步
// ---------------------------------------------------------------------------

type pushOp struct {
	Ref    string
	Kind   string // create | update | force | delete
	SrcSHA string
	TgtSHA string // 期望的目标端旧值（--force-with-lease 用）
	Reason string
}

type runner struct {
	e      *Engine
	ctx    context.Context
	repoID string
	tokens []string
	logf   func(format string, args ...any)
}

var gitBaseArgs = []string{"-c", "core.quotepath=false", "-c", "credential.helper=", "-c", "core.autocrlf=false"}

// git 执行一条 git 命令；label 为空时不打日志（用于 config 之类的杂活）。
func (r *runner) git(dir, label string, timeout time.Duration, args ...string) (string, string, error) {
	if r.ctx.Err() != nil {
		return "", "", r.ctx.Err()
	}
	if label != "" {
		r.e.setActivity(r.repoID, label)
	}
	cctx, cancel := context.WithTimeout(r.ctx, timeout)
	defer cancel()
	// 代理：system / manual 模式把 http.proxy 注入到每条 git 命令，并告诉 libcurl 哪些地址直连
	px := r.e.EffectiveProxy()
	full := append([]string{}, gitBaseArgs...)
	full = append(full, px.gitConfigArgs()...)
	full = append(full, args...)
	cmd := exec.CommandContext(cctx, r.e.git.Bin, full...)
	if dir != "" {
		cmd.Dir = dir
	}
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "LC_ALL=C")
	env = append(env, px.env()...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	start := time.Now()
	err := cmd.Run()
	stdout := sanitize(out.String(), r.tokens)
	stderr := sanitize(errb.String(), r.tokens)
	took := time.Since(start)
	if err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("超时（%s）", timeout)
		}
		if label != "" {
			r.logf("  ! %s 失败（%.1fs）%s", label, took.Seconds(), tailErr(stderr))
		}
		return stdout, stderr, err
	}
	if label != "" {
		r.logf("  · %s（%.1fs）", label, took.Seconds())
	}
	return stdout, stderr, nil
}

func tailErr(stderr string) string {
	t := strings.TrimSpace(stderr)
	if t == "" {
		return ""
	}
	lines := []string{}
	for _, ln := range strings.Split(t, "\n") {
		ln = strings.TrimSpace(ln)
		if ln != "" {
			lines = append(lines, ln)
		}
	}
	if len(lines) > 2 {
		lines = lines[len(lines)-2:]
	}
	return "：" + strings.Join(lines, " | ")
}

func (r *runner) lsRemote(url, label, side string) (map[string]string, error) {
	out, se, err := r.git("", label, 2*time.Minute, "ls-remote", "--heads", "--tags", url)
	if err != nil {
		return nil, errors.New(withHint(gitErrText(se, err), errorHint(se, side)))
	}
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		ref := strings.TrimSpace(parts[1])
		if strings.HasSuffix(ref, "^{}") {
			continue
		}
		refs[ref] = strings.TrimSpace(parts[0])
	}
	return refs, nil
}

func (r *runner) isAncestor(dir, oldSHA, newSHA string) bool {
	_, _, err := r.git(dir, "", time.Minute, "merge-base", "--is-ancestor", oldSHA, newSHA)
	return err == nil
}

func parseForEachRef(out string) map[string]string {
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " ", 2)
		if len(parts) != 2 {
			continue
		}
		refs[strings.TrimSpace(parts[1])] = strings.TrimSpace(parts[0])
	}
	return refs
}

// resolveEffectiveToken 决定一条 endpoint 最终使用哪个令牌：
// 仓库自己填了（不管能不能解密）就只用它；没填才回落到默认令牌。
// from 取值 repo / default / ""，用来在界面和日志里说明令牌来源。
func resolveEffectiveToken(own, def string) (plain, from string) {
	if strings.TrimSpace(own) != "" {
		return DecryptToken(own), "repo"
	}
	if strings.TrimSpace(def) != "" {
		if t := DecryptToken(def); t != "" {
			return t, "default"
		}
	}
	return "", ""
}

func (e *Engine) secretsOf(repo *RepoConfig) repoSecrets {
	e.mu.RLock()
	def := e.cfg.DefaultTokens
	e.mu.RUnlock()
	src, srcFrom := resolveEffectiveToken(repo.Source.Token, def.Source)
	tgt, tgtFrom := resolveEffectiveToken(repo.Target.Token, def.Target)
	return repoSecrets{
		source:       src,
		target:       tgt,
		sourceFrom:   srcFrom,
		targetFrom:   tgtFrom,
		defSourceSet: strings.TrimSpace(def.Source) != "",
		defTargetSet: strings.TrimSpace(def.Target) != "",
	}
}

type repoSecrets struct {
	source, target             string
	sourceFrom, targetFrom     string
	defSourceSet, defTargetSet bool
}

// DefaultToken 返回默认令牌明文（side 取 source / target），没有或解不开时返回空串。
func (e *Engine) DefaultToken(side string) string {
	e.mu.RLock()
	def := e.cfg.DefaultTokens
	e.mu.RUnlock()
	if side == "source" {
		return DecryptToken(def.Source)
	}
	return DecryptToken(def.Target)
}

// DefaultTokenFlags 只暴露“有没有设置”，不泄露内容。
func (e *Engine) DefaultTokenFlags() DefaultTokenFlags {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return DefaultTokenFlags{
		Source: strings.TrimSpace(e.cfg.DefaultTokens.Source) != "",
		Target: strings.TrimSpace(e.cfg.DefaultTokens.Target) != "",
	}
}

type DefaultTokenFlags struct {
	Source bool `json:"source"`
	Target bool `json:"target"`
}

// validateToken 拦住从网页复制时常见的空白字符；token 本身不允许含空白。
func validateToken(t string) error {
	if len(t) > 4096 {
		return errors.New("令牌过长")
	}
	for _, r := range t {
		if r <= ' ' || r == 0x7f {
			return errors.New("令牌里不能包含空格或换行")
		}
	}
	return nil
}

func skipCIFor(repo *RepoConfig, tgtURL string) bool {
	switch repo.Policy.SkipCI {
	case "on":
		return true
	case "off":
		return false
	}
	return providerKind(tgtURL) == "gitlab"
}

func sortedRefKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedStateKeys(m map[string]RefState) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func summarizeRun(run *RunRecord, confs int) string {
	if run.Created+run.Updated+run.Deleted == 0 && confs == 0 {
		return "已是最新，无需推送"
	}
	var parts []string
	if run.Created > 0 {
		parts = append(parts, fmt.Sprintf("新建 %d", run.Created))
	}
	if run.Updated > 0 {
		parts = append(parts, fmt.Sprintf("更新 %d", run.Updated))
	}
	if run.Deleted > 0 {
		parts = append(parts, fmt.Sprintf("删除 %d", run.Deleted))
	}
	s := ""
	if len(parts) > 0 {
		s = "已推送 ref：" + strings.Join(parts, "、")
	}
	if confs > 0 {
		if s != "" {
			s += "；"
		}
		s += fmt.Sprintf("发现 %d 个冲突待处理", confs)
	}
	return s
}

func (e *Engine) initMirror(repoID, mirror, srcURL, srcAuth string, r *runner) error {
	if err := os.MkdirAll(filepath.Dir(mirror), 0o755); err != nil {
		return fmt.Errorf("创建镜像目录失败：%v", err)
	}
	if _, se, err := r.git("", "初始化本地裸仓库", time.Minute, "init", "--bare", "--quiet", mirror); err != nil {
		return fmt.Errorf("初始化镜像失败：%s", gitErrText(se, err))
	}
	for _, kv := range [][2]string{{"core.longpaths", "true"}, {"core.autocrlf", "false"}, {"gc.auto", "0"}} {
		_, _, _ = r.git(mirror, "", 30*time.Second, "config", kv[0], kv[1])
	}
	if _, se, err := r.git(mirror, "", 30*time.Second, "remote", "add", "origin", srcURL); err != nil {
		return fmt.Errorf("配置镜像源失败：%s", gitErrText(se, err))
	}
	if _, se, err := r.git(mirror, "", 30*time.Second, "config", "--replace-all", "remote.origin.fetch", "+refs/heads/*:refs/heads/*"); err != nil {
		return fmt.Errorf("配置镜像抓取规则失败：%s", gitErrText(se, err))
	}
	if _, se, err := r.git(mirror, "", 30*time.Second, "config", "--add", "remote.origin.fetch", "+refs/tags/*:refs/tags/*"); err != nil {
		return fmt.Errorf("配置镜像抓取规则失败：%s", gitErrText(se, err))
	}
	return e.fetchMirror(mirror, srcURL, srcAuth, r)
}

func (e *Engine) fetchMirror(mirror, srcURL, srcAuth string, r *runner) error {
	_, _, _ = r.git(mirror, "", 30*time.Second, "remote", "set-url", "origin", srcAuth)
	_, se, err := r.git(mirror, "拉取源仓库（fetch --prune）", 15*time.Minute, "fetch", "--prune", "--prune-tags", "--quiet", "origin")
	// 无论成败都把 token 从镜像配置里抹掉，避免落盘
	_, _, _ = r.git(mirror, "", 30*time.Second, "remote", "set-url", "origin", srcURL)
	if err != nil {
		return fmt.Errorf("拉取源仓库失败：%s", withHint(gitErrText(se, err), errorHint(se, "源仓库")))
	}
	return nil
}

// SyncNow 执行一次完整的同步：拉镜像 → 三方比对 → 原子推送 → 落盘基线。
// 它是幂等的：失败后用同样的状态再跑一次即可，不会因为“上次半途而废”而错乱。
func (e *Engine) SyncNow(ctx context.Context, repoID, trigger string) *RunRecord {
	start := time.Now()
	run := &RunRecord{
		ID:        fmt.Sprintf("%d", start.UnixNano()),
		RepoID:    repoID,
		Trigger:   trigger,
		StartedAt: start.Format(time.RFC3339),
	}
	finish := func() *RunRecord {
		run.EndedAt = time.Now().Format(time.RFC3339)
		run.DurationMs = time.Since(start).Milliseconds()
		e.finishRun(repoID, run)
		return run
	}
	fail := func(msg string) *RunRecord {
		run.Status = "failed"
		run.Error = msg
		e.logf(repoID, "失败：%s", msg)
		return finish()
	}

	repo := e.Repo(repoID)
	if repo == nil {
		run.Status = "failed"
		run.Error = "仓库不存在"
		return finish()
	}
	sec := e.secretsOf(repo)
	var tokens []string
	if sec.source != "" {
		tokens = append(tokens, sec.source)
	}
	if sec.target != "" {
		tokens = append(tokens, sec.target)
	}
	if repo.Source.Token != "" && sec.source == "" {
		e.logf(repoID, "警告：源仓库令牌无法解密（可能更换了运行账户），请重新填写")
	} else if repo.Source.Token == "" && sec.defSourceSet && sec.source == "" {
		e.logf(repoID, "警告：默认源令牌无法解密（可能更换了运行账户），请到「设置 → 默认访问令牌」重新填写")
	}
	if repo.Target.Token != "" && sec.target == "" {
		e.logf(repoID, "警告：目标仓库令牌无法解密（可能更换了运行账户），请重新填写")
	} else if repo.Target.Token == "" && sec.defTargetSet && sec.target == "" {
		e.logf(repoID, "警告：默认目标令牌无法解密（可能更换了运行账户），请到「设置 → 默认访问令牌」重新填写")
	}

	srcURL, tgtURL := strings.TrimSpace(repo.Source.URL), strings.TrimSpace(repo.Target.URL)
	srcAuth := authURL(srcURL, sec.source, providerKind(srcURL), repo.Source.Username)
	tgtAuth := authURL(tgtURL, sec.target, providerKind(tgtURL), repo.Target.Username)
	mirror := e.MirrorDir(repoID)

	r := &runner{e: e, ctx: ctx, repoID: repoID, tokens: tokens, logf: func(f string, a ...any) { e.logf(repoID, f, a...) }}
	e.logf(repoID, "开始同步（%s）", triggerLabel(trigger))
	e.logf(repoID, "网络：%s", e.EffectiveProxy().Desc())
	if sec.sourceFrom == "default" || sec.targetFrom == "default" {
		parts := []string{}
		if sec.sourceFrom == "default" {
			parts = append(parts, "源仓库用默认令牌")
		}
		if sec.targetFrom == "default" {
			parts = append(parts, "目标仓库用默认令牌")
		}
		e.logf(repoID, "令牌：%s", strings.Join(parts, "，"))
	}
	if low := strings.ToLower(tgtURL); sec.target == "" && (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) {
		e.logf(repoID, "提示：目标仓库未填写访问令牌，也没有设置默认令牌；如果目标不允许匿名推送，会在推送时因认证失败（编辑 → 目标仓库令牌，或到「设置 → 默认访问令牌」配置）")
	}

	// 1) 本地镜像：首次初始化，之后只做增量 fetch
	if _, err := os.Stat(mirror); err != nil {
		e.logf(repoID, "首次同步，初始化本地镜像 …")
		if err := e.initMirror(repoID, mirror, srcURL, srcAuth, r); err != nil {
			return fail(err.Error())
		}
	} else if err := e.fetchMirror(mirror, srcURL, srcAuth, r); err != nil {
		return fail(err.Error())
	}

	// 2) 源端 ref（来自刚 fetch 完的镜像，不再多走一趟网络）
	out, _, err := r.git(mirror, "", 2*time.Minute, "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads", "refs/tags")
	if err != nil {
		return fail("读取镜像中的 ref 失败")
	}
	filtered := map[string]string{}
	for ref, sha := range parseForEachRef(out) {
		if repo.MatchRef(ref) {
			filtered[ref] = sha
		}
	}
	e.logf(repoID, "源仓库符合规则的 ref：%d 个", len(filtered))

	// 3) 目标端 ref
	tgtRefs, err := r.lsRemote(tgtAuth, "读取目标仓库 ref", "目标仓库")
	if err != nil {
		return fail("读取目标仓库失败：" + err.Error())
	}
	e.logf(repoID, "目标仓库现有 ref：%d 个", len(tgtRefs))

	// 4) 三方比对
	state, _ := e.store.ListRefs(repoID)
	confs, _ := e.store.ListConflicts(repoID)
	now := nowStr()

	var ops []pushOp
	newStates := map[string]RefState{}
	var delStates []string
	saveConfs := map[string]Conflict{}
	delConfSet := map[string]bool{}
	markDelConf := func(ref string) { delConfSet[ref] = true }

	// decide 决定一条冲突记录的去向：首次/新冲突 → open；之前忽略过且没变化 → ignore；之前选了覆盖 → force
	decide := func(ref, src, tgt, base, kind, msg string) string {
		if prev, ok := confs[ref]; ok && prev.Kind == kind && prev.SourceSHA == src && prev.TargetSHA == tgt {
			switch prev.Status {
			case "ignored":
				return "ignore"
			case "overwrite":
				return "force"
			}
			msg = prev.Message
		}
		c := Conflict{Ref: ref, SourceSHA: src, TargetSHA: tgt, BaseSHA: base, Kind: kind, Message: msg, Status: "open", DetectedAt: now}
		if prev, ok := confs[ref]; ok && prev.Kind == kind && prev.SourceSHA == src && prev.TargetSHA == tgt && prev.DetectedAt != "" {
			c.DetectedAt = prev.DetectedAt
		}
		saveConfs[ref] = c
		return "open"
	}

	for _, ref := range sortedRefKeys(filtered) {
		src := filtered[ref]
		tgt, tgtExists := tgtRefs[ref]
		rs, had := state[ref]
		isTag := strings.HasPrefix(ref, "refs/tags/")

		// 源、目标、基线三者完全一致 → 无事可做
		if had && rs.SourceSHA == src && tgt == rs.TargetSHA {
			markDelConf(ref)
			continue
		}
		// 目标没有这条 ref → 直接新建
		if !tgtExists {
			ops = append(ops, pushOp{Ref: ref, Kind: "create", SrcSHA: src, Reason: "新建"})
			continue
		}
		if !had {
			if tgt == src {
				newStates[ref] = RefState{SourceSHA: src, TargetSHA: src, SyncedAt: now}
				e.logf(repoID, "%s 目标端已有一致内容，直接记录基线", ref)
				markDelConf(ref)
				continue
			}
			if dec := decide(ref, src, tgt, "", "first_sync", "首次同步：目标端已存在内容不同的同名 ref"); dec == "force" {
				ops = append(ops, pushOp{Ref: ref, Kind: "force", SrcSHA: src, TgtSHA: tgt, Reason: "覆盖"})
			}
			continue
		}
		// 目标自上次写入后没被动过 → 可以安全更新（含源端 force push 的情况）
		if tgt == rs.TargetSHA {
			if isTag && rs.SourceSHA != src {
				if repo.Policy.RewriteTag == "overwrite" {
					ops = append(ops, pushOp{Ref: ref, Kind: "force", SrcSHA: src, TgtSHA: tgt, Reason: "覆盖 tag"})
				} else if dec := decide(ref, src, tgt, rs.SourceSHA, "tag_rewrite", "源端同名 tag 指向了不同的 commit"); dec == "force" {
					ops = append(ops, pushOp{Ref: ref, Kind: "force", SrcSHA: src, TgtSHA: tgt, Reason: "覆盖 tag"})
				}
				continue
			}
			if !isTag && repo.Policy.ForcePush == "reject" && rs.SourceSHA != src {
				if !r.isAncestor(mirror, rs.SourceSHA, src) {
					if dec := decide(ref, src, tgt, rs.SourceSHA, "force_push", "源端重写了历史（非快进更新），按策略拒绝"); dec == "force" {
						ops = append(ops, pushOp{Ref: ref, Kind: "force", SrcSHA: src, TgtSHA: tgt, Reason: "覆盖"})
					}
					continue
				}
			}
			ops = append(ops, pushOp{Ref: ref, Kind: "update", SrcSHA: src, TgtSHA: tgt, Reason: "更新"})
			continue
		}
		// 目标被直接改过：冲突
		if repo.Policy.OnConflict == "overwrite" {
			markDelConf(ref)
			ops = append(ops, pushOp{Ref: ref, Kind: "force", SrcSHA: src, TgtSHA: tgt, Reason: "覆盖"})
			continue
		}
		if dec := decide(ref, src, tgt, rs.TargetSHA, "diverged", "目标端 ref 被直接改动，与上次同步的基线不一致"); dec == "force" {
			ops = append(ops, pushOp{Ref: ref, Kind: "force", SrcSHA: src, TgtSHA: tgt, Reason: "覆盖"})
		}
	}

	// 5) 源端已删除的 ref
	for _, ref := range sortedStateKeys(state) {
		if _, still := filtered[ref]; still {
			continue
		}
		if !repo.MatchRef(ref) {
			continue // 只是被 exclude 规则挡住了，不动目标
		}
		rs := state[ref]
		tgt, tgtExists := tgtRefs[ref]
		if !tgtExists {
			delStates = append(delStates, ref)
			markDelConf(ref)
			continue
		}
		if !repo.Policy.PropagateDelete {
			continue
		}
		if tgt == rs.TargetSHA {
			ops = append(ops, pushOp{Ref: ref, Kind: "delete", TgtSHA: tgt, Reason: "删除"})
			continue
		}
		if repo.Policy.OnConflict == "overwrite" {
			markDelConf(ref)
			ops = append(ops, pushOp{Ref: ref, Kind: "delete", TgtSHA: tgt, Reason: "删除"})
			continue
		}
		if dec := decide(ref, "", tgt, rs.SourceSHA, "delete", "源端已删除该 ref，但目标端被改动，未自动删除"); dec == "force" {
			ops = append(ops, pushOp{Ref: ref, Kind: "delete", TgtSHA: tgt, Reason: "删除"})
		}
	}

	// 6) 一次性原子推送
	if len(ops) > 0 {
		args := []string{"push", "--atomic", "--porcelain"}
		var specs, descs []string
		for _, op := range ops {
			if op.Kind != "create" {
				args = append(args, "--force-with-lease="+op.Ref+":"+op.TgtSHA)
			}
			if op.Kind == "delete" {
				specs = append(specs, ":"+op.Ref)
			} else {
				specs = append(specs, op.Ref+":"+op.Ref)
			}
			t := ""
			if op.SrcSHA != "" {
				t = " " + shortSHA(op.SrcSHA)
			}
			descs = append(descs, fmt.Sprintf("%s %s%s", op.Reason, op.Ref, t))
		}
		if skipCIFor(repo, tgtURL) {
			args = append(args, "-o", "ci.skip")
		}
		args = append(args, tgtAuth)
		args = append(args, specs...)
		e.logf(repoID, "推送计划：%s", strings.Join(descs, "；"))
		_, se, perr := r.git(mirror, fmt.Sprintf("原子推送 %d 个 ref", len(ops)), 20*time.Minute, args...)
		if perr != nil {
			// 推送失败：基线不动，但把已识别的冲突先落盘，界面可见
			_ = e.store.ApplyState(repoID, nil, nil, saveConfs, diffConfKeys(delConfSet, saveConfs))
			run.Conflicts = len(saveConfs)
			return fail("推送失败：" + withHint(gitErrText(se, perr), errorHint(se, "目标仓库")))
		}
	}

	// 7) 成功后更新基线
	for _, op := range ops {
		if op.Kind == "delete" {
			delStates = append(delStates, op.Ref)
			run.Deleted++
		} else {
			newStates[op.Ref] = RefState{SourceSHA: op.SrcSHA, TargetSHA: op.SrcSHA, SyncedAt: now}
			if op.Kind == "create" {
				run.Created++
			} else {
				run.Updated++
			}
		}
		// 已推送就说明冲突已解决或不存在
		delete(saveConfs, op.Ref)
		markDelConf(op.Ref)
	}
	if err := e.store.ApplyState(repoID, newStates, delStates, saveConfs, diffConfKeys(delConfSet, saveConfs)); err != nil {
		return fail("写入状态库失败：" + err.Error())
	}

	run.Conflicts = len(saveConfs)
	run.Status = "success"
	run.Summary = summarizeRun(run, len(saveConfs))
	e.logf(repoID, "完成：%s（耗时 %s）", run.Summary, formatDuration(time.Since(start).Milliseconds()))
	return finish()
}

func diffConfKeys(del map[string]bool, save map[string]Conflict) []string {
	out := []string{}
	for k := range del {
		if _, keep := save[k]; !keep {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
