# 截图、贴图、标注与自定义能力验收矩阵 (`feature-matrix.md`)

> **执行说明与状态口径**
> - **参考环境说明**：当前构建与自动化测试运行在无头 Linux 沙箱（Ubuntu 24.04，无桌面参考程序运行环境）。按照验收约定，凡依赖参考运行环境实测核对语义、默认键位、菜单名称或 OS 桌面合成器实机表现的条目，**一律不标为 `已兼容`**，而是据实标注为 **`待实测`**（已具备完整实现与自动化单测，但尚待目标桌面环境对比实测）或 **`已实现／有差异`**（存在明确语义差异或平台限制）或 **`未实现`**。
> - **统一架构**：截图、标注、贴图共用 [`pkg/screencap.Document`](../pkg/screencap/annotations.go) 渲染管线；选区裁剪与取色在物理像素坐标完成，界面与工具栏按 DIP 渲染；快捷键、托盘、CLI 与触发角共享 [`internal/app`](../internal/app/app.go) 命令分发处理器；截屏提交统一走 [`CommitCapture`](../internal/app/snip_overlay.go)。

---

## 1. 截图（C01 – C29）

| ID | 功能 | 实现入口 | 参考版本 | 状态 | 实测结果与差异说明 | 测试用例 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| C01 | 自由矩形区域截屏 | `internal/app/snip_overlay.go` (`onCanvasPointer`, `normalizeDIPRectWithRatio`, `dipRectToImageRect`) | 待实机对照 | `待实测` | 反向拖选、单像素边界、2x HiDPI 物理像素裁剪已通过单测；跨屏负坐标与混合 DPI 需在双屏桌面实测 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation`, `TestSnipOverlaySession` |
| C02 | 窗口检测 | `pkg/screencap/windows*.go` (`DetectWindows`, `WindowAtPoint`), `internal/app/snip_overlay.go` (`updateHoverWindow`) | 待实机对照 | `待实测` | 窗口检测与截屏解耦且异步加载、排除自身进程；DWM 阴影边框、最大化与跨屏遮挡需实机核实 | `TestWindowDetection` |
| C03 | 界面元素检测 | `pkg/screencap/elements*.go` (`DetectElements`), `internal/app/snip_overlay.go` (`updateHoverWindow`) | 待实机对照 | `待实测` | 控件命中失败自动降级到窗口或手动框选，已映射采集坐标；Windows UIA / Linux AT-SPI 实机树深度待测 | `TestUIElementHierarchy`, `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C04 | 延时截屏 | `internal/app/snip_overlay.go` (`StartDelayedSnip`, `StartSnipWithOptions`, `CancelPendingDelay`) | 待实机对照 | `待实测` | 支持倒计时取消与重复触发覆盖前一次定时器；倒计时期间展开系统菜单截取需桌面实测 | `TestDelayedSnipCancellation`, `TestProCLIAndHotCorners` |
| C05 | 自定义尺寸截屏 | `internal/app/snip_overlay.go` (`SnipLaunchOptions.CustomW/H`), `internal/app/cli.go` (`--size`) | 待实机对照 | `已实现／有差异` | 支持 CLI/启动预设居中宽高与超屏钳位；尚未持久化「上次自定义尺寸预设列表」 | `TestProCLIAndHotCorners` |
| C06 | 白板模式 | `pkg/screencap/capture.go` (`NewWhiteboard`), `internal/app/snip_overlay.go` (`StartWhiteboardSnip`) | 待实机对照 | `待实测` | 使用纯白底图复用全部标注/复制/保存/贴图管线；与桌面截屏会话切换语义待核实 | `TestWhiteboardAndTransparentExport` |
| C07 | 捕捉光标图案 | `pkg/screencap/capture*.go` (`CaptureOptions.IncludeCursor`), `internal/app/snip_overlay.go` | 待实机对照 | `已实现／有差异` | 已向平台采集后端传递 `IncludeCursor`；尚未将光标作为独立图元叠加层单独记录热点与后处理防重绘 | `TestProCLIAndHotCorners` |
| C08 | 重复上一次截屏区域 | `internal/app/snip_overlay.go` (`StartRepeatLast`, `LastSelection`, `rememberSelection`) | 待实机对照 | `待实测` | 独立于历史回放，仅在 `CommitCapture` 成功后更新上次选区并对当前显示器范围钳位 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C09 | 精确控制光标移动 | `internal/app/snip_overlay.go` (`onKey` `nudge`) | 待实机对照 | `待实测` | 方向键 / WASD 按 `1/sx` 逐物理像素步进（Ctrl 10 物理像素），不受鼠标加速影响；支持移动光标、移动选区与 Shift/Alt 调边 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C10 | 重放截图历史 | `pkg/screencap/history.go` (`HistoryStore`), `internal/app/snip_overlay.go` (`stepHistoryReplay`) | 待实机对照 | `待实测` | 持久化底图 + 相对坐标可二次编辑标注数组，支持 `,`/`.` 前后翻阅与上限淘汰 | `TestHistoryStoreAndReplay` |
| C11 | 自动保存 | `internal/app/snip_overlay.go` (`maybeAutoSave`, `recordCommitSideEffects`), `pkg/screencap/effects.go` (`SaveImage`) | 待实机对照 | `待实测` | 仅在复制/贴图/复制为文件成功提交后独立触发（显式保存不重复写），原子写入且自动防同名覆盖 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C12 | 快速保存 | `internal/app/snip_overlay.go` (`CommitCapture(DestQuickSave)`), `pkg/screencap/effects.go` (`SaveImage`) | 待实机对照 | `待实测` | 与自动保存独立配置；写入失败时原样报错、不关闭覆盖层、不污染历史、不标记保存成功 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation`, `TestAcceptanceChain_ExternalAppAndAnnotations` |
| C13 | 文字识别 | `pkg/screencap/extract.go` (`ExtractText`), `internal/app/snip_overlay.go` (`runQuickOCR`) | 待实机对照 | `已实现／有差异` | 100% 本地调用 `tesseract` 或 Windows WinRT OCR（不上传）；无本地引擎时返回提示错误；包含已渲染标注 | `TestExtractAndExternalApp` |
| C14 | 二维码／条形码识别 | `pkg/screencap/qr_decode.go` (`decodeBarcodeBuiltIn`), `pkg/screencap/extract.go` (`DecodeBarcode`), `internal/app/snip_overlay.go` (`runQuickQR`) | 待实机对照 | `待实测` | 100% 纯 Go 内置离线解码（`gozxing`：多码 QR / Code128 / Code39 / EAN / UPC / DataMatrix / Aztec，零外部依赖），自动静区补白、暗黑反色、2x 放大与 90°/180°/270° 旋转重试；仅展示/复制文本绝不自动执行链接 | `TestBuiltInQRAndBarcodeDecoding`, `TestExtractAndExternalApp` |
| C15 | 超级截屏 | `pkg/screencap/stitch.go` (`ScrollStitchSession`), `internal/app/snip_overlay.go` (`StartSuperSnip`, `appendScrollStitchFrame`) | 待实机对照 | `已实现／有差异` | 当前已实现滚动长图拼接与独立入口；按住修饰键全局直接拖拽启动并松键提交需 OS 底层钩子实测 | `TestScrollStitchVertical` |
| C16 | 圆角矩形截图 | `pkg/screencap/effects.go` (`ApplyRoundedCorners`, `SaveImage`), `internal/app/snip_overlay.go` (`applyExportTransforms`) | 待实机对照 | `待实测` | 导出阶段抗锯齿圆角遮罩 + 选区框实时预览；PNG 保持透明角，JPEG 自动白底合成 | `TestAcceptanceChain_TransparentContent`, `TestWhiteboardAndTransparentExport` |
| C17 | 检测界面父／子元素 | `pkg/screencap/elements.go` (`ElementStackAtPoint`), `internal/app/snip_overlay.go` (`stepElementHierarchy`) | 待实机对照 | `待实测` | 滚轮 / `Tab` / `[` `]` 沿嵌套元素栈上下切换，无候选时保留当前框；重叠与最大层级待桌面实测 | `TestUIElementHierarchy`, `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C18 | 刷新截图 | `internal/app/snip_overlay.go` (`refreshBaseCapture`), `pkg/screencap/annotations.go` (`RefreshBaseImage`) | 待实机对照 | `待实测` | `F5` / `Ctrl+R` 隐藏自身覆盖层重采桌面并恢复窗口，保留选区与全部标注；控件候选自动重扫待桌面实测 | `TestProSnipSessionInteractions` |
| C19 | 输入截屏区域尺寸 | `internal/app/snip_overlay.go` (`openDimEditor`, `applyDimEditor`) | 待实机对照 | `待实测` | `Ctrl+G` 弹出内联尺寸输入，保持左上角锚点并钳位超屏，非法/零值安全忽略 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C20 | 切换尺寸单位 px / dip | `pkg/screencap/elements.go` (`FormatDimension`), `internal/app/snip_overlay.go` (`onKey` `KeyU`) | 待实机对照 | `待实测` | 显示与输入共用 `dispScale` 转换，往返切换不改动选区；裁剪严格按物理像素 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C21 | 活动窗口截屏 | `internal/app/snip_overlay.go` (`StartActiveWindowSnip`), `pkg/screencap/windows*.go` | 待实机对照 | `待实测` | 在打开自身覆盖层之前探测前台活动窗口并锁定选区进入编辑；无有效窗口时降级全屏 | `TestProCLIAndHotCorners` |
| C22 | 固定截图区域长宽比 | `pkg/screencap/elements.go` (`ConstrainRect`), `internal/app/snip_overlay.go` (`normalizeDIPRectWithRatio`, `applyHandleResizeWithRatio`) | 待实机对照 | `待实测` | 支持自由/1:1/4:3/3:2/16:9/21:9 比例锁定与解除，约束框选与 8 向手柄缩放 | `TestAspectRatioAndDimensionFormat` |
| C23 | 透明白板模式 | `pkg/screencap/capture.go` (`NewTransparentWhiteboard`), `internal/app/snip_overlay.go` (`rebuildRenderedBitmap`) | 待实机对照 | `待实测` | 棋盘格仅用于覆盖层预览，RGBA 导出零污染；JPEG 降级白底合成已通过单测 | `TestAcceptanceChain_TransparentContent` |
| C24 | 带阴影／边框保存 | `pkg/screencap/effects.go` (`ApplyBorderAndShadow`), `internal/app/snip_overlay.go` (`applyExportTransforms`) | 待实机对照 | `待实测` | 导出阶段扩展画布，圆角阴影与镂空边框不污染透明白板内部像素，不改变原始选区 | `TestAcceptanceChain_TransparentContent` |
| C25 | 原生分享（Windows 10+） | `pkg/screencap/share_windows.go`, `pkg/screencap/share_other.go`, `internal/app/snip_overlay.go` (`DestNativeShare`) | 待实机对照 | `待实测` | Windows 调起系统原生分享入口，非 Windows 明确返回不支持错误（不改自动上传）；需 Win10/11 实测 | `TestShareNonWindowsError` |
| C26 | 配合 Listary 手动保存 | `internal/app/snip_overlay.go` (`commitManualSaveAsAsync`) | 待实机对照 | `待实测` | 启用 `HideOnManualSave` 时弹出另存为对话框前隐藏覆盖层；取消或失败后自动重新显示并完整保留选区/标注/工具 | `TestProSnipSessionInteractions` |
| C27 | 自定义命令发送到其他应用 | `pkg/screencap/extract.go` (`SendToExternalApp`, `SendToExternalAppWithOptions`) | 待实机对照 | `待实测` | 严格使用 `exec.CommandContext` 参数数组（零 Shell 拼接），支持 `{file}`/`%s`/`{dir}`/`{name}`、空格/Unicode 路径、启动失败报错与可选临时文件清理 | `TestAcceptanceChain_ExternalAppAndAnnotations` |
| C28 | 复制、手动保存、直接贴图、取消 | `internal/app/snip_overlay.go` (`CommitCapture`, `renderFinalSelection`, `recordCommitSideEffects`) | 待实机对照 | `待实测` | 统一 `CommitCapture(dest)` 渲染与提交；失败或取消绝不写入历史或更新上次选区 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| C29 | 放大镜和截图取色 | `internal/app/snip_overlay.go` (`drawMagnifierLoupe`, `onKey` `KeyC`/`KeyTab`), `pkg/screencap/effects.go` (`SamplePixel`) | 待实机对照 | `待实测` | 采样 `doc.Base` 原始像素而非暗遮罩；贴近屏幕边缘自动翻转定位；支持 HEX/RGB/HSL 复制 | `TestSnipOverlaySession` |

