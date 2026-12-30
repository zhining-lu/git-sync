package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Server struct {
	e       *Engine
	version string
	addr    string
}

func NewServer(e *Engine, version, addr string) *Server {
	return &Server{e: e, version: version, addr: addr}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/overview", s.handleOverview)
	mux.HandleFunc("GET /api/repos", s.handleListRepos)
	mux.HandleFunc("POST /api/repos", s.handleCreateRepo)
	mux.HandleFunc("GET /api/repos/{id}", s.handleGetRepo)
	mux.HandleFunc("PUT /api/repos/{id}", s.handleUpdateRepo)
	mux.HandleFunc("DELETE /api/repos/{id}", s.handleDeleteRepo)
	mux.HandleFunc("POST /api/repos/{id}/sync", s.handleSync)
	mux.HandleFunc("POST /api/repos/{id}/conflicts/resolve", s.handleResolve)
	mux.HandleFunc("GET /api/repos/{id}/log", s.handleLog)
	mux.HandleFunc("POST /api/test", s.handleTest)
	mux.HandleFunc("POST /api/pause", s.handlePause)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	mux.HandleFunc("GET /api/events", s.handleEvents)

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	}))
	return mux
}

// ---------------------------------------------------------------------------
// JSON 工具
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return errors.New("请求内容解析失败")
	}
	return nil
}

// ---------------------------------------------------------------------------
// 视图模型
// ---------------------------------------------------------------------------

type repoView struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Enabled         bool       `json:"enabled"`
	SourceURL       string     `json:"source_url"`
	TargetURL       string     `json:"target_url"`
	SourceHost      string     `json:"source_host"`
	TargetHost      string     `json:"target_host"`
	HasSourceToken  bool       `json:"has_source_token"`
	HasTargetToken  bool       `json:"has_target_token"`
	SourceTokenFrom string     `json:"source_token_source"` // repo | default | ""
	TargetTokenFrom string     `json:"target_token_source"` // repo | default | ""
	SourceUsername  string     `json:"source_username"`
	TargetUsername  string     `json:"target_username"`
	Include         []string   `json:"include"`
	Exclude         []string   `json:"exclude"`
	Policy          Policy     `json:"policy"`
	Status          string     `json:"status"`
	Conflicts       int        `json:"conflicts"`
	OpenConflicts   []Conflict `json:"open_conflicts"`
	RefCount        int        `json:"ref_count"`
	Running         bool       `json:"running"`
	Pending         bool       `json:"pending"`
	Activity        string     `json:"activity"`
	NextRetry       string     `json:"next_retry,omitempty"`
	LastRun         *RunRecord `json:"last_run"`
	LastSyncedAt    string     `json:"last_synced_at"`
}

type refView struct {
	Ref       string    `json:"ref"`
	SourceSHA string    `json:"source_sha"`
	TargetSHA string    `json:"target_sha"`
	SyncedAt  string    `json:"synced_at"`
	Conflict  *Conflict `json:"conflict,omitempty"`
}

type repoDetail struct {
	repoView
	AllConflicts []Conflict  `json:"all_conflicts"`
	Refs         []refView   `json:"refs"`
	Runs         []RunRecord `json:"runs"`
	MirrorDir    string      `json:"mirror_dir"`
	Logs         []string    `json:"logs"`
}

func statusOf(v *repoView) string {
	if v.Running {
		return "syncing"
	}
	if v.Conflicts > 0 {
		return "conflict"
	}
	if v.LastRun == nil {
		return "idle"
	}
	if v.LastRun.Status == "failed" {
		return "failed"
	}
	return "ok"
}

func (s *Server) buildView(repo *RepoConfig) repoView {
	def := s.e.DefaultTokenFlags()
	srcFrom, tgtFrom := "", ""
	if repo.Source.Token != "" {
		srcFrom = "repo"
	} else if def.Source {
		srcFrom = "default"
	}
	if repo.Target.Token != "" {
		tgtFrom = "repo"
	} else if def.Target {
		tgtFrom = "default"
	}
	v := repoView{
		ID:              repo.ID,
		Name:            repo.Name,
		Enabled:         repo.Enabled,
		SourceURL:       scrubURL(repo.Source.URL),
		TargetURL:       scrubURL(repo.Target.URL),
		SourceHost:      hostOf(repo.Source.URL),
		TargetHost:      hostOf(repo.Target.URL),
		HasSourceToken:  repo.Source.Token != "",
		HasTargetToken:  repo.Target.Token != "",
		SourceTokenFrom: srcFrom,
		TargetTokenFrom: tgtFrom,
		SourceUsername:  repo.Source.Username,
		TargetUsername:  repo.Target.Username,
		Include:         repo.Refs.Include,
		Exclude:         repo.Refs.Exclude,
		Policy:          repo.Policy,
		OpenConflicts:   []Conflict{},
	}
	if v.Include == nil {
		v.Include = []string{}
	}
	if v.Exclude == nil {
		v.Exclude = []string{}
	}
	refs, _ := s.e.store.ListRefs(repo.ID)
	v.RefCount = len(refs)
	var last string
	for _, rs := range refs {
		if rs.SyncedAt > last {
			last = rs.SyncedAt
		}
	}
	v.LastSyncedAt = last

	confs, _ := s.e.store.ListConflicts(repo.ID)
	for _, c := range confs {
		if c.Status == "" || c.Status == "open" {
			v.OpenConflicts = append(v.OpenConflicts, c)
		}
	}
	sort.Slice(v.OpenConflicts, func(i, j int) bool { return v.OpenConflicts[i].Ref < v.OpenConflicts[j].Ref })
	v.Conflicts = len(v.OpenConflicts)

	rt := s.e.Runtime(repo.ID)
	v.Running = rt.Running
	v.Pending = rt.Pending
	v.Activity = rt.Activity
	v.LastRun = rt.LastRun
	v.NextRetry = rt.NextRetry
	v.Status = statusOf(&v)
	return v
}

