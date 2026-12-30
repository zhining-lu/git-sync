# git-sync

把远程 Git 仓库的新 commit 单向同步到另一个仓库的 Windows 小工具：**一个 exe、内嵌管理界面、自带 MinGit、双击即用**。

**源仓库不限于 GitHub，目标仓库也不限于 GitLab**：GitHub、GitLab（含自建）、Gitee、Gitea / Forgejo / Codeberg、Bitbucket、其他能通过 git 访问的 HTTP(S) / SSH 服务，甚至本地裸仓库路径都可以作为源或目标，两端可以自由组合。

同步的本质是「带冲突检测的 ref 搬运」：只移动分支和标签，不重写 commit，所以目标仓库上的 SHA 与源仓库完全一致。

## 特性

- 源 / 目标不限平台（GitHub、GitLab、Gitee、Gitea、Bitbucket、自建服务、本地路径），认证用户名按平台自动识别，也可按仓库手动指定
- 三方基线比对（源端 / 目标端 / 上次同步值），目标被本地改动时标记冲突，不盲目覆盖
- 冲突在界面上就地处理：跳过 / 以源覆盖 / 重新检测
- 源端 force push（重写历史）可跟随或拒绝；同名 tag 变更保护；删除传播；目标为 GitLab 时自动跳过 CI（可选）
- 定时对账（默认 60 秒）+ 失败退避重试；界面实时日志（SSE）
- 网络代理：默认跟随 Windows 系统代理，也可手动指定或直连；环境变量里的代理优先
- 默认访问令牌：默认源令牌和默认目标令牌在设置页各填一次，仓库里没填令牌时自动沿用，不用每个仓库重复填
- 界面主题：设置页「外观主题」可选浅色 / 深色，**默认浅色**；点选即时预览，保存后写入 `config.yaml` 的 `ui.theme`（`light` / `dark`）
- 随包 MinGit（`dist\git`），不依赖机器上装没装 Git；令牌用 Windows DPAPI 加密后写盘
- 重复双击会唤起已有实例并打开浏览器，不会起两个进程

## 开始使用

```
dist\
  gitsync.exe   双击运行，自动打开 http://127.0.0.1:8899
  git\          随包 MinGit（可删掉，程序会回退到系统 PATH 里的 git）
```

1. 双击 `dist\gitsync.exe`，浏览器自动打开管理界面。
2. 点「添加仓库」，填：
   - 源仓库：任意 git 地址，如 `https://github.com/<owner>/<repo>.git`、`https://gitlab.com/<group>/<repo>.git`、`https://gitee.com/<owner>/<repo>.git`、`https://codeberg.org/<owner>/<repo>.git`，也支持 `ssh://git@host/...`、`git@host:path` 和本机路径 `D:/repos/foo.git`
   - 目标仓库：任意可写的 git 地址，如 `https://gitlab.example.com/<group>/<repo>.git`、`https://github.com/<owner>/<repo>.git`、`https://gitea.example.com/<owner>/<repo>.git`（目标项目需先建好空仓库）
3. 两边都可以点「测试连接」确认地址和令牌没问题（执行一次 `git ls-remote`）。
4. 保存后立刻开始首次同步，之后按设置的间隔定时对账。

常见平台的令牌怎么填：

| 平台 | 令牌怎么来 | 需要的权限 |
|---|---|---|
| GitHub | PAT（`ghp_…`）或 fine-grained token（`github_pat_…`） | 源只读：Contents 读；目标推送：Contents 读写（经典 PAT 勾 `repo`） |
| GitLab（含自建） | 个人 Access Token 或 Project/Group Access Token（`glpat-…`） | 源只读：`read_repository`；目标推送：`write_repository`，账号角色 Maintainer；自建 GitLab 走 `http://` 时令牌明文传输，内网可接受 |
| Gitee | 私人令牌（设置 → 安全设置 → 私人令牌） | 源只读：`projects` 读；目标推送：`projects` 写 |
| Gitea / Forgejo / Codeberg | 个人访问令牌（设置 → 应用 → 生成令牌） | 源只读：`read:repository`；目标推送：`write:repository` |
| Bitbucket Cloud | App password 或 Repository/Workspace access token | 源只读：Repositories Read；目标推送：Repositories Write |
| 其他自建 Git 服务 | 支持 HTTPS Basic 认证的令牌（通常用户名固定、令牌当密码） | 按平台要求 |
| 公开仓库 / 免密服务 | 不填令牌 | — |

