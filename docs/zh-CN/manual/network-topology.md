# 多网卡 HTTP 临时文件共享与实时本地网络拓扑分析

> **语言**: [English](../../en/manual/network-topology.md) | 简体中文 · [文档首页](../README.md)

## HTTP 局域网临时文件共享（`fileshare.http`）

基于 `pkg/httpfileshare` 与 `pkg/sysfallback` 构建：
- **多网卡绑定与局域网地址枚举**：支持绑定 `0.0.0.0`（自动列出本机所有活跃局域网/虚拟网卡访问链接）或指定单网卡 IP 与端口，并支持端口占用自动顺延。
- **网页端与命令行双工作流**：
  - **响应式网页端**：深色目录浏览界面，支持面包屑导航、文件名即时筛选、新建文件夹、多文件拖拽上传进度条及整个目录流式打包 `.zip` 下载。
  - **CLI 命令行**：自动生成已完成 Shell 安全转义的 `curl` 与 `wget` 命令，原生支持 HTTP `Range` 断点续传下载与 `PUT` 上传。
- **安全访问控制**：支持可选 PIN 访问口令（恒定时间 HMAC-SHA256 Cookie + HTTP Basic Auth + 按 IP 暴力破解限流与自动清理）、只读/允许上传模式切换、单次上传大小上限及严格的 `ConfineLocalPathWithSymlinkCheck` 符号链接防逃逸隔离。

## 本地网络信息与拓扑图（`nettopo.local`）

基于 `pkg/nettopo` 在 Linux、macOS 与 Windows 上免 root 采集本机实时网络状态：
- **自适应比例拓扑画布**：直观绘制本机节点、物理与虚拟网卡（自动分类 `WAN`、`LAN`、`WireGuard`、`Bridge`、`Tunnel`、`Loopback` 并计算实时收发速率）、路由下一跳网关、监听端口（含暴露范围标识）及活跃入站/出站远端连接。
- **保持滚动位置的实时详情表**：支持切换至详情表格视图或点击节点联动检查，涵盖 **网卡接口**、**监听端口**、**活跃连接**、**路由表** 与 **ARP 邻居缓存表** 五大实时表格；3 秒自动刷新时完整保留当前 `ScrollView` 滚动位置，绝不跳回表头。
