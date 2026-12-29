<div align="center">

<img src="./assets/icon.png" alt="myL4uncher logo" width="96" height="96" />

# myL4uncher

**跨平台原生 GPU 桌面生产力启动器与开发者工作台套件 — 基于纯 Go（`CGO_ENABLED=0`）与 `scriptk1d/nothing` 构建，集应用拼音快搜、83+ 算子密码学流水线、KeePass KDBX 3.1/4.x 密码库、AES-256-GCM 加密 Markdown 云同步便签、多网卡临时文件共享与实时本地网络拓扑于一体**

[![CI](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml/badge.svg)](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/scriptk1d/myL4uncher?include_prereleases&sort=semver&label=Release&color=10b981)](https://github.com/scriptk1d/myL4uncher/releases)
[![License](https://img.shields.io/badge/License-MIT-blue)](./LICENSE)

[English](./README.md) | **简体中文**

[中文文档](./docs/zh-CN/README.md) · [Docs (EN)](./docs/en/README.md) · [系统架构说明](./docs/architecture.md) · [AI 与开发手册 (`AGENTS.md`)](./AGENTS.md) · [下载发布版](https://github.com/scriptk1d/myL4uncher/releases)

</div>

---

`myL4uncher` 同时具备双重形态：
1. **开箱即用的零依赖跨平台原生 GPU 快速启动器**：单个零 CGO（`CGO_ENABLED=0`）可执行文件原生运行于 **Windows**、**macOS** 与 **Linux**（X11 & Wayland），支持 `Alt+Space` 毫秒级呼出与再按即关、内置 ~44 KB Unihan 中文全拼/首字母/多音字与 Frecency 频次排序、`Alt+Shift+C` 光标跟随**超级面板（Super Panel）**、`Cmd/Ctrl+D` 独立置顶窗口分离、100% 纯实色不透明 [`scriptk1d/nothing`](https://github.com/scriptk1d/nothing) OKLab 主题体系、全局 `0px` 工业直角与自绘窗口内右键菜单（不依赖 Electron/WebView，无外部动态库依赖）。
2. **高度内聚的开发者与运维内建工作台套件**：无需安装额外插件即可直接使用 **83+ 算子密码学与编解码流水线**、标准 **KeePass `.kdbx`（3.1 / 4.0 / 4.1 高迭代 Argon2id/Argon2d + 实时 TOTP）密码库管理器**、支持目录树与逐篇 AES-256-GCM 加密及 S3/OSS 云同步的 **Markdown 随手记**、带 PIN 鉴权与防穿越保护的 **HTTP 局域网临时文件共享**，以及自动缩放布局的 **本地网络与连接拓扑分析器**。

## 核心功能（`9` 大内建模块与工作台）

| 场景领域 | 对应模块 (`internal/builtin/*`) | 功能亮点 | 指南 |
| :--- | :--- | :--- | :--- |
| **主搜索框、拼音检索与应用索引** | `apps`, `search`, `core` | `Alt+Space` 呼出与再次按下立即收起、内置 Unihan 拼音/首字母/模糊匹配与 Frecency 时间衰减排序、Wayland/X11 实时拖拽坐标记忆与无抢焦位置预览、单实例 CLI IPC（`--toggle`、`--super`、`--feature`） | [启动器与设置手册](./docs/zh-CN/manual/launcher-and-settings.md) |
| **智能数学、位运算与单位换算** | `calc` | 纯 Go AST 安全表达式求值（四则/幂/三角函数/开方）、程序员 `HEX`/`DEC`/`OCT`/`BIN` 多进制实时互转与位运算、百分比计算、数据容量与物理单位换算及持久化计算纸带 | [启动器与效率工具](./docs/zh-CN/manual/utilities-and-files.md) |
| **剪贴板历史与超级面板** | `clipboard`, `ui` | 后台自动跳过密码管理器敏感标记条目、图片 PNG SHA-256 去重缓存、左右分栏文本/图片/文件预览、一键跨工具管道投递（`-> JSON`、`-> 随手记`、`-> 取色`）以及光标跟随 `Alt+Shift+C` 超级面板 | [启动器与效率工具](./docs/zh-CN/manual/utilities-and-files.md) |
| **密码学与编码工作台（`83+` 算子）** | `codec`, `pkg/cryptolab` | 多步配方流水线（AES-GCM/CBC/CTR、ChaCha20-Poly1305、RSA/ECDSA/Ed25519、Argon2/PBKDF2/Bcrypt、X.509/JWT、Gzip/Zlib/Zstd、Base64/58/Hex）、独立 JSON 格式化/路径查询/Go Struct 生成器与双栏/合并 Diff 对比 | [密码学与 KeePass](./docs/zh-CN/manual/crypto-and-keepass.md) |
| **KeePass `.kdbx` 密码库与 TOTP** | `keepass`, `pkg/keepass`, `pkg/totp` | 原生兼容 KDBX `3.1`、`4.0`、`4.1` 读写（高迭代 Argon2id/Argon2d SIMD 加速 + `libargon2` 非整除通道兼容、AES-KDF、ChaCha20/AES-256、XML v1/v2 密钥文件）、保存时无损保留原库 KDF/加密头参数，内置 1 秒刷新 RFC 6238 TOTP | [密码学与 KeePass](./docs/zh-CN/manual/crypto-and-keepass.md) |
| **加密 Markdown 便签与 OSS 云同步** | `colornotes`, `store` | 多级文件夹树管理明文 `.md` 与单篇 `PBKDF2-HMAC-SHA256 + AES-256-GCM` 独立口令加密 `.md.enc` 笔记，支持编辑/分栏/预览三模式，并内置阿里云 OSS / 腾讯云 COS / AWS S3 / Cloudflare R2 / MinIO 同步 | [便签与文件共享](./docs/zh-CN/manual/notes-and-sharing.md) |
| **HTTP 文件共享、文件导航与网络拓扑** | `fileshare`, `navigator`, `nettopo` | 多网卡局域网临时 HTTP 文件共享（网页拖拽多文件上传、目录流式 `.zip` 下载、CLI `curl`/`wget` 断点续传与 `PUT` 上传、PIN HMAC 鉴权、符号链接逃逸防护）、异步目录快速浏览与网页快搜 Bangs，以及本地网卡/路由/ARP/连接拓扑图 | [网络拓扑分析](./docs/zh-CN/manual/network-topology.md) |

---

## 声明式内建工具扩展契约（`CGO_ENABLED=0`）

所有内建工具统一实现 `core.ToolProvider` + `core.ToolSession` 接口，直接基于 `mygo/ui` 与上游 [`github.com/scriptk1d/nothing`](https://github.com/scriptk1d/nothing)（`v0.6.0`）原子组件库（`nothing/card`、`nothing/button`、`nothing/input`、`nothing/keymap`、`nothing/explorer`、`nothing/theme`、`nothing/palette`、`nothing/updater`）在 GPU 上原生绘制：

```go
package mytool

import (
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
)

func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:     "mytool",
		Name:   "My Native GPU Tool",
		NameZH: "自定义原生 GPU 工具",
		Icon:   uikit.IconBolt,
		Features: []core.FeatureSpec{{
			Code:       "mytool.open",
			Title:      "Open My Tool",
			TitleZH:    "打开自定义工具",
			Mode:       core.ModeInlineView, // 支持 Cmd/Ctrl+D 一键分离为独立可缩放/置顶 OS 窗口
			SuperPanel: true,
			Triggers:   []core.TriggerRule{{Kind: core.TriggerKeyword, Keyword: "mytool"}},
		}},
	}
}
```

### 跨平台构建与安装包矩阵

| 目标平台 | 编译命令（`CGO_ENABLED=0`） | 发布包格式 |
| :--- | :--- | :--- |
| **Linux (`amd64`, `arm64`, `loong64`)** | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath ./cmd/myl4uncher` | `.deb`、`.rpm`、`PKGBUILD`、`.flatpak`（`x86_64`）、`.tar.gz` |
| **Windows (`amd64`, `arm64`)** | `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H=windowsgui" ./cmd/myl4uncher` | NSIS 安装包 `.exe`、便携版 `.zip` |
| **macOS (`arm64`, `amd64`, `universal`)** | `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath ./cmd/myl4uncher` | 固定 Bundle ID 签名 `.dmg`、`.app.zip` |

---

## 快速上手

### 1. 下载与安装

前往 **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)** 下载适用于 **Windows**、**macOS** 或 **Linux** 的安装包或便携归档，无需安装任何外部运行时。应用内置**在线更新**（`设置 -> 索引与关于`），支持稳定版/预览版双通道切换、SHA-256 完整性校验以及系统包/只读目录（如 `/opt/`、`.deb`、`.rpm`）的 `pkexec` / 内联 `sudo` 提权安装与自动重启。

### 2. 呼出与首次操作

在任意界面按下 **`Alt+Space`** 呼出主搜索框（再次按下 **`Alt+Space`** 立即隐藏），输入英文或中文拼音检索应用、直接计算表达式（`20% of 450`、`0xFF00 | 0xAA`），或通过命令行单实例 IPC 直接调起指定工作台：

```bash
myl4uncher --toggle
myl4uncher --feature crypto.workbench
```

### 3. 从源码编译（可选）

```bash
git clone https://github.com/scriptk1d/myL4uncher.git && cd myL4uncher
./build.sh   # Windows PowerShell: .\build.ps1   |   CMD: build.bat
```

完整的 CLI 参数、Wayland 合成器全局热键绑定、本地数据存储结构与测试命令请参阅 **[技术参考与构建指南](./docs/zh-CN/reference.md)**。

---

## 文档导航

仓库内置完整的中英双语文档体系：

- **[AI 与开发者扩展手册 (`AGENTS.md`)](./AGENTS.md)** — 架构不变量、`nothing` v0.6.0 组件复用规范与新增 `core.ToolProvider` 指南
- **[产品概览](./docs/zh-CN/overview.md)** — 多窗口工作流设计（主悬浮搜索条、内联工作区、独立置顶窗口、超级面板、设置中心）
- **[快速入门](./docs/zh-CN/getting-started.md)** — 三大平台安装、Wayland 全局快捷键配置与高频效率用法
- **[模块化功能手册](./docs/zh-CN/README.md#模块化功能手册)** — 5 章完整覆盖所有内建工作台、触发规则与配置项
- **[安全模型与权限提权](./docs/zh-CN/security-and-permissions.md)** — KDBX 3.1/4.x Argon2、`.md.enc` AES-256-GCM、HTTP 文件共享目录隔离与更新器最小权限提权链
- **[故障排查](./docs/zh-CN/troubleshooting.md)** 与 **[常见问题 (FAQ)](./docs/zh-CN/faq.md)** — Wayland 窗口定位/热键、KDBX 密钥文件兼容等常见问题解答
- **[技术参考与系统架构](./docs/zh-CN/reference.md)** — 架构规格书（[`docs/architecture.md`](./docs/architecture.md)）、CLI IPC 参数、全局与面板快捷键速查及 CI 质量门禁
- **[版本发布历史](./docs/features/RELEASE_HIGHLIGHTS.md)** · **[贡献指南](./CONTRIBUTING.md)** · **[安全策略](./SECURITY.md)**

---

## 许可证与版权

Copyright (c) 2026 **scriptk1d** ([GitHub](https://github.com/scriptk1d)).

本项目基于 **[MIT License](./LICENSE)** 开源发布。
