# 安装与上手

> **语言**: [English](../en/getting-started.md) | 简体中文 · [手册首页](./README.md)

## 1. 下载与安装

前往 **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)** 下载对应系统的安装包：

- **Windows**：
  - 双击运行 `myl4uncher-v*-windows-amd64-setup.exe`（或 `arm64`）安装，也可下载 `myl4uncher-v*-windows-amd64-portable.zip` 解压即用。
- **macOS**：
  - 打开 `myl4uncher-v*-macos-universal.dmg`（或 `arm64` / `amd64`），将 **myL4uncher.app** 拖入 **Applications（应用程序）** 文件夹。
  - 首次启动时按系统提示授予**辅助功能（Accessibility）**权限，以便在其他软件前台时也能响应全局呼出快捷键。
- **Linux**：
  - **Ubuntu / Debian / Mint**：`sudo apt install ./myl4uncher-v*-linux-amd64.deb`
  - **Fedora / RHEL / openSUSE**：`sudo dnf install ./myl4uncher-v*-linux-amd64.rpm`
  - **Arch Linux**：下载 `myl4uncher-v*-linux-amd64-PKGBUILD`（重命名为 `PKGBUILD`）后执行 `makepkg -si`
  - **Flatpak**：`flatpak install --user ./myl4uncher-v*-linux-amd64.flatpak`
  - **绿色便携包**：解压 `myl4uncher-v*-linux-amd64.tar.gz` 后运行 `./myl4uncher`

## 2. 调整搜索框的显示位置

1. 按 **`Alt+Space`** 呼出搜索框（再按一次 **`Alt+Space`** 可关闭）。
2. 按住搜索框最左侧的**闪电图标**拖动，就能把它放在屏幕任意位置并自动记住坐标。
3. 如果你更喜欢固定居中或跟随鼠标弹出，打开 **设置（`Cmd/Ctrl+,`）-> 常规与外观**，即可在 **居中偏上**、**屏幕正中**、**跟随鼠标位置** 或精确 **X / Y 像素坐标** 之间自由切换并实时预览。

## 3. 立即可试的 5 个高频用法

1. **拼音秒开软件**：按 `Alt+Space`，输入软件英文名、中文名或拼音首字母（例如输入 `wx`、`zd`、`code`），回车即开。
2. **随手算账与换算**：直接输入 `20% of 450`、`(1920*1080)/1e6` 或 `16 gb to mib`，结果实时显示，按回车即可复制。
3. **复制即用的超级面板**：复制一段 JSON、一串时间戳或一个 `#HEX` 颜色值，按 **`Alt+Shift+C`** 直接在鼠标旁选择对应处理工具。
4. **桌面置顶便签贴**：输入 `note` 回车打开随手记，再按 **`Cmd/Ctrl+D`** 将便签弹出并点击置顶，边看资料边记录。
5. **打开专业工具箱**：输入 `crypto`、`kdbx`、`share` 或 `topo`，一键打开编码与加解密工作台、KeePass 密码库、局域网文件共享或本机网络查看器。
