# 快捷键与命令行参数速查

> **语言**: [English](../en/reference.md) | 简体中文 · [手册首页](./README.md)

## 默认快捷键一览

| 快捷键 | 生效范围 | 作用 |
| :--- | :--- | :--- |
| `Alt + Space` | 全局任意位置 | 呼出主搜索框；已显示时再次按下立即收起 |
| `Alt + Shift + C` | 全局任意位置 | 在鼠标位置弹出或关闭超级面板 |
| `↓` *(下方向键)* | 主搜索框 *(输入为空时)* | 展开已固定与最常使用的内建工具 |
| `Enter` | 搜索框 / 超级面板 | 打开或执行当前选中的条目 |
| `Cmd/Ctrl + 1..9` *(超级面板内直接按 `1..9`)* | 搜索框 / 超级面板 | 直接执行列表第 `1` 至第 `9` 项 |
| `Cmd/Ctrl + D` | 主搜索框 | 将当前内联打开的工具弹出为独立可缩放、可置顶窗口 |
| `Cmd/Ctrl + K` | 搜索框 / 独立工具窗 | 打开快捷动作菜单与实时主题配色切换 |
| `Cmd/Ctrl + Shift + V` | 主搜索框 | 将当前系统剪贴板内容挂载到搜索框 |
| `Cmd/Ctrl + ,` | 主搜索框 | 打开设置中心 |
| `Alt + Up` | 文件浏览 | 返回上一级文件夹 |
| `Escape` | 搜索框 / 独立工具窗 | 逐级返回：关闭菜单 -> 清空筛选 -> 退出内联工具 -> 清空搜索词 -> 隐藏搜索框 |

以上全局呼出热键以及 12 项单工具直达快捷键，均可在 **设置 -> 全局快捷键** 中自由修改。

## 命令行调用参数

当 `myL4uncher` 已在后台运行时，在终端或系统自定义快捷键中执行以下命令会立即控制运行中的窗口：

| 命令 | 作用 |
| :--- | :--- |
| `myl4uncher` | 启动 `myL4uncher` |
| `myl4uncher --silent` | 静默启动并驻留系统托盘（启动时不弹出搜索框） |
| `myl4uncher --toggle` | 切换主搜索框的显示与隐藏状态 |
| `myl4uncher --show` | 显示并聚焦主搜索框 |
| `myl4uncher --hide` | 隐藏主搜索框 |
| `myl4uncher --super` | 弹出或关闭鼠标超级面板 |
| `myl4uncher --settings` | 直接打开设置窗口 |
| `myl4uncher --feature <功能代号>` | 直接打开指定的内建工具（代号见下表） |

### `--feature <功能代号>` 对照表

| 功能代号 | 对应打开的工具 |
| :--- | :--- |
| `clipboard.history` | 剪贴板历史管理器 |
| `notes.scratchpad` | 树形便签与 Markdown 笔记 |
| `calc.pad` | 智能计算与单位换算 |
| `navigator.files` | 本地文件与目录浏览 |
| `color.convert` | 颜色选择器与色值转换 |
| `color.image_info` | 图片信息与主色板提取 |
| `crypto.workbench` | 编码与加解密工作台 |
| `crypto.json` | JSON 格式化与字段提取 |
| `crypto.diff` | 文本与文件差异对比 |
| `keepass.vault` | KeePass 密码库管理器 (`.kdbx`) |
| `fileshare.http` | HTTP 局域网文件共享 |
| `nettopo.local` | 本机网络信息与连接拓扑 |
