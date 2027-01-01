# Screenshot, Pin & Screen Recorder Studio

> **Language**: English | [简体中文](../../zh-CN/manual/screenshot-and-screenrec.md) · [Back to Manual Index](../README.md)

myL4uncher includes two built-in visual capture studios so you can take annotated screenshots, float reference images on top of any window, and record your screen without installing third-party capture apps.

---

## 1. Screenshot & Pin Studio

Open it by typing **`screenshot`**, **`snip`**, **`pin`**, or **`截图`** in the search bar, from the **Super Panel**, or from the **System Tray** menu.

![Screenshot and Pin Studio](../../assets/screenshots/screenshot-studio.png)

### Capture Modes & Precision Controls

- **Capture Modes**: Full Screen, Active Window, Region Capture, Solid Whiteboard, Transparent Whiteboard, and **Refresh Base** (re-captures the underlying screen while keeping every existing annotation intact).
- **Timed Delay**: Choose `0s`, `3s`, or `5s` countdown before capture so menus and hover states stay open.
- **Aspect Ratio & Fixed Size**: Lock capture or crop dimensions to `Free`, `1:1`, `4:3`, or `16:9`, or enter exact `W x H` dimensions in `px` or `dip`.
- **Visual Options**: Toggle rounded-corner cropping, mouse cursor capture, drop-shadow border on save, and the live pixel color magnifier.

### 15 Annotation Tools

1. **Select / Transform**: Click any annotation to move, resize, rotate, or delete it.
2. **Rectangle**, **Rounded Rectangle**, **Ellipse**, **Line**, **Polyline**: Outline or filled shapes with solid, dashed, or dotted strokes.
3. **Arrow**: 4 arrowhead styles (Classic, Open, Diamond, Block) and 3 directions (Forward, Reverse, Bidirectional).
4. **Pencil & Marker**: Freehand drawing and translucent highlighters (rectangular or elliptical brush).
5. **Mosaic & Blur**: Pixelate or blur sensitive areas with rectangular or elliptical brushes.
6. **Number Badge**: Auto-incrementing step markers (`1`, `2`, `3`...) for visual tutorials.
7. **Magnifier Loupe**: Highlight and zoom a local region `2x`–`4x` directly on the image.
8. **Text**: Editable callout labels with optional background fill and outline.
9. **Eraser**: Restores the original underlying image pixels.

Every tool remembers its own color, supports 5 quick pen-size slots (`P1`–`P5`), adjustable opacity, unlimited **Undo / Redo**, and shareable JSON color palettes.

### Export, OCR, QR & External Apps

- **Pin to Screen**: Opens the current image as a frameless, always-on-top floating window.
- **Copy Image / Copy File / Quick Save**: Copy pixels directly to the clipboard, copy a saved PNG file reference, or save immediately to your configured folder.
- **OCR & QR Code**: Extract text from the canvas or decode QR codes and barcodes in one click.
- **Send to External App**: Pass the saved image path (`{file}`) straight into your favorite image editor.

### Floating Pins & Pin Groups

- **Pin Clipboard (`pin`)**: Pin whatever image or text is currently on your clipboard directly onto the desktop.
- **Editable Color Cards**: Enter any hex color (for example `#38BDF8`) to pin a floating color swatch card.
- **Pin Groups & Solo Mode**: Organize pins into named groups, show or hide an entire group at once, or click **Solo** to focus a single pin.
- **Floating Window Controls**: Rotate, mirror, grayscale, invert colors, toggle always-on-top, click-through ghost mode, thumbnail collapse, and opacity per pin.

### History Replay

Switch to the **History** tab on the right panel to revisit recent captures and reload them into the editor with all annotations ready to adjust.

---

## 2. Screen Recorder Studio

Open it by typing **`record`**, **`screenrec`**, **`gif`**, or **`录屏`** in the search bar, from the **Super Panel**, or from the **System Tray** menu.

![Screen Recorder Studio](../../assets/screenshots/screenrec-studio.png)

### Recording Sources & Output Formats

- **Sources**: Full Screen, Active Window, or Custom Region (`X`, `Y`, `W`, `H`).
- **Built-in GIF Recorder**: Works out of the box on Windows, macOS, and Linux with no external encoder required.
- **MP4 & WebM Video**: Automatically detects available system video encoders and shows readiness right below the format selector.

### Frame Rate, Quality & Transport Controls

- **Frame Rate & Quality**: Pick `10`, `15`, `24`, `30`, or `60` FPS and `Low`, `Medium`, or `High` quality presets.
- **Countdown & Options**: Set `0s`, `3s`, or `5s` pre-roll countdown, toggle cursor recording and system/microphone audio, and set a custom output folder.
- **Live Controls**: Start, **Pause / Resume**, **Stop & Save**, or **Cancel** (automatically discards the unfinished file).
- **Recording History**: Browse completed recordings with resolution, FPS, duration, and file size, then open, reveal in folder, copy path, or delete with confirmation.