func (s *Server) buildDetail(repo *RepoConfig) *repoDetail {
	d := &repoDetail{
		repoView:  s.buildView(repo),
		MirrorDir: s.e.MirrorDir(repo.ID),
		Runs:      s.e.store.ListRuns(repo.ID, 20),
		Logs:      s.e.LogLines(repo.ID),
	}
	if d.Runs == nil {
		d.Runs = []RunRecord{}
	}
	if d.Logs == nil {
		d.Logs = []string{}
	}
	confs, _ := s.e.store.ListConflicts(repo.ID)
	d.AllConflicts = make([]Conflict, 0, len(confs))
	for _, c := range confs {
		d.AllConflicts = append(d.AllConflicts, c)
	}
	sort.Slice(d.AllConflicts, func(i, j int) bool { return d.AllConflicts[i].Ref < d.AllConflicts[j].Ref })

	state, _ := s.e.store.ListRefs(repo.ID)
	refs := make([]refView, 0, len(state)+len(confs))
	for ref, st := range state {
		rv := refView{Ref: ref, SourceSHA: st.SourceSHA, TargetSHA: st.TargetSHA, SyncedAt: st.SyncedAt}
		if c, ok := confs[ref]; ok {
			cc := c
			rv.Conflict = &cc
		}
		refs = append(refs, rv)
	}
	for ref, c := range confs {
		if _, ok := state[ref]; ok {
			continue
		}
		cc := c
		refs = append(refs, refView{Ref: ref, SourceSHA: c.SourceSHA, TargetSHA: c.TargetSHA, Conflict: &cc})
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Ref < refs[j].Ref })
	d.Refs = refs
	return d
}

// ---------------------------------------------------------------------------
// handlers
// ---------------------------------------------------------------------------

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	every, maxConc, retryMax := s.e.SyncSettings()
	repos := s.e.Repos()
	confCount := 0
	for _, repo := range repos {
		cs, _ := s.e.store.ListConflicts(repo.ID)
		for _, c := range cs {
			if c.Status == "" || c.Status == "open" {
				confCount++
			}
		}
	}
	last := ""
	if t := s.e.LastReconcile(); !t.IsZero() {
		last = t.Format(time.RFC3339)
	}
	writeJSON(w, 200, map[string]any{
		"version":         s.version,
		"addr":            s.addr,
		"data_dir":        s.e.DataDir(),
		"paused":          s.e.Paused(),
		"last_reconcile":  last,
		"repo_count":      len(repos),
		"conflict_count":  confCount,
		"ref_count":       s.e.store.CountAllRefs(),
		"reconcile_every": every,
		"max_concurrent":  maxConc,
		"retry_max":       retryMax,
		"proxy":           s.e.EffectiveProxy(),
		"git":             s.e.git,
		"default_tokens":  s.e.DefaultTokenFlags(),
		"theme":           s.e.Theme(),
	})
}

func (s *Server) handleListRepos(w http.ResponseWriter, r *http.Request) {
	repos := s.e.Repos()
	views := make([]repoView, 0, len(repos))
	for _, repo := range repos {
		views = append(views, s.buildView(repo))
	}
	writeJSON(w, 200, views)
}

func (s *Server) handleGetRepo(w http.ResponseWriter, r *http.Request) {
	repo := s.e.Repo(r.PathValue("id"))
	if repo == nil {
		writeErr(w, 404, "仓库不存在")
		return
	}
	writeJSON(w, 200, s.buildDetail(repo))
}

type endpointInput struct {
	URL        string `json:"url"`
	Token      string `json:"token"`
	ClearToken bool   `json:"clear_token"`
	Username   string `json:"username"`
}

