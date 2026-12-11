<p align="center">
  <img src="apps/onegit/assets/Icon.png" alt="Onegit" width="128">
</p>

<h1 align="center">Onegit</h1>

<p align="center">
  <strong>简体中文</strong> |
  <a href="README.md">English</a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="博客" src="https://img.shields.io/badge/%E5%8D%9A%E5%AE%A2-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub 赞助" src="https://img.shields.io/badge/GitHub%20%E8%B5%9E%E5%8A%A9-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  Onegit 是以 worktree 为中心的原生 Git 客户端，在一个窗口中汇集多个仓库。它将统一的多仓库侧边栏与就地 worktree 切换，和完整对标 Fork 的 Git 工作流结合在一起。
</p>

<p align="center">
  <img src="docs/images/screenshot.jpg" alt="Onegit 显示项目的提交图谱并打开提交菜单">
</p>

## 功能

- **统一多仓库侧边栏：** 扫描项目父目录，或直接添加、克隆、初始化仓库；支持置顶、拖拽分组、图片或 Emoji 图标、实时领先/落后计数（`↑N ↓M`）与快速启动（`⌘P`）。
- **以 worktree 为中心：** 无需 `git checkout` 即可就地切换 worktree，用文件管理器、终端、编辑器打开当前 worktree，并支持外部差异/合并工具与自定义命令（支持导入 Fork JSON）。
- **更改与差异查看：** 支持树状/平铺列表、内联/分栏对比、忽略空白、展开上下文、块跳转（`⌘↑`/`⌘↓`）、图片滑块对比、`.gitignore`、停止跟踪、应用补丁，以及带标题字数提示、模板、历史记录与草稿的提交框。
- **历史、引用与冲突：** 浏览提交图谱，支持引用排序/隐藏/按引用筛选、快速查找（`⌘F`）、历史搜索（`⇧⌘F`）、reflog、文件历史/追溯、交互式变基、Git Bisect 与三方合并冲突解决器。
- **仓库工具箱：** 管理分支、标签、远程、贮藏、子模块、Git Flow、Git LFS、Pull Requests（GitHub、GitLab、Bitbucket、Azure DevOps）、仓库统计与基准测试、带 Issue 链接的仓库设置及活动日志。
- **显式写入与零轮询：** 所有 Git 写入仅在用户明确操作时执行（设为打开 worktree 时自动获取的远程除外），不进行后台轮询。

## 运行

Onegit 尚未发布，请按[开发](#开发)从源码构建。运行时需能从 `PATH` 找到 Git。

## 快速开始

1. 按 `⌘,` 打开设置选择项目父目录，或点击侧边栏 `+` 添加、克隆、初始化仓库。
2. 等待后台扫描填充侧边栏，或按 `⌘P` 打开快速启动。
3. 选择项目；有多个 worktree 时，在“工作树”下双击即可就地切换。
4. 用 `⌘1` 查看当前更改、`⌘2` 查看全部提交，或在标题栏使用同步、活动日志与仓库工具。

## 开发

需要 macOS、Go 1.27.5 或更新版本及 Xcode。[NSGo](https://github.com/nsgo-dev/nsgo) CLI 是 [go.mod](go.mod) 中声明的 Go 工具依赖，无需全局安装。

在仓库根目录运行：

```sh
GOWORK=off go mod download
GOWORK=off go tool nsgo dev apps/onegit
```

`go tool nsgo dev apps/onegit` 运行 Onegit，代码修改后自动重新加载。

格式检查、检查、测试与构建：

```sh
gofmt -l .
GOWORK=off go tool nsgo check apps/onegit
GOWORK=off go tool nsgo test
GOWORK=off go test -race ./...
GOWORK=off go tool nsgo build apps/onegit
```

测试均为无界面运行，不会打开窗口或原生对话框。目录、图标与保存选择器、各界面外观、打包与应用图标需人工检查。

`go tool nsgo build apps/onegit` 构建 [apps/onegit/nsgo.yaml](apps/onegit/nsgo.yaml) 列出的全部目标：Apple 芯片与 Intel 的 macOS，以及 x64 与 Arm64 的 Windows 和 Linux。安装包写入 `apps/onegit/dist/releases`：磁盘映像、Windows 安装程序、Debian 与 Arch 包及 AppImage。Windows 安装程序需要 NSIS（`brew install makensis`）。

修改代码前先阅读 [ARCHITECTURE.md](ARCHITECTURE.md)，协作规则见 [AGENTS.md](AGENTS.md)。用户可感知的变化记录在 [CHANGELOG.md](CHANGELOG.md)。

## 许可证

采用 [MIT](LICENSE) 协议 © 2026 ONEO。
