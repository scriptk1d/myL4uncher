# Screen Snip (F1), Floating Pin (F2) & Screen Recorder

> **Language**: English | [简体中文](../../zh-CN/manual/screenshot-and-screenrec.md) · [Back to Manual Index](../README.md)

myL4uncher provides direct **F1 Screen Snip & In-Place Annotation**, **F2 Floating Desktop Pins**, and a built-in **Screen Recorder** with live recording annotations across Windows, macOS, Linux Wayland, and Linux X11.

---

## 1. Screen Snip & Direct On-Screen Annotation (`F1`)

Press **`F1`** anywhere (or type **`snip`** / **`screenshot`** in the search bar, or click **Screen Snip & Annotate** in the Super Panel or System Tray).

![Screen Snip and On-Screen Annotation](../../assets/screenshots/screenshot-studio.png)

### Instant Screen-Mask Workflow

1. **Auto Window Snap & Custom Box Drag**:
   - Pressing **`F1`** freezes the current screen under a dimmed mask—no intermediate studio window required.
   - Hover over any application window to highlight its exact bounds automatically with a live **Pixel Magnifier Loupe** (`HEX` / `RGB` coordinates; press **`C`** to copy the pixel color, **`Tab`** to switch `HEX`/`RGB`), then **left-click** to lock that window.
   - Or **left-drag** anywhere to box-select a custom region (hold **`Shift`** for a `1:1` square, or press **`Ctrl/Cmd+A`** for full screen).
   - Drag any of the **8 resize handles** to fine-tune the capture box, or **right-click** to unlock and re-select another window or exit.

2. **Annotate Directly on the Screen**:
   - Once a region is selected, a floating toolbar anchors right next to your selection box:
     - **Shapes & Pointers**: **Rectangle**, **Ellipse**, **Arrow**, and **Line** (with `S` / `M` / `L` widths, optional **Fill**, and 8 color swatches).
     - **Freehand & Highlights**: **Pen** and translucent **Marker**.
     - **Redaction & Callouts**: **Mosaic**, **Blur**, auto-incrementing **Number Badges (`1, 2, 3`)**, on-spot **Text** (click anywhere inside the selection to type directly on screen), and **Eraser**.
   - Press **`Ctrl/Cmd+Z`** to Undo or **`Ctrl/Cmd+Y`** to Redo.

3. **One-Key Finish (`F2` / `Enter` / `Ctrl+S`)**:
   - **`F2`** (or **Pin F2**): Pins the snipped and annotated region **1:1 at its exact screen position** as a borderless always-on-top sticker.
   - **`Enter`**, **`Ctrl/Cmd+C`**, or **double-click** (or **✓ Copy**): Copies the image to the clipboard and closes the mask.
   - **`Ctrl/Cmd+S`** (or **Save**): Saves a PNG to your screenshot folder.
   - **`OCR`**: Extracts text from the selected region directly to the clipboard.

---

## 2. Floating Desktop Pins (`F2`) & Pin Manager

- **Pin Anything with `F2`**: Press **`F2`** during an `F1` snip to pin the selection in place, or press **`F2`** at any time on the desktop to pin the current clipboard image, hex color (`#38BDF8`), or text card near your cursor.
- **Direct Pin Controls**:
  - Drag anywhere on a pin to move it; **scroll wheel** zooms smoothly; **`Ctrl/Cmd + scroll`** adjusts opacity.
  - Press **`1` / `2`** to rotate, **`3` / `4`** to flip, **`G`** for grayscale, **`I`** to invert, **`T`** for thumbnail mode, **`A`** to cycle transparent background, **`Ctrl/Cmd+C`** to copy, or **`Esc` / double-click** to close.
  - Right-click any pin for the full action menu, or open **`pins`** (**Pin Groups & Capture History**) to manage pin groups, Solo mode, click-through recovery, and historical captures.

---

## 3. Screen Recorder with Live Annotation

Type **`record`**, **`screenrec`**, **`gif`**, or **`录屏`** in the search bar, or open it from the Super Panel / System Tray.

![Screen Recorder Studio](../../assets/screenshots/screenrec-studio.png)

- **Built-in GIF & MP4/WebM Recording**: Record Full Screen, Active Window, or a Custom Region (`800×600`, `1280×720`, `1920×1080` presets) using the built-in animated GIF engine or auto-detected system MP4/WebM encoders (`10`–`60` FPS, quality presets, countdown, cursor & audio toggles, Pause/Resume/Stop/Cancel).
- **Annotate Live While Recording**: Switch to the **Live Annotate** tab or click **Live Overlay** to float a transparent drawing layer over the desktop (with Pen, Arrow, Rectangle, Ellipse, Marker, Number Badges, Undo/Clear, and Ghost Click-Through toggle) that composites annotations onto recorded frames in real time.