type repoInput struct {
	Name    string        `json:"name"`
	Enabled *bool         `json:"enabled"`
	Source  endpointInput `json:"source"`
	Target  endpointInput `json:"target"`
	Refs    RefsConfig    `json:"refs"`
	Policy  Policy        `json:"policy"`
}

func cleanPatterns(in []string) []string {
	out := []string{}
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func validateUsername(u, label string) error {
	if u == "" {
		return nil
	}
	if len(u) > 256 {
		return fmt.Errorf("%s过长", label)
	}
	if strings.ContainsAny(u, " \t\r\n") || strings.ContainsRune(u, 0) {
		return fmt.Errorf("%s里不能包含空格或换行", label)
	}
	return nil
}

func validateRepoURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return errors.New("地址不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return errors.New("地址里不能包含空白字符")
	}
	if strings.HasPrefix(s, "git@") || strings.Contains(s, "://") {
		return nil
	}
	if filepath.IsAbs(s) || strings.HasPrefix(s, ".") {
		return nil
	}
	return errors.New("地址需为 https:// 、ssh:// 、git@host:path 或本地路径")
}

func buildRepoFromInput(in repoInput, existing *RepoConfig) (*RepoConfig, error) {
	if err := validateRepoURL(in.Source.URL); err != nil {
		return nil, fmt.Errorf("源仓库地址：%s", err.Error())
	}
	if err := validateRepoURL(in.Target.URL); err != nil {
		return nil, fmt.Errorf("目标仓库地址：%s", err.Error())
	}
	rc := &RepoConfig{Name: strings.TrimSpace(in.Name), Enabled: true}
	if in.Enabled != nil {
		rc.Enabled = *in.Enabled
	}
	if existing != nil {
		rc.ID = existing.ID
	}
	rc.Source.URL = strings.TrimSpace(in.Source.URL)
	rc.Target.URL = strings.TrimSpace(in.Target.URL)
	rc.Source.Username = strings.TrimSpace(in.Source.Username)
	rc.Target.Username = strings.TrimSpace(in.Target.Username)
	if err := validateUsername(rc.Source.Username, "源仓库认证用户名"); err != nil {
		return nil, err
	}
	if err := validateUsername(rc.Target.Username, "目标仓库认证用户名"); err != nil {
		return nil, err
	}
	rc.Refs = RefsConfig{Include: cleanPatterns(in.Refs.Include), Exclude: cleanPatterns(in.Refs.Exclude)}
	rc.Policy = in.Policy

	applyToken := func(inTok string, clear bool, old, label string) (string, error) {
		if clear {
			return "", nil
		}
		t := strings.TrimSpace(inTok)
		if t == "" || t == "********" {
			return old, nil
		}
		if err := validateToken(t); err != nil {
			return "", fmt.Errorf("%s：%s", label, err.Error())
		}
		return EncryptToken(t)
	}
	var err error
	oldSrc, oldTgt := "", ""
	if existing != nil {
		oldSrc, oldTgt = existing.Source.Token, existing.Target.Token
	}
	if rc.Source.Token, err = applyToken(in.Source.Token, in.Source.ClearToken, oldSrc, "源仓库令牌"); err != nil {
		return nil, fmt.Errorf("保存源仓库令牌失败：%v", err)
	}
	if rc.Target.Token, err = applyToken(in.Target.Token, in.Target.ClearToken, oldTgt, "目标仓库令牌"); err != nil {
		return nil, fmt.Errorf("保存目标仓库令牌失败：%v", err)
	}
	return rc, nil
}

func (s *Server) handleCreateRepo(w http.ResponseWriter, r *http.Request) {
	var in repoInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	rc, err := buildRepoFromInput(in, nil)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	saved, err := s.e.SaveRepo(rc, true)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// 新建后马上跑一次，用户不用等定时对账；未启用的仓库不自动跑
	if saved.Enabled {
		s.e.Enqueue(saved.ID, "manual")
	}
	writeJSON(w, 200, s.buildView(saved))
}

func (s *Server) handleUpdateRepo(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing := s.e.Repo(id)
	if existing == nil {
		writeErr(w, 404, "仓库不存在")
		return
	}
	var in repoInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	rc, err := buildRepoFromInput(in, existing)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	saved, err := s.e.SaveRepo(rc, false)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, s.buildView(saved))
}

