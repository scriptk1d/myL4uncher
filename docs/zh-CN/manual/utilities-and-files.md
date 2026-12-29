# 智能计算器、剪贴板历史、快速文件导航与网页快搜

> **语言**: [English](../../en/manual/utilities-and-files.md) | 简体中文 · [文档首页](../README.md)

## 智能计算与进制/单位转换（`calc.pad`）

支持在主搜索栏直接求值，也可输入关键字 `calc` 进入带历史纸带的计算工作区：
- **数学函数**：`+`、`-`、`*`、`/`、`%`、`^`、括号及 `sqrt`、`abs`、`sin`、`cos`、`tan`、`log`、`ln`、`exp`、`round`、`floor`、`ceil`、`hypot`、`deg`、`rad`、`pi`、`e`。
- **百分比运算**：`20% of 450`、`200 + 15%`、`500 - 12%`。
- **程序员多进制与位运算**：支持 `0xFF`、`0b1010`、`0o755` 输入及 `and`、`or`、`xor`、`<<`、`>>` 位运算，同时输出 `DEC`、`HEX`、`OCT`、`BIN` 结果。
- **物理与数据单位换算**：数据容量（`b`、`kb`、`mb`、`gb`、`tb`、`kib`、`mib`、`gib`、`tib`）、长度（`mm`、`cm`、`m`、`km`、`in`、`ft`、`yd`、`mi`）、质量（`mg`、`g`、`kg`、`oz`、`lb`）、温度（`c`、`f`、`k`）与时间（`ms`、`s`、`min`、`h`、`d`）。

## 剪贴板历史管理器（`clipboard.history`）

输入 `cb` / `clip` 或通过全局快捷键唤起：
- **隐私安全过滤**：自动跳过密码管理器写入的敏感标记内容（`org.nspasteboard.ConcealedType`、`ExcludeClipboardContentFromMonitorProcessing`、`x-kde-passwordManagerHint`）。
- **分类筛选与分栏预览**：支持按「全部 / 文本 / 图片 / 文件 / 已固定」筛选，子输入框全文过滤，右侧提供代码高亮文本或 SHA-256 去重 PNG 图片预览，并支持一键投递至 **JSON 工作台**（`crypto.json`）、**随手记**（`notes.scratchpad`）或 **图片取色**（`color.image_info`）。

## 本地文件快速浏览与网页快搜（`navigator`）

- **异步目录浏览器（`navigator.files`）**：在主搜索栏输入 `~/`、`/` 或 `C:\` 路径（按 `Tab` 自动补全目录）或输入 `files` 进入。目录读取在后台线程异步执行不阻塞 GPU 渲染，支持子输入框实时过滤文件名、显示/隐藏点文件、`Alt+Up` 返回上级、macOS Quick Look、定位文件、移入回收站，以及将选中文件一键送入 **哈希校验**（`crypto.hash`）或 **双文件 Diff 对比**（`crypto.diff`）。
- **网页快搜 Bangs（`navigator.open`）**：输入 `<前缀> <关键词>`（例如 `gh scriptk1d/nothing`、`bd 天气`）或直接粘贴 URL，回车即在系统默认浏览器打开。