---

## 2. 贴图（P01 – P22）

| ID | 功能 | 实现入口 | 参考版本 | 状态 | 实测结果与差异说明 | 测试用例 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| P01 | 剪贴板内容贴为置顶窗口 | `internal/builtin/screenshot/screenshot.go` (`PinFromClipboard`, `PinFromCLI`), `pkg/screencap/pin.go` | 待实机对照 | `待实测` | 支持位图、颜色文本、文字、文件、网页图片与 GIF，与截图贴图共用同一 `PinItem`/`pinWindowHost`；空内容不建窗 | `TestPinManagerProWorkflow`, `TestAcceptanceChain_PinLifecycleAndBackup` |
| P02 | 调整大小／透明度 | `pkg/screencap/pin.go` (`ZoomPct`, `Opacity`), `internal/app/pin_window.go` (`OnScroll`, `OnKey` `0`/`-`/`=`) | 待实机对照 | `待实测` | 缩放（10%–500%）与透明度（0.10–1.00）独立存储与钳位，支持 `0` 键复位与跨屏 DPI 逻辑尺寸 | `TestPinManagerProWorkflow` |
| P03 | 旋转／镜像 | `pkg/screencap/pin.go` (`RotationSteps`, `FlipH`, `FlipV`, `WindowToSourcePoint`), `pkg/screencap/effects.go` | 待实机对照 | `待实测` | 原图无损保留不反复重采样；支持逆坐标命中、裁剪映射与带变换导出 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P04 | 固定尺寸快速缩略图 | `pkg/screencap/pin.go` (`ToggleFixedThumbnail`), `internal/app/pin_window.go` (`toggleThumbnail`) | 待实机对照 | `待实测` | 按长边限长缩放，退出缩略图后精确恢复进入前位置、尺寸与缩放比例 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P05 | 贴图分组 | `pkg/screencap/pin.go` (`CreateGroup`, `SetActiveGroup`, `MovePinToGroup`, `SetGroupVisible`) | 待实机对照 | `待实测` | 组成员关系与显隐独立存储，新建贴图进入当前活动组 | `TestPinManagerProWorkflow`, `TestAcceptanceChain_PinLifecycleAndBackup` |
| P06 | 取消／启用置顶 | `pkg/screencap/pin.go` (`AlwaysOnTop`), `internal/app/pin_window.go` (`OpenOrSyncPin`) | 待实机对照 | `待实测` | 独立切换 `SetAlwaysOnTop` / Wayland keepAbove，不销毁文档不改坐标 | `TestPinWindowLifecycle` |
| P07 | 自由尺寸缩略图 | `pkg/screencap/pin.go` (`ToggleFreeThumbnail`, `FreeThumbW/H`), `internal/app/pin_window.go` | 待实机对照 | `待实测` | 逐图记忆自由缩略图尺寸，不修改原 `ZoomPct`，可与固定缩略图互切并恢复原状态 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P08 | 贴图裁剪 | `internal/app/pin_window.go` (`commitPinCrop`), `pkg/screencap/pin.go` (`CropRect`, `WindowToSourcePoint`) | 待实机对照 | `待实测` | 非破坏性 `CropRect`，通过 `WindowToSourcePoint` 正确逆映射旋转/翻转后坐标，支持重复裁剪与重置 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P09 | 灰度转换 | `pkg/screencap/effects.go` (`ToGrayscale`), `pkg/screencap/pin.go` (`ExportImage`) | 待实机对照 | `待实测` | 保留 Alpha 通道，位于标注/裁剪/变换之后、反色之前，复制与保存均带效果 | `TestPinManagerProWorkflow` |
| P10 | 反色 | `pkg/screencap/effects.go` (`InvertColors`), `pkg/screencap/pin.go` (`ExportImage`) | 待实机对照 | `待实测` | 仅反转 RGB 保留 Alpha 通道，可与灰度及透明背景模式安全叠加 | `TestPinManagerProWorkflow` |
| P11 | 虚拟桌面 | `pkg/screencap/pin.go` (`AllWorkspaces`), `internal/app/pin_window.go` (`SetVisibleOnAllWorkspaces`) | 待实机对照 | `待实测` | 与 `AlwaysOnTop` 分开控制；各桌面环境（KDE/GNOME/Windows/macOS）虚拟桌面跨屏行为需实机核实 | `TestPinWindowLifecycle` |
| P12 | Solo 模式 | `pkg/screencap/pin.go` (`ToggleSolo`, `removeInternal`), `internal/app/pin_window.go` | 待实机对照 | `待实测` | 进入前记录原显隐状态，退出或关闭活动 Solo 贴图时精确恢复进入前显隐（不覆盖原本隐藏的贴图） | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P13 | 多选贴图 | `pkg/screencap/pin.go` (`ToggleSelected`, `SelectAll`, `UpdateSelected`, `RemoveSelected`), `internal/app/pin_window.go` (`mutatePinOrSelected`) | 待实机对照 | `待实测` | Ctrl+Click 增选/取消，支持批量旋转/翻转/缩放/透明度/滤镜/关闭 | `TestPinManagerProWorkflow` |
| P14 | Alpha 贴图背景模式 | `pkg/screencap/pin.go` (`DisplayImage`, `ExportImage`), `internal/app/pin_window.go` (`cycleAlphaBG`) | 待实机对照 | `待实测` | 棋盘格/白/黑/透明仅影响 `DisplayImage()` 展示，默认 `ExportImage(false)` 保留原始 Alpha 不污染导出 | `TestAcceptanceChain_TransparentContent` |
| P15 | 粘贴／拖拽网页图片 | `pkg/screencap/webimage.go` (`ResolveImagePayload`, `FetchRemoteImage`), `internal/app/pin_window.go` (`handleFileOrURLDrop`) | 待实机对照 | `待实测` | 优先本地文件/DataURI/HTML 解析，仅明确 URL 时带超时与 25MB 上限拉取远程图 | `TestWebImageResolution` |
| P16 | 贴图组管理 | `pkg/screencap/pin.go` (`CreateGroup`, `RenameGroup`, `DeleteGroup`, `MovePinToGroup`, `ReorderGroup`) | 待实机对照 | `待实测` | 支持建组、改名、排序、迁移、显隐、删组（可选迁移或连带删图）及重启后顺序与当前组恢复 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P17 | 输入贴图尺寸／缩放比例 | `pkg/screencap/pin.go` (`SetPinDimensions`), `internal/app/pin_window.go` (`openSizeEditor`, `applySizeEditor`) | 待实机对照 | `待实测` | 支持数字输入宽高与缩放百分比、保持比例与范围钳位，非法输入安全忽略 | `TestPinManagerProWorkflow` |
| P18 | 可编辑颜色卡片 | `pkg/screencap/effects.go` (`ParseColorText`, `FormatColor`), `pkg/screencap/pin.go` (`SetColorText`, `FormattedColor`), `internal/app/pin_window.go` | 待实机对照 | `待实测` | 颜色值、显示格式（`#RGB`/`#RRGGBB`/`#RRGGBBAA`/`rgb`/`rgba`/`hsl`）与渲染分离，编辑同步更新贴图、复制与备份 | `TestAcceptanceChain_PinLifecycleAndBackup`, `TestAcceptanceChain_ExternalAppAndAnnotations` |
| P19 | GIF 播放、调速、逐帧 | `pkg/screencap/pin.go` (`DecodeGIF`, `AddGIFPin`, `StepFrame`, `ToggleAnimPause`, `SetAnimSpeed`), `internal/app/pin_window.go` | 待实机对照 | `已实现／有差异` | 已实现纯 Go GIF 全帧合成（None/Background/Previous disposal）、暂停（Space）、逐帧（`,`/`.`）、调速（`[`/`]`）及当前帧导出；自动播放定时帧驱动循环待桌面 GUI 实测 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P20 | 穿透、隐藏、关闭、恢复 | `pkg/screencap/pin.go` (`ClosePin`, `DestroyPin`, `RestoreLastClosed`, `ToggleAllVisible`, `DisableAllClickThrough`), `internal/app/pin_window.go` | 待实机对照 | `待实测` | 严格区分单图隐藏、全部显隐（保留个体状态）、关闭恢复队列与永久销毁，提供全局取消穿透恢复接口 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P21 | 贴图编辑、取色、复制和保存 | `pkg/screencap/pin.go` (`Document`, `SampleSourcePixel`, `ExportImage`), `internal/app/pin_window.go` | 待实机对照 | `已实现／有差异` | 贴图已复用同一 `Document` 管线与逆坐标原像素取色（不受透明度影响）；贴图窗内联呼出完整标注工具条待补齐交互入口 | `TestAcceptanceChain_PinLifecycleAndBackup` |
| P22 | 自动备份与恢复 | `pkg/screencap/pin_backup.go` (`SaveBackup`, `RestoreBackup`, `clampPinToDisplays`) | 待实机对照 | `待实测` | 图片资源（SHA-256 PNG）、标注文档、贴图实例、关闭恢复队列与分组分开原子写入；支持拔屏越界钳位、缺失资源与损坏 JSON 容错 | `TestAcceptanceChain_PinLifecycleAndBackup` |