- **认证用户名**默认按地址自动识别：GitHub 用 `x-access-token`，Bitbucket 用 `x-token-auth`，其余（GitLab、Gitee、Gitea、自建服务）用 `oauth2`，令牌作为密码。如果某个自建服务要求固定用户名（如 `git`、邮箱、真实账号名），在添加/编辑仓库的「认证用户名（可选）」里填上即可，它会覆盖自动识别的用户名；`ssh://` 和本地路径不使用该项。
- 源 / 目标可以是同一个平台，也可以跨平台任意组合；只要求两端都能用 git 访问。
- 连接方式：`http(s)://` 支持令牌与代理；`ssh://`、`git@host:path` 走 SSH 密钥（不使用令牌、不走 HTTP 代理）；本地路径免认证。
- 多个仓库共用同一个令牌时，到「设置 → 默认访问令牌」填一次即可：仓库的「访问令牌」留空会自动用默认令牌，仓库单独填了的用自己的。详见下面「默认访问令牌」。
- 目标平台若为 GitLab：保护分支默认禁止 force push。如果源端会重写历史且策略选「跟随源端」，需要在 GitLab 项目设置里允许该账号 force push；其他平台按各自的分支保护规则放行。

## 策略说明

| 配置项 | 取值 | 含义 |
|---|---|---|
| `on_conflict` | `alarm`（默认） / `overwrite` | 目标端被直接改动时：标记冲突等人工处理，或自动以源覆盖 |
| `force_push` | `follow`（默认） / `reject` | 源端重写历史（非快进）时：跟随源端覆盖目标，或拒绝并记冲突 |
| `rewrite_tag` | `alarm`（默认） / `overwrite` | 源端同名 tag 指向了别的 commit 时：记冲突，或自动覆盖 |
| `propagate_delete` | `true`（默认） / `false` | 源端删除分支/标签时是否同步删除目标端（只删本工具推送过的 ref） |
| `skip_ci` | `auto`（默认） / `on` / `off` | 推送时带 `-o ci.skip`（GitLab 专有）。`auto` 表示目标地址识别为 GitLab（域名含 `gitlab`）时才跳过；GitHub / Gitee / Gitea 等没有该选项，选 `off`。自建 GitLab 域名不含 `gitlab` 时选 `on`（对非 GitLab 目标用 `on` 会被服务器拒绝） |

单条 ref 的判定规则：

- 源端 SHA == 基线 且 目标端 SHA == 基线 → 跳过
- 目标端 == 基线，源端变了 → 安全更新（`git push --atomic --force-with-lease=ref:旧值`）
- 目标端 ≠ 基线 → 冲突（或按 `on_conflict` 处理）
- 源端已删除，目标端 == 基线 → 删除；目标端被改过 → 冲突
- 首次同步（没有基线）且目标已有不同内容 → 冲突，可在界面上选「以源覆盖」

同一仓库永远串行同步；整批变更一次 `--atomic` 推送，要么全成功要么全不动，下一轮自动重试。

## 默认访问令牌

在「设置 → 默认访问令牌」里可以保存**默认源仓库令牌**和**默认目标仓库令牌**，两者互相独立，不绑定平台（GitHub、GitLab、Gitee、Gitea、Bitbucket、自建服务都通用）。

| 场景 | 实际使用的令牌 |
|---|---|
| 仓库填了自己的令牌 | 仓库自己的令牌（优先于默认令牌） |
| 仓库「访问令牌」留空，且设置了默认令牌 | 该侧的默认令牌 |
| 两者都没有 | 匿名访问（仅公开仓库 / 免密仓库可用） |

