# 故障排查

> **语言**: [English](../en/troubleshooting.md) | 简体中文 · [文档首页](./README.md)

## Linux Wayland 下按下 `Alt+Space` 无法呼出主搜索框

- **原因**：Wayland 合成器默认禁止普通客户端全局监听键盘，需通过 `xdg-desktop-portal`（`GlobalShortcuts`）或桌面合成器自身快捷键设置转发。
- **解决方法**：
  1. `myL4uncher` 启动时会自动创建 `~/.local/share/applications/myL4uncher.desktop`（`Exec="<exe>" --toggle`）并向 XDG `GlobalShortcuts` 门户注册。
  2. 若当前合成器未实现 `GlobalShortcuts` 或 `Alt+Space` 已被系统窗口菜单占用，可在 KDE 系统设置 / GNOME 键盘设置 / Hyprland / Sway 中添加一条自定义全局快捷键，命令填写：
     ```bash
     /path/to/myl4uncher --toggle
     ```
     得益于单实例 IPC 锁，执行 `--toggle` 会在数毫秒内切换后台常驻实例的显示与隐藏。

## Wayland 下调节主搜索框唤起位置

- `myL4uncher` 内置针对 **KDE Plasma (KWin 5/6)**、**Hyprland** 与 **Sway** 的原生窗口定位与坐标回读适配（`internal/platformfx`）。
- 打开 **设置 -> 常规与外观**，点击 **显示主框预览**，直接按住主搜索框左侧闪电图标拖动，或切换到 **自定义坐标 / 拖拽记忆** 输入精确 `X` / `Y` 像素值后点击 **应用坐标**。

## Linux 在线更新提示需要 `sudo` 密码

- 升级 `.deb` / `.rpm` 系统包或替换 `/opt/`、`/usr/local/bin/` 下的二进制文件需要 root 权限。
- 当系统未安装 `pkexec` 或图形授权框被取消时，直接在 **设置 -> 索引与关于 -> 在线更新** 卡片内弹出的 `sudo` 密码框中输入当前用户密码并点击 **使用 sudo 安装** 即可；已通过 SHA-256 校验的安装包会保留在本地临时目录，无需重复下载。

## KeePass `.kdbx` 使用密钥文件解锁失败

- 请确认选择了创建该密码库时对应的密钥文件（支持 KDBX XML v1、带 32 字节 SHA-256 校验的 XML v2、64 字符十六进制密钥文件及原始二进制密钥文件），并确认该库创建时是否同时启用了「主密码 + 密钥文件」复合认证。