---

## 3. 标注（A01 – A25）

| ID | 功能 | 实现入口 | 参考版本 | 状态 | 实测结果与差异说明 | 测试用例 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| A01 | 矩形／椭圆 | `pkg/screencap/render.go`, `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 拖动生成对象，支持填充、Shift 等比约束、8 向控制点直接调整 | `TestProAnnotationsRendering`, `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| A02 | 直线／折线／箭头 | `pkg/screencap/render.go`, `internal/app/snip_overlay.go` (`drawLiveArrowOrLine`, `commitActivePolyline`, `hitTestLineEndpoints`) | 待实机对照 | `待实测` | 修复了此前 `Painter.Line` 导致箭头按方格跳动的缺陷，全面改用 `ui.Path` 矢量实时预览；直线默认拖拽（Shift 45°），折线逐点落点、双击/右键/Enter 提交，首末端点直接拖移 | `TestLiveArrowVectorPreviewNoPanic`, `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| A03 | 画笔 | `pkg/screencap/render.go`, `internal/app/snip_overlay.go` (`commitDrawnAnnotation`) | 待实机对照 | `待实测` | 保留矢量路径点与笔尖宽度，支持单点落笔、快速拖拽、线型与原分辨率导出 | `TestProAnnotationsRendering` |
| A04 | 记号笔 | `pkg/screencap/render.go`, `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 默认自由涂抹透明混合，支持 Shift 直线荧光高亮与矩形/椭圆模式 | `TestProAnnotationsRendering` |
| A05 | 马赛克／模糊 | `pkg/screencap/render.go` (`applyMosaicRegion`, `applyBlurRegion`), `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 像素化与高斯盒模糊分别实现，默认自由涂抹并支持矩形/椭圆，预览与导出半径一致 | `TestProAnnotationsRendering`, `TestAcceptanceChain_TransparentContent` |
| A06 | 文本标注 | `pkg/screencap/text_render.go`, `internal/app/snip_overlay.go` (`commitPendingText`), `internal/app/snip_toolbar.go` | 待实机对照 | `待实测` | 就地悬浮输入框（编辑态优先处理文字输入），支持多行与双击再次编辑 | `TestProAnnotationsRendering` |
| A07 | 橡皮擦 | `pkg/screencap/render.go` (`applyEraserRegion`), `internal/app/snip_overlay.go` (`brushShapeFor`, `drawBrushCursor`) | 待实机对照 | `待实测` | 已改为默认自由圆形画笔擦除（带实时圆形笔刷光标环，滚轮调大小，单击即可擦除），还原底图像素并支持单步撤销；可选切矩形/椭圆区域擦除 | `TestAcceptanceChain_ExternalAppAndAnnotations`, `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| A08 | 序号标注 | `pkg/screencap/annotations.go` (`NextNumber`), `pkg/screencap/render.go` (`stepBadgeRadius`, `drawStepBadge`), `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 单击连续编号，紧凑圆点尺寸随 1–5 档笔尖调节（18–34 DIP）并矢量居中渲染数字，支持删除后撤销/重做 | `TestStepBadgeCompactSizing`, `TestProAnnotationsRendering` |
| A09 | 放大镜标注 | `pkg/screencap/render.go` (`applyMagnifyRegion`), `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 独立于截图辅助放大镜，保存采样区与倍率，默认圆形并支持边界钳位 | `TestProAnnotationsRendering` |
| A10 | 圆角矩形标注 | `pkg/screencap/render.go`, `internal/app/snip_overlay.go` (`ToolRoundRect`) | 待实机对照 | `待实测` | 独立于 C16 输出圆角，对象保存 `CornerRadius` 样式并支持填充/虚线/旋转 | `TestProAnnotationsRendering` |
| A11 | 虚线／点线 | `pkg/screencap/render.go`, `internal/app/snip_overlay.go` (`drawLiveArrowOrLine`, `drawLiveAnnotationPreview`) | 待实机对照 | `待实测` | 矩形、圆角矩形、椭圆、直线、折线、箭头、画笔全量支持实线/虚线/点线实时预览与原图渲染 | `TestLiveArrowVectorPreviewNoPanic`, `TestProAnnotationsRendering` |
| A12 | 椭圆／圆形工具形状 | `pkg/screencap/render.go` (`pointInAnnotationMask`), `internal/app/snip_toolbar.go` | 待实机对照 | `待实测` | 记号笔、马赛克、模糊、橡皮擦均按工具独立记忆笔刷形态（自由笔刷 / 矩形 / 椭圆正圆） | `TestProAnnotationsRendering` |
| A13 | 双向／反向箭头 | `pkg/screencap/render.go` (`drawArrow`), `internal/app/snip_overlay.go` (`drawLiveArrowOrLine`) | 待实机对照 | `待实测` | 单向/反向/双向独立参数存储，反向不改动线段首尾坐标，短箭头自动缩头不溢出 | `TestLiveArrowVectorPreviewNoPanic`, `TestProAnnotationsRendering` |
| A14 | 更多箭头样式 | `pkg/screencap/annotations.go` (`ArrowStyle`), `pkg/screencap/render.go`, `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 内置 7 种样式 ID（classic/open/diamond/block/stealth/circle/hollow）并与方向、线宽、虚线正交组合 | `TestLiveArrowVectorPreviewNoPanic`, `TestProAnnotationsRendering` |
| A15 | 文字背景填充 | `pkg/screencap/text_render.go`, `internal/app/snip_toolbar.go` | 待实机对照 | `待实测` | 独立 `Filled` + `FillColor` 属性，随多行与旋转合成 | `TestProAnnotationsRendering` |
| A16 | 自定义文字描边 | `pkg/screencap/text_render.go`, `internal/app/snip_toolbar.go` | 待实机对照 | `待实测` | `OutlineColor` 与 `OutlineWidth`（0–5px，0 为关闭）独立于文字颜色与背景填充 | `TestAcceptanceChain_TransparentContent`, `TestProAnnotationsRendering` |
| A17 | 旋转标注图形 | `pkg/screencap/annotations.go` (`CanRotate`, `SetRotationNoUndo`), `pkg/screencap/render.go`, `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 除线条类外均支持顶部旋钮拖拽（Shift 15° 吸附）与 `[`/`]` 微调，支持旋转后命中与导出 | `TestProAnnotationsRendering` |
| A18 | 二次编辑 | `pkg/screencap/annotations.go` (`BeginEdit`, `*NoUndo`, `Update`), `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 已提交对象绘制后即保留控制点，无需切工具即可拖移、缩放、拉箭头端点、改颜色/线宽/样式；整次拖拽合并为 1 条撤销记录 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation`, `TestAcceptanceChain_ExternalAppAndAnnotations` |
| A19 | 自由选中 | `internal/app/snip_overlay.go` (`onCanvasPointer`, `ToolSelect`), `pkg/screencap/annotations.go` (`HitTest`) | 待实机对照 | `待实测` | 支持直接编辑当前对象及独立选择模式点击任意已提交对象，空白点击取消选中 | `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |
| A20 | 笔尖数量 1–5 | `pkg/screencap/annotations.go` (`PaletteConfig.PenCount`, `PenSizes`), `internal/app/snip_toolbar.go` | 待实机对照 | `待实测` | 支持 1–5 档圆点笔尖切换、滚轮与数字键 1–5 调节，缩减后重增不丢原有档位尺寸 | `TestPaletteConfigOperations` |
| A21 | 拖动调色板重新排序 | `pkg/screencap/annotations.go` (`MoveSwatch`), `internal/app/snip_toolbar.go` (`renderSwatchCell`) | 待实机对照 | `待实测` | 拖拽色块重排并持久化，已绘制标注按值保存颜色不受索引变化影响 | `TestPaletteConfigOperations` |
| A22 | 滚轮调整颜色透明度 | `pkg/screencap/annotations.go` (`AdjustOpacity`), `internal/app/snip_toolbar.go`, `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 色块/当前色块上滚轮或画布 `Ctrl`/`Alt`+滚轮按 5% 步进调节（10%–100%），与普通滚轮调笔宽事件隔离 | `TestPaletteConfigOperations` |
| A23 | 各标注形状记忆颜色 | `pkg/screencap/annotations.go` (`ToolColors`, `ColorForTool`, `SetToolColor`) | 待实机对照 | `待实测` | 按工具分别记忆颜色并持久化，切换工具自动恢复，不影响历史对象 | `TestPaletteConfigOperations` |
| A24 | 自定义／分享调色板 | `pkg/screencap/annotations.go` (`AddSwatch`, `ExportPaletteJSON`, `ImportPaletteJSON`), `internal/app/snip_toolbar.go` | 待实机对照 | `待实测` | 支持新增/重置/导出导入 JSON 色板（保留顺序与 Alpha），损坏 JSON 拒绝覆盖当前配置 | `TestPaletteConfigOperations` |
| A25 | 笔宽、结束绘制、撤销／重做 | `pkg/screencap/annotations.go` (`BeginEdit`, `Undo`, `Redo`), `internal/app/snip_overlay.go` | 待实机对照 | `待实测` | 统一命令历史，区分草稿与已提交二次编辑；拖拽编辑合并为单步撤销，撤销后新绘正确截断重做栈 | `TestAcceptanceChain_ExternalAppAndAnnotations`, `TestAcceptanceChain_CaptureWorkflowAndDirectManipulation` |

