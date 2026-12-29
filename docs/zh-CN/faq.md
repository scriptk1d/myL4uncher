# 常见问题 (FAQ)

> **语言**: [English](../en/faq.md) | 简体中文 · [文档首页](./README.md)

### `myL4uncher` 是否依赖 Electron、Chromium、Tauri 或系统 WebView？

完全不依赖。`myL4uncher` 基于 `mygo/ui` 与 `github.com/scriptk1d/nothing` 使用 100% 纯 Go（`CGO_ENABLED=0`）编写并直接调用操作系统原生 GPU 接口渲染，零 WebView 运行时依赖。

### 配置文件、便签与剪贴板历史保存在哪里？

所有本地数据默认存放在操作系统用户数据目录下（可在 **设置 -> 索引与关于** 中点击 **打开数据目录** 一键查看）：
- **Linux**：`~/.config/myL4uncher/`（或 `$XDG_CONFIG_HOME/myL4uncher/`）
- **macOS**：`~/Library/Application Support/myL4uncher/`
- **Windows**：`%APPDATA%\myL4uncher\`

其中 Markdown 随手记目录可在 **设置 -> 便签与 OSS 同步** 中自由迁移到任意自定义文件夹。

### 编辑并保存外部创建的 KeePass `.kdbx` 会改变原有的 Argon2 迭代参数吗？

不会。`pkg/keepass` 在打开密码库时会完整解析文件头参数（`SaveOptionsFromHeader`），保存时原样保留该库的 KDBX 版本（`3.1` / `4.0` / `4.1`）、加密算法（`AES-256` / `ChaCha20`）、KDF 类型（`Argon2id` / `Argon2d` / `AES-KDF`）、迭代次数/内存参数以及自定义元数据字典。

### Flatpak 版本如何更新？

在 Flatpak 沙盒（`io.github.scriptk1d.myl4uncher`）内，`/app` 只读运行时由 Flatpak 统一托管，应用内自替换会自动禁用并提示在宿主机终端执行 `flatpak update io.github.scriptk1d.myl4uncher`。
