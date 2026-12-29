# 技术参考与构建指南

> **语言**: [English](../en/reference.md) | 简体中文 · [文档首页](./README.md)

完整的内部系统拓扑图与模块接口契约请参阅 **[`docs/architecture.md`](../architecture.md)** 与 **[`AGENTS.md`](../../AGENTS.md)**。

## 命令行与单实例 IPC 参数

当后台已有 `myl4uncher` 实例运行时，再次执行以下命令会通过单实例 IPC 立即转发给运行中实例：

| 参数 | 行为说明 |
| :--- | :--- |
| *(无参数)* | 启动 `myL4uncher`（未开启静默启动时显示折叠态单行主搜索框） |
| `--toggle` | 切换主悬浮搜索框的显示/隐藏状态（推荐用于 Wayland 合成器自定义全局快捷键） |
| `--show` | 唤起并聚焦主悬浮搜索框 |
| `--hide` / `--silent` | 隐藏主悬浮搜索框（或启动时静默驻留系统托盘） |
| `--super` | 唤起或关闭光标跟随超级面板 |
| `--settings` | 打开可视化设置与工具管理中心 |
| `--feature <code>` | 直接打开指定内建功能或工作台（如 `myl4uncher --feature crypto.workbench` 或 `keepass.vault`） |

## 默认快捷键速查

| 快捷键 | 作用域 | 功能说明 |
| :--- | :--- | :--- |
| `Alt + Space` | 全局 | 唤起主搜索框；已打开时再次按下立即关闭 |
| `Alt + Shift + C` | 全局 | 唤起 / 关闭光标跟随超级面板 |
| `↓`（下方向键） | 主搜索框（空输入时） | 展开固定在超级面板及高频使用的内建工具 |
| `Enter` / `Cmd/Ctrl + 1..9` | 主搜索框 / 超级面板 | 执行当前选中或对应序号的候选条目 |
| `Cmd/Ctrl + K` | 主面板 / 独立工具窗口 | 打开动作面板与 `nothing` OKLab 实时主题切换器 |
| `Cmd/Ctrl + D` | 主搜索框 | 将当前内联工具分离为独立可缩放/置顶窗口 |
| `Cmd/Ctrl + Shift + V` | 主搜索框 | 将当前系统剪贴板内容挂载为上下文载荷 |
| `Cmd/Ctrl + ,` | 主搜索框 | 打开设置中心 |
| `Alt + Up` | 文件快速浏览 | 返回上级目录 |
| `Escape` | 主面板 / 内联工具 | 依次关闭动作面板 -> 清空子输入 -> 退出内联工具 -> 清空主查询 -> 隐藏搜索框 |

## 编译、交叉构建与测试命令

```bash
# 本机零 CGO 编译（自动从 internal/app/version.go 读取版本号）
./build.sh          # Linux / macOS
.\build.ps1         # Windows PowerShell

# 三大操作系统静态检查
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go vet ./...

# 运行全套单元测试与无头 UI 测试
CGO_ENABLED=0 go test -count=1 -timeout 300s ./...

# 运行核心与存储包并发数据竞争检测（-race）
CGO_ENABLED=1 go test -race -count=1 -timeout 300s ./pkg/... ./internal/core/... ./internal/search/... ./internal/store/...

# 使用 MyGo CLI 构建 Linux .deb / .rpm / PKGBUILD 安装包
CGO_ENABLED=0 go tool mygo build -platform linux/amd64 -o dist
```
