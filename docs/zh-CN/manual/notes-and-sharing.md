# 取色与图片主色板提取、加密 Markdown 便签与 S3/OSS 云同步

> **语言**: [English](../../en/manual/notes-and-sharing.md) | 简体中文 · [文档首页](../README.md)

## 取色转换器与图片分析（`color.convert`、`color.image_info`）

- **取色与颜色转换器（`color.convert`）**：输入 `#HEX`、`rgb(...)`、`hsl(...)` 自动触发或输入 `color` 打开。实时同步 HSV 拾色滑块与 `HEX`、`RGB`、`HSL`、感知均匀 `OKLCH` 及 WCAG 前景/背景对比度评级。
- **图片分析与主色板提取（`color.image_info`）**：剪贴板含图片或选中图片文件时自动匹配（关键字 `imginfo`）。展示分辨率、宽高比、格式与体积，并提取主色板（`HEX`、`RGB`、`OKLCH`、占比 `%`），支持一键复制色值或跳入取色器微调。

## 树形加密 Markdown 便签与 OSS 云同步（`notes.scratchpad`）

输入 `note` / `pad` 内联打开，或按 `Cmd/Ctrl+D` 分离为独立置顶便签窗口：
- **多级文件夹树与三视图模式**：支持多级目录创建、重命名、搜索过滤，以及 **编辑 / 分栏对照 / Markdown 渲染预览** 自由切换。
- **单篇独立口令 `AES-256-GCM` 加密（`.md.enc`）**：可对任意敏感笔记单独加锁（`PBKDF2-HMAC-SHA256` 派生密钥 + 随机盐与 Nonce 的 `AES-256-GCM` 认证加密），未加密笔记仍保持标准明文 `.md` 文件以便外部编辑器直接读写。
- **多云 S3 / OSS 对象存储同步**：在 **设置 -> 便签与 OSS 同步** 中支持 **阿里云 OSS**、**腾讯云 COS**、**AWS S3**、**Cloudflare R2** 及 **MinIO / 自定义 S3 兼容存储**（支持 Virtual-Hosted 与 Path-Style 寻址、后台定时同步与编辑后自动入队同步）。
