package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "0.2.1"

func usage() {
	fmt.Print(`git-sync ` + version + ` — 把 GitHub 的新 commit 同步到 GitLab

用法:
  gitsync.exe                    启动本地服务并打开管理界面（双击就是它）
  gitsync.exe sync               立即同步所有已启用的仓库
  gitsync.exe sync --repo ID     只同步指定仓库
  gitsync.exe version            打印版本

选项:
  --data DIR    数据目录（默认 %LOCALAPPDATA%\git-sync）
  --addr ADDR   监听地址（默认取配置文件，127.0.0.1:8899）
  --no-open     启动后不自动打开浏览器
`)
}

func main() {
	enableUTF8Console()

	fs := flag.NewFlagSet("gitsync", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataFlag := fs.String("data", "", "数据目录")
	addrFlag := fs.String("addr", "", "监听地址")
	noOpen := fs.Bool("no-open", false, "启动后不自动打开浏览器")
	verFlag := fs.Bool("version", false, "显示版本")
	repoFlag := fs.String("repo", "", "sync 时只同步指定仓库")
	fs.Usage = usage
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	cmd := "serve"
	if rest := fs.Args(); len(rest) > 0 {
		cmd = rest[0]
	}
	if *verFlag || cmd == "version" {
		fmt.Println("git-sync", version)
		return
	}
	dataDir := strings.TrimSpace(*dataFlag)
	if dataDir == "" {
		dataDir = defaultDataDir()
	}
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	switch cmd {
	case "serve":
		runServe(dataDir, *addrFlag, !*noOpen)
	case "sync":
		os.Exit(runSync(dataDir, *repoFlag))
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
}

func defaultDataDir() string {
	if v := strings.TrimSpace(os.Getenv("GITSYNC_DATA")); v != "" {
		return v
	}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		return filepath.Join(la, "git-sync")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".git-sync")
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "\n[错误] "+format+"\n\n", args...)
	os.Exit(1)
}

// 让老式 cmd 控制台也能正常显示中文日志（UTF-8 代码页）
func enableUTF8Console() {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	_, _, _ = k32.NewProc("SetConsoleOutputCP").Call(65001)
	_, _, _ = k32.NewProc("SetConsoleCP").Call(65001)
}

func openURL(u string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

func displayAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	if strings.HasPrefix(addr, "0.0.0.0:") {
		return "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	return addr
}

func runServe(dataDir, addrOverride string, open bool) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		fatalf("无法创建数据目录 %s：%v", dataDir, err)
	}
	exeDir := executableDir()
	git := findGit(exeDir)
	if git == nil {
		fatalf("找不到 git.exe。\n请把 MinGit 解压到 %s（保证存在 %s），\n或安装 Git for Windows 并加入 PATH，或用环境变量 GITSYNC_GIT 指定 git.exe 路径。",
			filepath.Join(exeDir, "git"), filepath.Join(exeDir, "git", "cmd", "git.exe"))
	}

	cfgPath := filepath.Join(dataDir, "config.yaml")
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		fatalf("%v", err)
	}
	addr := strings.TrimSpace(addrOverride)
	if addr == "" {
		addr = cfg.Server.Addr
	}

	store, err := OpenStore(filepath.Join(dataDir, "state.db"))
	if err != nil {
		// 状态库被占用：多半是已经有一个实例在跑，直接把界面打开即可
		url := "http://" + displayAddr(addr)
		fmt.Printf("检测到已有实例在运行（或状态库被占用），直接打开 %s\n", url)
		if open {
			openURL(url)
		}
		return
	}
	defer store.Close()

	eng := NewEngine(cfg, cfgPath, dataDir, store, git)
	eng.Console = func(format string, args ...any) { fmt.Printf(format+"\n", args...) }
	srv := NewServer(eng, version, addr)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n[错误] 监听 %s 失败：%v\n提示：端口可能被占用，用 --addr 127.0.0.1:18899 换一个端口再启动。\n\n", addr, err)
		return
	}

	url := "http://" + displayAddr(addr)
	printBanner(url, dataDir, git)
	eng.Start()

	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "HTTP 服务退出：", err)
		}
	}()
	if open {
		go func() {
			time.Sleep(350 * time.Millisecond)
			openURL(url)
		}()
	}

	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	fmt.Println("\n正在停止，请稍候 …")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	eng.Stop()
	fmt.Println("已停止。")
}

func printBanner(url, dataDir string, git *GitInfo) {
	src := "系统 Git"
	if git.Source == "bundled" {
		src = "随包 MinGit"
	} else if git.Source == "env" {
		src = "环境变量指定"
	}
	fmt.Println()
	fmt.Println("  git-sync " + version + "  ·  GitHub → GitLab 同步")
	fmt.Println("  ----------------------------------------------------")
	fmt.Printf("  管理界面   %s\n", url)
	fmt.Printf("  数据目录   %s\n", dataDir)
	fmt.Printf("  运行环境   git %s（%s）\n", git.Version, src)
	fmt.Println("  ----------------------------------------------------")
	fmt.Println("  浏览器会自动打开；关闭本窗口会停止同步，按 Ctrl+C 也可停止。")
	fmt.Println()
}

// runSync 命令行模式：同步一次就退出，便于排查或挂到任务计划里
func runSync(dataDir, repoID string) int {
	exeDir := executableDir()
	git := findGit(exeDir)
	if git == nil {
		fmt.Fprintln(os.Stderr, "找不到 git.exe：请把 MinGit 解压到程序同级的 git 目录，或设置 GITSYNC_GIT")
		return 1
	}
	cfgPath := filepath.Join(dataDir, "config.yaml")
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	store, err := OpenStore(filepath.Join(dataDir, "state.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "打不开状态库（程序可能正在运行）：", err)
		return 1
	}
	defer store.Close()

	eng := NewEngine(cfg, cfgPath, dataDir, store, git)
	eng.Console = func(format string, args ...any) { fmt.Printf(format+"\n", args...) }

	var targets []*RepoConfig
	if strings.TrimSpace(repoID) != "" {
		r := eng.Repo(repoID)
		if r == nil {
			fmt.Fprintln(os.Stderr, "仓库不存在：", repoID)
			return 2
		}
		targets = []*RepoConfig{r}
	} else {
		for _, r := range eng.Repos() {
			if r.Enabled {
				targets = append(targets, r)
			}
		}
	}
	if len(targets) == 0 {
		fmt.Println("没有已启用的仓库，先运行 gitsync.exe 在界面里添加。")
		return 0
	}
	code := 0
	for _, r := range targets {
		run := eng.SyncNow(context.Background(), r.ID, "manual")
		if run.Status != "success" {
			code = 1
		}
	}
	return code
}
