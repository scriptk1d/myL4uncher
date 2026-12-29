# 安全模型与权限提权

> **语言**: [English](../en/security-and-permissions.md) | 简体中文 · [文档首页](./README.md)

## 密码学与本地存储保护

- **KeePass 密码库（`pkg/keepass`）**：完整实现 KDBX `3.1`、`4.0` 与 `4.1` 完整性与认证校验（KDBX 4.x Header HMAC-SHA256 + 分块流式 HMAC；KDBX 3.1 恒定时间 StreamStart 校验），支持 Argon2id、Argon2d、AES-KDF、ChaCha20 与 AES-256-CBC。保存采用临时文件写入 + 原子重命名，异常中断绝不损坏现有 `.kdbx` 文件。
- **加密 Markdown 笔记（`.md.enc`）**：每次保存均使用 `crypto/rand` 生成独立随机盐与 Nonce，通过 `PBKDF2-HMAC-SHA256` 与 `AES-256-GCM` 进行认证加密；明文仅在解锁期间驻留内存。
- **密码学随机数严格性（`pkg/cryptolab`）**：随机密码、UUID、密钥与 IV 生成器全部基于 `crypto/rand` 且消除取模偏差，熵源异常直接报错而不降级为伪随机。
- **剪贴板隐私保护**：带有密码管理器敏感隐藏标记的剪贴板内容在进入内存历史与磁盘缓存前即被直接跳过。

## HTTP 文件共享目录隔离

- **防目录穿越与防符号链接逃逸**：所有请求路径均经由 `sysfallback.ConfineLocalPathWithSymlinkCheck` 逐级校验，拦截 `..` 穿越、空字节、Windows 保留设备名（`CON`、`NUL`、`COM1` 等）以及指向共享根目录外部的符号链接。
- **PIN 鉴权与防爆破限流**：采用 HMAC-SHA256 签名令牌与恒定时间比对，配合按客户端 IP 失败计数限流及 `http.MaxBytesReader` 请求体上限保护。

## 在线更新最小权限提权链（`pkg/updater`）

`myL4uncher` 日常运行完全无需管理员权限；仅在安装系统级软件包（`.deb` / `.rpm`）或写入受保护安装目录（如 `/opt/`、`/Applications/`、`Program Files`）时按需请求最小提权：
1. **Linux**：依次尝试 `euid == 0` -> 设置页内联掩码 `sudo -S`（兼容 `doas`）密码输入 -> 免密 `sudo -n` / `doas -n` -> 桌面 Polkit `pkexec` 图形授权框。用户输入的 `sudo` 密码仅通过标准输入管道传递（绝不出现在进程命令行参数中），执行完毕立即从内存清空。
2. **macOS**：目录可写时通过 `ditto` 执行 `.app` 包原子替换与失败回滚；`/Applications` 需要管理员权限时自动调用系统原生 `osascript` 授权弹窗。发布包采用固定 Bundle ID 签名（`scripts/sign_macos_bundle.sh`），避免升级后辅助功能（Accessibility）权限失效。
3. **Windows**：通过独立分离的 PowerShell 升级脚本等待旧进程退出，预先将 `myl4uncher.exe` 重命名为 `myl4uncher.exe.old` 并保持原安装目录执行 `/S /D=<TargetDir>`；遇到 `Program Files` 权限限制时自动触发 UAC（`-Verb RunAs`），取消授权时自动回滚 `.exe.old`。