---

## 4. 其他功能与自定义（O01 – O03，S01 – S07）

| ID | 功能 | 实现入口 | 参考版本 | 状态 | 实测结果与差异说明 | 测试用例 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| O01 | 屏幕触发角 | `internal/app/hotcorners.go` (`detectOuterScreenCorner`, `hotCornerMonitor`) | 待实机对照 | `待实测` | 支持四角绑定命令与停留防误触，且已屏蔽双屏/多屏相邻拼接内边缘，仅外角触发 | `TestHotCornersMultiMonitorSeamRejection`, `TestProCLIAndHotCorners` |
| O02 | 复制截图为文件 | `pkg/screencap/clipboard*.go` (`WriteFileToClipboard`), `internal/app/snip_overlay.go` (`DestCopyFile`) | 待实机对照 | `待实测` | 写出实际临时 PNG 文件并写入系统文件剪贴板（CF_HDROP / text/uri-list / NSURL）；各 OS 文件管理器粘贴需实机核实 | `TestClipboardFileAndImage` |
| O03 | CLI | `internal/app/cli.go` (`ParseCLICommand`, `executeCLICommand`, `CLIUsageText`), `cmd/myl4uncher/main.go` | 待实机对照 | `待实测` | 支持单实例 IPC 路由与首实例启动，覆盖 `--snip`/`--snip-last`/`--active-window`/`--fullscreen`/`--super-snip`/`--whiteboard`/`--transparent-whiteboard`/`--history`/`--pin*`/`--delay`/`--region`/`--size`/`--unit`/`--ratio`/`--round`/`--cursor`/`--shadow`/`--copy*`/`--save`/`-o`/`--ocr`/`--qr`/`--share`/`--external` | `TestProCLIAndHotCorners` |
| S01 | 任意功能绑定全局快捷键 | `internal/app/hotkeys.go` (`registerInitialHotkeys`, `UpdateToolShortcut`), `internal/ui/settings.go` | 待实机对照 | `待实测` | 统一通过注册表开放全部内置功能的全局热键绑定、冲突检测与失败降级提示 | `TestWaylandHotkeysAndIgnoreList` |
| S02 | 指定程序忽略某全局快捷键 | `internal/app/hotkeys.go` (`shouldIgnoreShortcut`), `pkg/screencap/activeapp*.go` (`ActiveApplication`, `MatchesIgnoreList`) | 待实机对照 | `已实现／有差异` | 触发时探测前台进程名/路径并按快捷键维度跳过执行；系统级全局热键已注册时是否将原按键透传给前台应用依赖 OS API（Windows `RegisterHotKey` 本身消费按键） | `TestWaylandHotkeysAndIgnoreList` |
| S03 | 自定义放大镜样式 | `internal/store/config.go` (`MagnifierConfig`), `internal/app/snip_overlay.go` (`drawMagnifierLoupe`) | 待实机对照 | `待实测` | 支持尺寸、样式（square/compact/minimal）、倍率、网格与色值格式配置，不影响实际物理像素采样坐标 | `TestConfigStoreProFields` |
| S04 | 完全隐藏放大镜 | `internal/store/config.go` (`MagnifierConfig.Enabled`), `internal/app/snip_overlay.go` (`drawCanvas`, `onKey` `KeyM`) | 待实机对照 | `待实测` | 关闭后完全跳过放大镜绘制，选区微调与 `C` 键取色仍正常工作 | `TestSnipOverlaySession` |
| S05 | 自定义托盘图标鼠标动作 | `internal/store/config.go` (`TrayActionsConfig`), `internal/app/app.go` (`dispatchTrayAction`) | 待实机对照 | `待实测` | 左键单击、双击、中键分别映射到统一命令处理器，保留托盘菜单与设置恢复入口 | `TestConfigStoreProFields` |
| S06 | 主题色跟随系统主题 | `internal/app/app.go`, `internal/uikit/uikit.go` | 待实机对照 | `待实测` | 支持跟随系统或手动覆盖深浅色/主题色，运行期切换同步刷新且绝不影响截图导出像素 | `TestConfigStoreProFields` |
| S07 | 设置持久化与默认值 | `internal/store/config.go` (`DefaultConfig`, `ConfigStore`) | 待实机对照 | `待实测` | 原子写盘、缺省字段补全、损坏 JSON 安全回退默认值，含历史上限、关闭恢复上限、热键、快存与自动保存配置 | `TestConfigStoreProFields`, `TestStoreAtomicSave` |

