package app

import "github.com/scriptk1d/nothing/ui"

// Crisp 16x16 vector icons for the compact pure-icon F1 snip & annotation toolbar.
var (
	// Row 1 primary tool icons (matching the reference icon bar aesthetic)
	snipIconShapes   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M1.5 2.5h8.5v5.2a4.4 4.4 0 0 0-1.4-.2V3.9H2.9v5.6h2.7c-.08.45-.1.93-.04 1.4H1.5V2.5zm9 5.5a4 4 0 1 1 0 8 4 4 0 0 1 0-8zm0 1.4a2.6 2.6 0 1 0 0 5.2 2.6 2.6 0 0 0 0-5.2z"/></svg>`))
	snipIconPolyline = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M1.4 11.4 5.8 6.4l3.3 2.5L13.5 3.6l1.1.9-5.2 6.3-3.4-2.5-3.5 4-1.1-.9z"/></svg>`))
	snipIconArrow    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M13.5 2.5 8.1 3.7l1.8 1.8-7.4 7.4 1.1 1.1 7.4-7.4 1.8 1.8 1.2-5.4-.5-.5z"/></svg>`))
	snipIconPencil   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M11.6 1.8a1.4 1.4 0 0 1 2 0l.6.6a1.4 1.4 0 0 1 0 2l-8.4 8.4-3.7 1 .9-3.7 8.6-8.3zm1 1-1.2 1.2 1.6 1.6 1.2-1.2-.6-.6-1-1zm-2.2 2.2-6 6-.4 1.6 1.6-.4 6-6-1.2-1.2z"/></svg>`))
	snipIconMarker   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M9.7 1.6 14.4 6.3l-5.6 5.6-2-.3-2.5 2.5H1.7v-1.4l2.1-2.1-.3-2L9.7 1.6zm0 2-4.6 4.6.3 1.7 1.7.3 4.6-4.6-2-2z"/></svg>`))
	snipIconMosaic   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h4v4H2V2zm8 0h4v4h-4V2zM6 6h4v4H6V6zM2 10h4v4H2v-4zm8 0h4v4h-4v-4z"/></svg>`))
	snipIconText     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2.5 2.5h11v2.4h-1.6V4H8.9v8.1h1.6v1.4h-5v-1.4h1.6V4H4.1v.9H2.5V2.5z"/></svg>`))
	snipIconNumber   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.5a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13zm0 1.4a5.1 5.1 0 1 0 0 10.2A5.1 5.1 0 0 0 8 2.9zm-.8 2.1h1.5v6H7.3V6.6l-1.1.7-.6-1.1 1.6-1.2z"/></svg>`))
	snipIconMagnify  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M6.8 1.8a5 5 0 1 1 0 10 5 5 0 0 1 0-10zm0 1.4a3.6 3.6 0 1 0 0 7.2 3.6 3.6 0 0 0 0-7.2zm4.2 6.8 3.3 3.3-1.1 1.1-3.3-3.3 1.1-1.1z"/></svg>`))
	snipIconEraser   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M9.6 2.1a1.5 1.5 0 0 1 2.1 0l2.2 2.2a1.5 1.5 0 0 1 0 2.1l-6.3 6.3H14v1.4H5.2l-3.1-3.1a1.5 1.5 0 0 1 0-2.1l7.5-6.8zm-1 3L3.2 10l2.6 2.6h1.2l3.8-3.8-2.2-3.7z"/></svg>`))

	// History & commit icons
	snipIconUndo   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M6.6 3.2 2.2 7.2l4.4 4V8.5h3.1c1.7 0 2.9.9 2.9 2.4 0 .8-.3 1.5-.9 2l1.2 1c1-.9 1.5-2.1 1.5-3.4 0-2.5-1.9-4.1-4.7-4.1H6.6V3.2z"/></svg>`))
	snipIconRedo   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M9.4 3.2v3.2H6.3c-2.8 0-4.7 1.6-4.7 4.1 0 1.3.5 2.5 1.5 3.4l1.2-1c-.6-.5-.9-1.2-.9-2 0-1.5 1.2-2.4 2.9-2.4h3.1v2.7l4.4-4-4.4-4z"/></svg>`))
	snipIconPin    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M9.8 1.8 14.2 6.2l-1.1 1.1-.8-.8-2.7 2.7.5 2.5-1.1 1.1-2.5-2.5-3.5 3.5-1.1-1.1 3.5-3.5-2.5-2.5 1.1-1.1 2.5.5 2.7-2.7-.8-.8 1.4-1z"/></svg>`))
	snipIconSave   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h9.8L14 4.2V14H2V2zm1.5 1.5v9h9V4.8L11.2 3.5H10v3.3H5V3.5H3.5zm3 0v2h2v-2h-2zm-1.5 5h6v3.5H5V8.5z"/></svg>`))
	snipIconCopy   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M5 2h8.5v9.5H5V2zm1.4 1.4v6.7h5.7V3.4H6.4zM2.5 5.2h1.4v7.4h6.4V14H2.5V5.2z"/></svg>`))
	snipIconMore   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M3.2 6.6a1.4 1.4 0 1 1 0 2.8 1.4 1.4 0 0 1 0-2.8zm4.8 0a1.4 1.4 0 1 1 0 2.8 1.4 1.4 0 0 1 0-2.8zm4.8 0a1.4 1.4 0 1 1 0 2.8 1.4 1.4 0 0 1 0-2.8z"/></svg>`))
	snipIconClose  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M3.3 2.2 8 6.9l4.7-4.7 1.1 1.1L9.1 8l4.7 4.7-1.1 1.1L8 9.1l-4.7 4.7-1.1-1.1L6.9 8 2.2 3.3l1.1-1.1z"/></svg>`))
	snipIconCheck  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M13.6 3.6 6.4 11.2 2.4 7.5 1.3 8.7l5.1 4.7 8.3-8.7-1.1-1.1z"/></svg>`))

	// Row 2 contextual sub-tool & style icons
	snipIconHatch     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 5.4 5.4 2h1.8L2 7.2V5.4zm0 4.2L9.6 2h1.8L2 11.4V9.6zm0 4.2L13.8 2H14v1.6L3.6 14H2v-.2zm4.2.2L14 6.2V8l-6 6H6.2zm4.2 0L14 10.4v1.8L12.2 14h-1.8z"/></svg>`))
	snipIconRect      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 3.5h12v9H2v-9zm1.5 1.5v6h9V5h-9z"/></svg>`))
	snipIconRoundRect = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M4.5 3.5h7A2.5 2.5 0 0 1 14 6v4a2.5 2.5 0 0 1-2.5 2.5h-7A2.5 2.5 0 0 1 2 10V6a2.5 2.5 0 0 1 2.5-2.5zm0 1.4A1.1 1.1 0 0 0 3.4 6v4a1.1 1.1 0 0 0 1.1 1.1h7a1.1 1.1 0 0 0 1.1-1.1V6a1.1 1.1 0 0 0-1.1-1.1h-7z"/></svg>`))
	snipIconEllipse   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 3.5c3.6 0 6.5 2 6.5 4.5s-2.9 4.5-6.5 4.5S1.5 10.5 1.5 8 4.4 3.5 8 3.5zm0 1.4C5.2 4.9 3 6.3 3 8s2.2 3.1 5 3.1 5-1.4 5-3.1-2.2-3.1-5-3.1z"/></svg>`))
	snipIconLine      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2.2 12.7 12.7 2.2l1.1 1.1L3.3 13.8l-1.1-1.1z"/></svg>`))
	snipIconBlur      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.8S3.5 6.8 3.5 10a4.5 4.5 0 0 0 9 0c0-3.2-4.5-8.2-4.5-8.2zm0 2.3c1.3 1.7 3 4.1 3 5.9a3 3 0 0 1-6 0c0-1.8 1.7-4.2 3-5.9z"/></svg>`))
	snipIconFreehand  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 10.5c1.3-3.5 3.3-5.2 4.8-5.2 1.8 0 1.7 4 3 4 1.1 0 2.3-1.8 3.2-4.3l1.4.5c-1.1 3.3-2.7 5.3-4.6 5.3-2.1 0-2.1-4-3-4-.9 0-2.1 1.4-3.3 4.3L2 10.5z"/></svg>`))
	snipIconSolid     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 7.2h12v1.6H2V7.2z"/></svg>`))
	snipIconDashed    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M1.5 7.2h3.4v1.6H1.5V7.2zm4.8 0h3.4v1.6H6.3V7.2zm4.8 0h3.4v1.6h-3.4V7.2z"/></svg>`))
	snipIconDotted    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 7h2v2H2V7zm3.3 0h2v2h-2V7zm3.4 0h2v2h-2V7zM12 7h2v2h-2V7z"/></svg>`))
	snipIconArrowBi   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M5.2 4.2 1.4 8l3.8 3.8v-2.9h5.6v2.9L14.6 8l-3.8-3.8v2.9H5.2V4.2z"/></svg>`))
	snipIconArrowRev  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M6.4 3.4 1.8 8l4.6 4.6V9.2h7.8V6.8H6.4V3.4z"/></svg>`))
	snipIconArrowFwd  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M9.6 3.4v3.4H1.8v2.4h7.8v3.4L14.2 8 9.6 3.4z"/></svg>`))
	snipIconRotCCW    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M7.5 2.5A5.5 5.5 0 1 1 2.2 9.4l1.4-.4A4.1 4.1 0 1 0 7.5 3.9V6L4.2 3.3 7.5.6v1.9z"/></svg>`))
	snipIconRotCW     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8.5 2.5V.6l3.3 2.7L8.5 6V3.9a4.1 4.1 0 1 0 3.9 5.1l1.4.4A5.5 5.5 0 1 1 8.5 2.5z"/></svg>`))
	snipIconTrash     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M6 2h4l.7 1.2H13v1.4H3V3.2h2.3L6 2zm-2 3.6h8l-.6 8.4H4.6L4 5.6zm2.2 1.4.3 5.4h1.1l-.3-5.4H6.2zm2.5 0-.3 5.4h1.1l.3-5.4H8.7z"/></svg>`))

	// Utility strip icons (accessible via the More '...' icon)
	snipIconSize    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h4.5v1.4H3.4v3.1H2V2zm7.5 0H14v4.5h-1.4V3.4H9.5V2zM2 9.5h1.4v3.1h3.1V14H2V9.5zm10.6 0H14V14H9.5v-1.4h3.1V9.5z"/></svg>`))
	snipIconShadow  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h8.5v8.5H2V2zm1.4 1.4v5.7h5.7V3.4H3.4zm8.5 1.8H14V14H5.2v-2.1h6.7V5.2z"/></svg>`))
	snipIconRefresh = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 2.2a5.8 5.8 0 0 1 5 2.9l1-1v3.7h-3.7l1.5-1.5A4.3 4.3 0 1 0 12 9.8l1.4.5A5.8 5.8 0 1 1 8 2.2z"/></svg>`))
	snipIconStitch  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M3 1.5h10v4.8H3V1.5zm1.4 1.4v2h7.2v-2H4.4zM3 9.7h10v4.8H3V9.7zm1.4 1.4v2h7.2v-2H4.4zM7.2 6.8h1.6v2.4H7.2V6.8z"/></svg>`))
	snipIconPrev    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M10.4 3 5.4 8l5 5-1.1 1.1L3.2 8l6.1-6.1L10.4 3z"/></svg>`))
	snipIconNext    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M5.6 3l1.1-1.1L12.8 8l-6.1 6.1L5.6 13l5-5-5-5z"/></svg>`))
	snipIconOCR     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h3.2v1.4H3.4v1.8H2V2zm8.8 0H14v3.2h-1.4V3.4h-1.8V2zM2 10.8h1.4v1.8h1.8V14H2v-3.2zm10.6 0H14V14h-3.2v-1.4h1.8v-1.8zM5 5h6v1.4H8.7V11H7.3V6.4H5V5z"/></svg>`))
	snipIconQR      = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h5v5H2V2zm1.4 1.4v2.2h2.2V3.4H3.4zM9 2h5v5H9V2zm1.4 1.4v2.2h2.2V3.4h-2.2zM2 9h5v5H2V9zm1.4 1.4v2.2h2.2v-2.2H3.4zM9 9h2v2H9V9zm3 0h2v2h-2V9zm-3 3h2v2H9v-2zm3 0h2v2h-2v-2z"/></svg>`))
	snipIconShare   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M11.8 2a2.2 2.2 0 1 1-1.7 3.6L6.3 7.5a2.3 2.3 0 0 1 0 1l3.8 1.9a2.2 2.2 0 1 1-.6 1.3l-3.8-1.9a2.2 2.2 0 1 1 0-3.6l3.8-1.9A2.2 2.2 0 0 1 11.8 2z"/></svg>`))
	snipIconExtApp  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2.5 2.5H8V4H4v8h8V8h1.5v5.5h-11v-11zM9.2 2.5h4.3v4.3H12V5.1L8.1 9 7 7.9 10.9 4H9.2V2.5z"/></svg>`))
	snipIconSaveAs  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h8.6L13 4.4V8h-1.4V5l-1.5-1.5H9v2.8H4.6V3.5H3.4v9H8V14H2V2zm9.4 7.5h1.4v2.2H15v1.4h-2.2v2.2h-1.4v-2.2H9.2v-1.4h2.2V9.5z"/></svg>`))
	snipIconSelect         = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M3.2 1.8 12.6 8l-4 .7 2.2 4.6-1.4.7-2.2-4.6-3 2.8-.9-10.4z"/></svg>`))

	// Step-number badge style icons (Filled Circle, Hollow Circle, Filled Square, Hollow Square, Pin, Plain)
	snipIconNumFilledCircle = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path fill-rule="evenodd" d="M8 1.5a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13zm.7 3.3H7.4L5.8 6l.7 1.1 1-.6v4.7h1.4V4.8z"/></svg>`))
	snipIconNumHollowCircle = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.5a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13zm0 1.5a5 5 0 1 0 0 10 5 5 0 0 0 0-10zm-.6 2h1.4v6H7.4V6.6l-1 .6-.6-1.1 1.6-1.1z"/></svg>`))
	snipIconNumFilledSquare = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path fill-rule="evenodd" d="M2 2h12v12H2V2zm6.7 2.8H7.4L5.8 6l.7 1.1 1-.6v4.7h1.4V4.8z"/></svg>`))
	snipIconNumHollowSquare = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h12v12H2V2zm1.5 1.5v9h9v-9h-9zm3.9 1.5h1.4v6H7.4V6.6l-1 .6-.6-1.1 1.6-1.1z"/></svg>`))
	snipIconNumPin          = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path fill-rule="evenodd" d="M8 1.2a5.2 5.2 0 0 1 5.2 5.2c0 3.3-5.2 8.4-5.2 8.4S2.8 9.7 2.8 6.4A5.2 5.2 0 0 1 8 1.2zm.7 2.6H7.4L6 4.8l.6 1 .8-.5v3.8h1.3V3.8z"/></svg>`))
	snipIconNumPlain        = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M7.2 2.4h2.1v11.2H7.2V5.3l-2 1.3-.9-1.5 2.9-2.7z"/></svg>`))

	// Fullscreen / windowed toggle icons for the live recording annotation overlay
	snipIconFullscreen     = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2 2h4.5v1.5H3.5v3H2V2zm7.5 0H14v4.5h-1.5v-3h-3V2zM2 9.5h1.5v3h3V14H2V9.5zm10.5 0H14V14H9.5v-1.5h3v-3z"/></svg>`))
	snipIconExitFullscreen = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M5 2h1.5v4.5H2V5h3V2zm4.5 0H11v3h3v1.5H9.5V2zM2 9.5h4.5V14H5v-3H2V9.5zm7.5 0H14V11h-3v3H9.5V9.5z"/></svg>`))
)
