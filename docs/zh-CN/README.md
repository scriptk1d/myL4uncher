# myL4uncher 官方文档

> **语言**: [English](../en/README.md) | 简体中文 · [AI 与开发者手册 (`AGENTS.md`)](../../AGENTS.md) · [系统架构说明](../architecture.md)

欢迎查阅 **myL4uncher** 官方文档。`myL4uncher` 是基于 Go、`mygo/ui` 与 `github.com/scriptk1d/nothing`（`v0.6.0`）构建的单文件、零 CGO（`CGO_ENABLED=0`）**跨平台原生 GPU 桌面生产力启动器与内建开发者工作台套件**。

## 阅读导航

| 章节 | 适用场景 | 入口链接 |
| :--- | :--- | :--- |
| **产品概览** | 了解 myL4uncher 的四大 GPU 窗口形态、100% 实色 `nothing` OKLab 界面与 9 大内建模块 | [产品概览](./overview.md) |
| **快速入门** | 在 Linux / macOS / Windows 上安装、配置 `Alt+Space` 呼出并在 3 分钟内上手核心工作流 | [快速入门](./getting-started.md) |
| **模块化功能手册** | 逐模块查阅触发关键字、快捷键、工作台操作与配置细节 | 见下方 5 章功能手册 |
| **安全模型与权限提权** | KDBX Argon2 加密、`.md.enc` AES-256-GCM 笔记、HTTP 共享目录隔离与 `sudo`/`pkexec` 更新提权 | [安全模型与权限提权](./security-and-permissions.md) |
| **故障排查与 FAQ** | Wayland 全局热键、合成器窗口定位、KDBX 密钥文件兼容与常见问题解答 | [故障排查](./troubleshooting.md) · [常见问题 (FAQ)](./faq.md) |
| **技术参考与架构** | CLI 单实例 IPC 参数、快捷键速查表、本地存储路径、跨平台编译与 CI 门禁 | [技术参考](./reference.md) |
| **版本更新日志** | 历次版本特性演进与工程里程碑 | [版本发布历史](../features/RELEASE_HIGHLIGHTS.md) |

## 模块化功能手册

1. [主悬浮搜索条、超级面板与可视化设置中心](./manual/launcher-and-settings.md)
2. [智能计算器、剪贴板历史、快速文件导航与网页快搜](./manual/utilities-and-files.md)
3. [83+ 算子密码学工作台、JSON/Diff 工作室与 KeePass KDBX 密码库](./manual/crypto-and-keepass.md)
4. [取色与图片主色板提取、加密 Markdown 便签与 S3/OSS 云同步](./manual/notes-and-sharing.md)
5. [多网卡 HTTP 临时文件共享与实时本地网络拓扑分析](./manual/network-topology.md)