---

## 5. 四条端到端验收链路汇总

| 验收链路 | 自动化测试入口 | 当前结论 |
| :--- | :--- | :--- |
| 1. 截图链路（混合 DPI → 元素父子切换 → 尺寸输入 → px/dip → 固定比例 → 标注/直接编辑/单步撤销 → `CommitCapture` 错误隔离） | `internal/app/acceptance_chains_test.go` (`TestAcceptanceChain_CaptureWorkflowAndDirectManipulation`) | 自动化链路通过；多屏实机混合 DPI 待桌面实测 |
| 2. 透明内容链路（透明白板 → 文本描边与模糊 → 圆角/镂空边框/阴影导出 → PNG/JPEG 分流 → 贴图背景预览不污染导出 Alpha） | `pkg/screencap/acceptance_chains_test.go` (`TestAcceptanceChain_TransparentContent`) | 自动化链路通过 |
| 3. 贴图状态链路（分组/排序/多选/缩略图原位恢复/Solo/穿透恢复/关闭恢复队列 vs 永久销毁/GIF/旋转逆坐标取色/原子备份与拔屏钳位恢复） | `pkg/screencap/acceptance_chains_test.go` (`TestAcceptanceChain_PinLifecycleAndBackup`) | 自动化链路通过；跨桌面/合成器窗口级状态待实机实测 |
| 4. 集成链路（原生分享、Listary 取消恢复、外部程序 argv 空格/Unicode/失败/清理、复制为文件、CLI、全局热键应用例外、多屏触发角内缝屏蔽） | `pkg/screencap/acceptance_chains_test.go` (`TestAcceptanceChain_ExternalAppAndAnnotations`), `internal/app/acceptance_chains_test.go` (`TestHotCornersMultiMonitorSeamRejection`, `TestDelayedSnipCancellation`) | 自动化链路通过；Windows 原生分享与 Listary 实机交互待 Windows 实测 |