- 优先级：`仓库令牌 > 默认令牌 > 匿名`。源仓库只看默认源令牌，目标仓库只看默认目标令牌，不会串用。
- 只对 `http://`、`https://` 地址生效；`ssh://`、`git@host:path` 不使用令牌。
- 仓库详情页的「同步设置」会显示源/目标令牌是「已设置（本仓库专属）」还是「默认令牌」还是「未设置」；同步日志里也会打印 `令牌：源仓库用默认令牌，目标仓库用默认令牌`。
- 「测试连接」同样按这个优先级取令牌：输入框留空 → 用编辑中仓库已保存的令牌 → 再用默认令牌；用默认令牌时结果里会注明「使用默认令牌」。
- 修改默认令牌后，对所有使用默认令牌的仓库在**下一次同步**（或点「立即同步」）时生效，不用重启也不用逐个改仓库。
- 默认令牌同样以 `dpapi:` 加密后保存在 `config.yaml` 的 `default_tokens.source` / `default_tokens.target`，界面和接口只返回「是否已设置」，不回显内容。要清空需显式勾选「清除默认…令牌」，输入框留空表示保持原值。

```yaml
default_tokens:
  source: dpapi:...   # 默认源仓库令牌（任意平台）
  target: dpapi:...   # 默认目标仓库令牌（任意平台）
```

## 网络代理

设置页「网络代理」有三种模式，默认**跟随系统代理**：

| 模式 | 行为 |
|---|---|
| `system`（默认） | 读取 Windows「设置 → 网络和 Internet → 代理」里的手动代理（注册表 `HKCU\...\Internet Settings` 的 `ProxyEnable` / `ProxyServer` / `ProxyOverride`） |
| `manual` | 用你在界面上填的地址，如 `http://127.0.0.1:7890` 或 `socks5://127.0.0.1:1080` |
| `none` | 强制直连，并清掉环境变量可能带来的代理 |

```yaml
proxy:
  mode: system      # system（跟随系统）| none（直连）| manual（手动指定）
  url: ""           # 仅 manual 用
```

细节：

- **优先级**：环境变量 `HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY`（或小写）如果存在，`system` 模式会直接使用它，不再读注册表；设置页会显示「当前生效」的实际出口。
- **支持的系统代理写法**：`127.0.0.1:7890`，以及按协议分开的 `http=127.0.0.1:7890;https=127.0.0.1:7890;socks=127.0.0.1:1080`。
- **例外直连**：`localhost`、`127.0.0.1`、`::1` 始终直连，另外会把系统「请勿对以下列条目开头的地址使用代理服务器」列表合并进 `NO_PROXY`。
- **只作用于 https:// 远程**：工具把代理以 `git -c http.proxy=...` 的形式传给每条 git 命令；`ssh://`、`git@host:path` 不走 HTTP 代理（远程地址建议统一用 https）。
- **PAC 自动配置脚本不支持**：如果系统只配了 PAC 脚本（`AutoConfigURL`），界面会提示，请改成手动指定。
- 每次同步的日志第一行附近会打印 `网络：使用系统代理 http://…`，方便确认到底走没走代理；「测试连接」同样走代理。
- 改完设置立即对下一次 git 调用生效，不用重启。

## 命令行

```
gitsync.exe                    启动服务并打开管理界面
gitsync.exe --no-open          启动但不自动开浏览器
gitsync.exe sync               立即同步所有已启用的仓库（同步完退出）
gitsync.exe sync --repo ID     只同步一个仓库
gitsync.exe version

--data DIR     数据目录（默认 %LOCALAPPDATA%\git-sync）
--addr ADDR    监听地址（默认 127.0.0.1:8899；端口被占用时换一个）
```

## 数据位置

