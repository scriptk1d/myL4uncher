# 快速入门

> **语言**: [English](../en/getting-started.md) | 简体中文 · [文档首页](./README.md)

## 1. 安装应用

前往 **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)** 下载对应操作系统与架构的安装包：

- **Linux**：
  - **Debian / Ubuntu**：`sudo apt install ./myL4uncher_*_linux_amd64.deb`（或 `arm64`）
  - **Fedora / RHEL / openSUSE**：`sudo dnf install ./myL4uncher-*.x86_64.rpm`（或 `zypper install`）
  - **Arch Linux**：使用发布页附带的 `PKGBUILD` 执行 `makepkg -si`
  - **Flatpak (`x86_64`)**：`flatpak install --user ./myL4uncher-linux-x86_64.flatpak`
  - **便携归档**：解压 `myl4uncher-linux-<arch>.tar.gz` 后直接运行 `./myl4uncher`
- **Windows (`amd64` / `arm64`)**：
  - 运行 NSIS 安装程序（`myL4uncher-*-windows-amd64-setup.exe`）或解压便携版 `.zip` 直接运行。
- **macOS (`arm64` / `amd64` / `universal`)**：
  - 打开 `myL4uncher-*-darwin-universal.dmg`，将 `myL4uncher.app` 拖入 `/Applications`。

## 2. 首次呼出与位置调节

1. 启动 `myL4uncher` 后默认显示折叠的单行主搜索框并驻留系统托盘（如需启动时完全隐藏，可在设置中开启**程序启动时静默驻留托盘**）。
2. 按下 **`Alt+Space`** 呼出主搜索框，已显示状态下再次按下 **`Alt+Space`** 即可隐藏。
3. 按住主搜索框左侧**闪电图标**可拖动至屏幕任意位置并自动记忆 `(X, Y)` 像素坐标；也可在**设置 -> 常规与外观**中切换**居中偏上**、**屏幕正中**、**跟随鼠标位置**或手动输入精确坐标并实时预览。

## 3. 五个高频效率场景

- **英文与中文拼音秒开应用**：直接输入应用英文名、中文名或拼音首字母回车启动。
- **即输即算智能计算器**：输入 `(1920*1080)/1e6`、`0xFF00 | 0xAA` 或 `4096 mib to gib`，回车即可复制结果。
- **光标超级面板**：复制任意 JSON 文本、JWT 令牌或 `#HEX` 颜色后按 **`Alt+Shift+C`**，在鼠标旁一键执行匹配工具。
- **一键分离置顶工具窗**：输入 `note`（随手记）或 `cb`（剪贴板历史）进入内联工具后按 **`Cmd/Ctrl+D`**，将其弹出为独立可缩放置顶窗口。
- **直达开发者工作台**：输入 `crypto`、`kdbx`、`share` 或 `topo` 打开密码学工作台、KeePass 密码库、HTTP 文件共享或本地网络拓扑。