func (s *Server) handleDeleteRepo(w http.ResponseWriter, r *http.Request) {
	if err := s.e.DeleteRepo(r.PathValue("id")); err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.e.Repo(id) == nil {
		writeErr(w, 404, "仓库不存在")
		return
	}
	s.e.Enqueue(id, "manual")
	writeJSON(w, 202, map[string]any{"ok": true})
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.e.Repo(id) == nil {
		writeErr(w, 404, "仓库不存在")
		return
	}
	var in struct {
		Ref    string `json:"ref"`
		Action string `json:"action"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	c, ok := s.e.store.GetConflict(id, in.Ref)
	if !ok {
		writeErr(w, 404, "这条冲突已经不存在（可能已同步过）")
		return
	}
	switch in.Action {
	case "ignore":
		c.Status = "ignored"
		if err := s.e.store.PutConflict(id, c); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	case "overwrite":
		c.Status = "overwrite"
		if err := s.e.store.PutConflict(id, c); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		s.e.Enqueue(id, "resolve")
	case "reopen":
		if err := s.e.store.DeleteConflict(id, in.Ref); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		s.e.Enqueue(id, "resolve")
	default:
		writeErr(w, 400, "未知操作")
		return
	}
	s.e.hub.Broadcast(map[string]any{"type": "repo", "id": id})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.e.Repo(id) == nil {
		writeErr(w, 404, "仓库不存在")
		return
	}
	writeJSON(w, 200, map[string]any{"lines": s.e.LogLines(id)})
}

func (s *Server) handleTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL      string `json:"url"`
		Token    string `json:"token"`
		Username string `json:"username"`
		Kind     string `json:"kind"`
		RepoID   string `json:"repo_id"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := validateRepoURL(in.URL); err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	raw := strings.TrimSpace(in.URL)
	side := "目标仓库"
	if in.Kind == "source" || in.Kind == "src" {
		side = "源仓库"
	}
	token := strings.TrimSpace(in.Token)
	if strings.HasPrefix(token, "dpapi:") || token == "********" {
		token = ""
	}
	// 编辑仓库时令牌框留空：沿用已保存的令牌去测试（注意前端 kind 传的是 src / tgt）
	if token == "" && in.RepoID != "" {
		if existing := s.e.Repo(in.RepoID); existing != nil {
			if side == "源仓库" {
				token = DecryptToken(existing.Source.Token)
			} else {
				token = DecryptToken(existing.Target.Token)
			}
		}
	}
	// 令牌优先级：本次填写的 > 该仓库已保存的 > 设置页里的默认令牌
	usedDefault := false
	if token == "" {
		key := "target"
		if side == "源仓库" {
			key = "source"
		}
		if t := s.e.DefaultToken(key); t != "" {
			token = t
			usedDefault = true
		}
	}
	// 认证用户名：输入框填了用它；编辑仓库时留空则沿用仓库已保存的
	username := strings.TrimSpace(in.Username)
	if username == "" && in.RepoID != "" {
		if existing := s.e.Repo(in.RepoID); existing != nil {
			if side == "源仓库" {
				username = existing.Source.Username
			} else {
				username = existing.Target.Username
			}
		}
	}
	if err := validateUsername(username, "认证用户名"); err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	// 与同步走同一套规则：按地址识别平台选认证用户名，认不出就按 oauth2，
	// 这样「测试连接」的结果才和真实同步一致。
	kind := providerKind(raw)
	u := authURL(raw, token, kind, username)
	rr := &runner{e: s.e, ctx: r.Context(), repoID: "test", tokens: []string{token}, logf: func(string, ...any) {}}
	start := time.Now()
	refs, err := rr.lsRemote(u, "", side)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "message": "连接失败：" + err.Error()})
		return
	}
	heads, tags := 0, 0
	sample := []string{}
	keys := make([]string, 0, len(refs))
	for k := range refs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.HasPrefix(k, "refs/heads/") {
			heads++
		} else if strings.HasPrefix(k, "refs/tags/") {
			tags++
		}
		if len(sample) < 4 {
			sample = append(sample, k)
		}
	}
	msg := fmt.Sprintf("连接成功：%d 个分支，%d 个 tag（%.1fs）", heads, tags, time.Since(start).Seconds())
	if usedDefault {
		msg += "，使用默认令牌"
	}
	writeJSON(w, 200, map[string]any{"ok": true, "message": msg, "heads": heads, "tags": tags, "sample": sample, "used_default_token": usedDefault})
}

func (s *Server) handlePause(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paused bool `json:"paused"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	s.e.SetPaused(in.Paused)
	writeJSON(w, 200, map[string]any{"ok": true, "paused": in.Paused})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	every, maxConc, retryMax := s.e.SyncSettings()
	writeJSON(w, 200, map[string]any{
		"reconcile_every": every,
		"max_concurrent":  maxConc,
		"retry_max":       retryMax,
		"proxy":           s.e.ProxySettings(),
		"default_tokens":  s.e.DefaultTokenFlags(),
		"theme":           s.e.Theme(),
	})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in SettingsInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := s.e.UpdateSettings(in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "当前连接不支持流式推送")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	fl.Flush()

	ch := s.e.hub.Subscribe()
	defer s.e.hub.Unsubscribe(ch)
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}
