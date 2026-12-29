<div align="center">

<img src="./assets/icon.png" alt="myL4uncher logo" width="96" height="96" />

# myL4uncher

**一站式跨平台桌面快速启动器与随手效率套件 — 集应用与拼音秒搜、智能计算换算、剪贴板历史、鼠标超级面板、KeePass 密码库、可加锁 Markdown 便签、局域网文件快传与本机网络查看于一体**

[![CI](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml/badge.svg)](https://github.com/scriptk1d/myL4uncher/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/scriptk1d/myL4uncher?include_prereleases&sort=semver&label=Release&color=10b981)](https://github.com/scriptk1d/myL4uncher/releases)
[![License](https://img.shields.io/badge/License-MIT-blue)](./LICENSE)

[English](./README.md) | **简体中文**

[中文用户手册](./docs/zh-CN/README.md) · [User Manual (EN)](./docs/en/README.md) · [快捷键与命令行](./docs/zh-CN/reference.md) · [常见问题](./docs/zh-CN/faq.md) · [下载发布版](https://github.com/scriptk1d/myL4uncher/releases)

</div>

---

`myL4uncher` 将日常最高频的桌面操作浓缩进一个 **`Alt+Space`** 快捷键中，全面支持 **Windows**、**macOS** 与 **Linux**：
1. **随叫随到的桌面快捷入口与鼠标超级面板**：输入英文、中文或拼音首字母秒开本地软件，边打字边算出算式与单位换算结果，按 `Tab` 快速穿梭本地文件夹，用简短前缀直达网站搜索；复制任何内容后按 **`Alt+Shift+C`**，即可在鼠标指针旁直接弹出最匹配的处理工具。
2. **开箱即用的本地效率与安全工具箱**：无需安装插件、默认完全离线，内置**剪贴板历史管理**（自动跳过复制的密码）、兼容主流客户端的 **KeePass `.kdbx` 密码库与实时两步验证码**、支持单篇独立密码上锁与云同步的 **Markdown 随手记**、**JSON 美化提取 / 双文件对比 / 80+ 种编码加解密工作台**、带网页拖拽上传与口令保护的 **局域网临时文件共享**，以及直观展示本机网卡网速、路由与活跃进程连接的 **网络状态查看器**。

## 核心功能一览

| 使用场景 | 内置工具 | 功能亮点 | 使用指南 |
| :--- | :--- | :--- | :--- |
| **秒开软件与网页快搜** | 应用启动器、网页快搜 | 支持英文、汉字及拼音全拼/首字母检索本地软件；支持为任意功能自定义顺手触发词；搜索框可自由拖拽并自动记住位置；输入 `bd `、`g `、`gh ` 等前缀直接打开浏览器搜索 | [启动器与偏好设置](./docs/zh-CN/manual/launcher-and-settings.md) |
| **复制即用与剪贴板历史** | 超级面板、剪贴板管理器 | 复制 JSON、网址、时间戳、色值、文件或截图后按 `Alt+Shift+C`，在鼠标旁即刻弹出对应工具；分栏搜索与预览近期复制的文字、图片和文件（自动跳过密码），一键固定收藏或流转至其他工具 | [日常工具与文件浏览](./docs/zh-CN/manual/utilities-and-files.md) |
| **随手计算、换算与查文件** | 智能计算器、本地文件浏览 | 即输即算数学表达式、百分比、十/十六/八/二进制同步换算，以及存储容量/长度/重量/温度/时间换算；输入路径按 `Tab` 补全跳转目录、实时过滤文件名、macOS 空格预览及一键双文件对比 | [日常工具与文件浏览](./docs/zh-CN/manual/utilities-and-files.md) |
| **账号密码与两步验证码** | KeePass 密码库 (`.kdbx`) | 打开或新建标准 `.kdbx` 密码库，支持主密码与密钥文件解锁；按文件夹分组管理账号、一键生成高强度随机密码；每秒自动刷新 6–8 位两步动态验证码，跨电脑/手机客户端无缝通用 | [编码工具与密码库](./docs/zh-CN/manual/crypto-and-keepass.md) |
| **格式化、对比与编码处理** | JSON 工具、文本对比、编码加解密台 | JSON 一键美化、压缩、排序与深层字段提取；双栏并排对比两段文本或两个文件差异；计算文件校验值（MD5/SHA-256/SHA-512）；解析 JWT 与时间戳；自由组合 80+ 种编码、压缩与加解密步骤 | [编码工具与密码库](./docs/zh-CN/manual/crypto-and-keepass.md) |
| **随手记、私密上锁与取色** | 树形 Markdown 便签、取色器、图片配色 | 左侧多级文件夹管理标准 `.md` 笔记，支持为私密笔记单独设密码上锁，按 `Cmd/Ctrl+D` 弹出为常驻桌面的置顶便签窗，并支持多设备云端存储同步；内置取色转换器、文字对比度检查与截图主色调提取 | [便签与取色工具](./docs/zh-CN/manual/notes-and-sharing.md) |
| **局域网传文件与看网络** | 局域网文件共享、本机网络查看器 | 一键把任意文件夹变成局域网网页共享站，手机和同事浏览器打开即可拖拽上传多个文件、整目录打包 `.zip` 下载，支持访问口令保护与终端 `curl`/`wget` 命令；免管理员权限查看本机网卡实时网速、网关、监听端口与活跃连接 | [文件共享与网络查看](./docs/zh-CN/manual/network-topology.md) |

---

## 高效交互速览

| 交互方式 | 快捷键 / 触发方式 | 体验亮点 |
| :--- | :--- | :--- |
| **随处呼出与再按即关** | `Alt + Space` | 在任何界面下呼出清爽的单行搜索框；已打开时再按一次 `Alt + Space` 立即收起 |
| **鼠标跟随超级面板** | `Alt + Shift + C` | 自动识别你刚复制的内容类型，在鼠标指针旁直接给出最匹配的操作选项 |
| **弹出独立置顶工具窗** | `Cmd/Ctrl + D` | 将当前正在使用的内联工具弹出为可自由缩放、可一键**窗口置顶**的独立小窗，立刻腾出主搜索框 |
| **空输入展开常用工具** | `↓` *(搜索框为空时)* | 不用打字，按一下方向键即可展开你收藏和最近最常使用的工具 |
| **快捷菜单与配色切换** | `Cmd/Ctrl + K` | 快速执行当前工具菜单动作，或在跟随系统、深浅色与数十款精选配色主题间实时切换 |
| **即输即算与当前时间戳** | 直接输入算式或 `now` | 在搜索框输入 `20% of 450`、`4096 mib to gib`、`0xFF00 \| 0xAA` 或 `now`，按回车即复制结果 |
| **偏好设置与在线更新** | `Cmd/Ctrl + ,` | 调整中英语言、界面缩放（`80%`–`150%`）、快捷键、自定义触发词、便签云同步，并在应用内一键检测升级新版本 |

---

## 快速上手

### 1. 下载即用

前往 **[GitHub Releases](https://github.com/scriptk1d/myL4uncher/releases)** 下载对应系统的安装包或绿色便携包，无需额外配置环境，装好即用：

- **Windows（`x64` / `ARM64`）**：运行 Setup 安装程序（`.exe`），或下载便携版 `.zip` 解压即用。
- **macOS（Apple Silicon 与 Intel 通用版）**：打开 `.dmg` 将 **myL4uncher** 拖入 **应用程序（Applications）**，首次启动按提示开启**辅助功能**权限以启用全局快捷键。
- **Linux（`x64` / `ARM64` / `LoongArch64`）**：支持 `.deb`、`.rpm`、`PKGBUILD`、`.flatpak` 安装包以及免安装 `.tar.gz` 归档。

### 2. 开始第一次操作

按下 **`Alt+Space`** 呼出主搜索框（按住左侧闪电图标可随时将它拖到你最顺眼的屏幕位置）：
- 输入任意软件英文名、中文名或拼音首字母，按 **`Enter`** 立即启动。
- 输入 `128 * 24` 或 `100 c to f`，按 **`Enter`** 直接复制计算结果。
- 输入 `note`、`cb`、`kdbx`、`crypto`、`share` 或 `topo`，进入对应的效率工具箱。

*（在由桌面统一接管全局快捷键的 Linux Wayland 环境中，只需将系统自定义快捷键绑定为 `myl4uncher --toggle` 即可，详见 [安装与上手指南](./docs/zh-CN/getting-started.md)。）*

### 3. 应用内一键升级

随时打开 **设置（`Cmd/Ctrl+,`）-> 索引与关于 -> 在线更新**，即可在**稳定版**或**预览版**通道下检查更新并自动完成安装与重启。

---

## 用户文档指引

直接在仓库中浏览完整的中英双语用户手册：

- **[功能概览](./docs/zh-CN/overview.md)** — 了解主搜索框、独立置顶工具窗、鼠标超级面板与设置中心的协作方式
- **[安装与上手](./docs/zh-CN/getting-started.md)** — 三大系统详细安装步骤、搜索框位置调节与 5 个高频入门场景
- **[分模块使用指南](./docs/zh-CN/README.md#分模块使用指南)** — 5 篇按日常任务拆分的完整操作说明：
  1. [主搜索框、超级面板与偏好设置](./docs/zh-CN/manual/launcher-and-settings.md)
  2. [计算器、剪贴板历史、文件浏览与网页快搜](./docs/zh-CN/manual/utilities-and-files.md)
  3. [编码转换、JSON/文本对比与 KeePass 密码库](./docs/zh-CN/manual/crypto-and-keepass.md)
  4. [取色器、图片配色提取、加密便签与云同步](./docs/zh-CN/manual/notes-and-sharing.md)
  5. [局域网文件共享与本机网络状态查看](./docs/zh-CN/manual/network-topology.md)
- **[隐私与权限说明](./docs/zh-CN/security-and-permissions.md)** — 默认离线隐私保护、密码库与加锁便签安全说明及系统升级权限提示
- **[故障排查](./docs/zh-CN/troubleshooting.md)** 与 **[常见问题 (FAQ)](./docs/zh-CN/faq.md)** — Linux Wayland 快捷键绑定、密码库解锁排查与本地数据存放位置
- **[快捷键与命令行参数速查](./docs/zh-CN/reference.md)** — 全部默认快捷键列表与 `--toggle` / `--super` / `--feature` 调用参数
- **[版本更新记录](./docs/features/RELEASE_HIGHLIGHTS.md)** · **[安全反馈策略](./SECURITY.md)**

---

## 许可证与版权

Copyright © 2026 **scriptk1d** ([GitHub](https://github.com/scriptk1d))。

本项目基于 **[MIT License](./LICENSE)** 发布。