```
%LOCALAPPDATA%\git-sync\
  config.yaml          仓库与策略（界面会改写它，手工编辑前先停程序）
  state.db             bbolt：每条 ref 的基线 + 冲突 + 运行历史
  mirrors\<id>.git     本地裸镜像（增量 fetch 用）
```

令牌在 `config.yaml` 里以 `dpapi:` 开头保存（仓库自己的令牌和默认令牌都是），只有当前 Windows 用户能解开；换用户运行需要重新填写。

## 从源码构建

需要 Go 1.23+：

```powershell
# 先准备好 MinGit（脚本会在缺失时自动下载）
powershell -ExecutionPolicy Bypass -File scripts\build.ps1
```

脚本会生成 `dist\gitsync.exe`，并把 MinGit 放到 `dist\git`。也可以手工构建：

```
go mod tidy
go build -trimpath -ldflags "-s -w -X main.version=0.4.0" -o dist/gitsync.exe .
```

代码结构：

| 文件 | 职责 |
|---|---|
| `main.go` | 入口、命令行、启动 banner、单实例提示 |
| `config.go` | 配置结构、默认值、ref 通配符匹配、地址解析 |
| `state.go` | bbolt 存储：基线、冲突、运行记录 |
| `git.go` | git 定位、带令牌 URL 构造、错误脱敏 |
| `proxy.go` | 系统代理读取（注册表）、代理地址解析、NO_PROXY 生成 |
| `sync.go` | 同步引擎：镜像、三方比对、原子推送、调度、重试、事件中心 |
| `server.go` | HTTP API、SSE、内嵌静态页 |
| `dpapi.go` | 令牌加密解密 |
| `web\` | 管理界面（原生 HTML/CSS/JS，编进 exe） |

## 常见报错

| 报错里出现 | 原因 | 处理 |
|---|---|---|
| `could not read Username for ... terminal prompts disabled` | 仓库需要认证但没填令牌（读取是公开的、只有推送要登录时也长这样） | 点「编辑」，在「目标仓库 → 访问令牌」填 `glpat-…`（scope 含 `write_repository`）；私有 GitHub 源则填源令牌。多个仓库共用令牌时到「设置 → 默认访问令牌」填一次，仓库里留空即可 |
| `HTTP Basic: Access denied` / `Authentication failed` | 令牌错、已过期或无权访问该仓库 | 重新生成令牌，在「编辑」里更新后点「立即同步」 |
| `not allowed to push ... protected branches` / `pre-receive hook declined` | 保护分支不允许该账号推送或 force push | 到目标平台的项目设置里放行（GitLab 在「项目 → 设置 → 仓库 → 保护分支」） |
| `returned error: 403` | 令牌缺 `write_repository`，或账号角色不够 | 用 Maintainer 角色的 Project Access Token，或 PAT 勾选 `write_repository` |
| `returned error: 404` / `Repository not found` | 地址不对，或令牌账号看不到该项目 | 检查地址与账号权限 |
| `Failed to connect` / `Could not resolve host` | 网络或代理不通 | 检查网络，或到「设置 → 网络代理」切换模式，再点「测试连接」 |

## 已知边界

- 不搬运 Git LFS 对象；子模块只同步 gitlink 指针，`.gitmodules` 里的地址不会改写
- 只做单向同步（源仓库 → 目标仓库）；不做双向
- 两端都可以是任意 Git 平台（GitHub、GitLab、Gitee、Gitea/Forgejo/Codeberg、Bitbucket、自建服务、本地路径）；不搬运各平台的 PR / Issue / Wiki / Release 等非 Git 数据
- 本地路径作为目标时，建议用裸仓库（`git init --bare`）；推到带工作区的普通仓库时，Git 会拒绝更新当前检出分支（`receive.denyCurrentBranch`）
- 令牌通过命令行参数传给 git.exe（只存在于本机进程参数里），镜像仓库配置里不会留下令牌
- 同步日志保留在内存（每个仓库最近 400 行）和 `state.db` 的运行历史（最近 30 次）
