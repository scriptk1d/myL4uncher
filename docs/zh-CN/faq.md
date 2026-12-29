# 常见问题 (FAQ)

> **语言**: [English](../en/faq.md) | 简体中文 · [手册首页](./README.md)

### 我的设置、便签和剪贴板历史存放在电脑哪里？

所有数据默认都保存在你当前系统账号的本地配置文件夹中（随时可以在 **设置 -> 索引与关于** 中点击 **打开数据目录** 直接查看）：
- **Windows**：`%APPDATA%\myL4uncher\`
- **macOS**：`~/Library/Application Support/myL4uncher/`
- **Linux**：`~/.config/myL4uncher/`

如果你想把 Markdown 便签放在自己的网盘同步目录或指定文档夹里，可在 **设置 -> 便签与 OSS 同步** 中随时修改便签存储位置。

### 用 `myL4uncher` 修改保存后的 `.kdbx` 密码库，还能在手机或其他 KeePass 软件里打开吗？

完全可以。`myL4uncher` 读写标准的 `.kdbx`（`3.1` 与 `4.x`）文件格式，并在保存时保留密码库原有的加密参数与自定义扩展字段，可与手机端、桌面端其他 KeePass 客户端无缝混用。

### 软件会自动把我的笔记或剪贴板上传到云端吗？

不会。除非你自己前往 **设置 -> 便签与 OSS 同步** 填入你个人的云存储桶账号并主动开启同步开关，否则所有笔记、剪贴板记录和密码库都只留在你的本地硬盘上。

### 通过 Flatpak 安装的版本如何升级？

Flatpak 应用由系统软件商店或终端统一管理更新，在终端执行 `flatpak update io.github.scriptk1d.myl4uncher` 即可更新到最新版。
