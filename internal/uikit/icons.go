package uikit

import (
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/nothing/icons"
)

// Vector icon tokens sourced from upstream github.com/scriptk1d/nothing/icons,
// supplemented with sharp square-cornered tool glyphs for Notes encryption, KeePass, File Share, Topology, and Cloud Sync.
var (
	IconSearch    = icons.Search
	IconBolt      = icons.Bolt
	IconApps      = icons.Command
	IconClipboard = icons.ClipboardPaste
	IconCode      = icons.Crypto
	IconFolder    = icons.Folder
	IconFolderOp  = icons.FolderOpen
	IconFile      = icons.File
	IconGlobe     = icons.Globe
	IconNote      = icons.Note
	IconSettings  = icons.Settings
	IconDetach    = icons.Float
	IconPin       = icons.Pin
	IconClock     = icons.History
	IconClose     = icons.Close
	IconCopy      = icons.Copy
	IconTrash     = icons.Trash
	IconRefresh   = icons.Refresh
	IconPlus      = icons.Plus
	IconInfo      = icons.Info
	IconKey       = icons.Key
	IconDisplay   = icons.Display
	IconSwap      = icons.Swap

	IconCalc = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M2.5 1.5h11v13h-11v-13zm1.5 1.5v2.5h8V3H4zm0 4v1.5h1.8V7H4zm3.1 0v1.5h1.8V7H7.1zm3.1 0v1.5H12V7h-1.8zM4 9.6v1.5h1.8V9.6H4zm3.1 0v1.5h1.8V9.6H7.1zm3.1 0V13H12V9.6h-1.8zM4 12.2v1.3h4.9v-1.3H4z"/></svg>`))

	IconPalette = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.5a6.5 6.5 0 0 0 0 13h1.2a1.3 1.3 0 0 0 1.3-1.3c0-.34-.13-.65-.35-.89a.9.9 0 0 1 .67-1.51h1.18A2.5 2.5 0 0 0 14.5 8.3C14.5 4.55 11.59 1.5 8 1.5zm-2.5 4a1 1 0 1 1 0 2 1 1 0 0 1 0-2zm2.5-1.3a1 1 0 1 1 0 2 1 1 0 0 1 0-2zm2.7 1.3a1 1 0 1 1 0 2 1 1 0 0 1 0-2zm-6.2 2.8a1 1 0 1 1 0 2 1 1 0 0 1 0-2z"/></svg>`))

	IconLock = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.5a3.5 3.5 0 0 0-3.5 3.5v2H3v7.5h10V7h-1.5V5A3.5 3.5 0 0 0 8 1.5zM6 5a2 2 0 1 1 4 0v2H6V5zm1.25 4.5h1.5v2.75h-1.5V9.5z"/></svg>`))

	IconUnlock = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M10.5 1.5A3.5 3.5 0 0 0 7 5v2H3v7.5h10V7H8.5V5a2 2 0 1 1 4 0v.75H14V5a3.5 3.5 0 0 0-3.5-3.5zm-3.25 8h1.5v2.75h-1.5V9.5z"/></svg>`))

	IconShield = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.2 2.5 3.4v4.2c0 3.7 2.34 6.62 5.5 7.4 3.16-.78 5.5-3.7 5.5-7.4V3.4L8 1.2zm-.75 3.5h1.5v3.25h2.25v1.5H8.75v2.25h-1.5V9.45H5v-1.5h2.25V4.7z"/></svg>`))

	IconShare = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M8 1.5 4.2 5.3l1.06 1.06 1.99-1.99V11h1.5V4.37l1.99 1.99L11.8 5.3 8 1.5zM2.5 10v4.5h11V10H12v3H4v-3H2.5z"/></svg>`))

	IconNetwork = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M6.25 1.5h3.5v3.5h-1V7h4.5v2.5h1.25V14h-4v-4.5h1.25V8.5h-7.5v1H5.5V14h-4V9.5h1.25V7h4.5V5h-1V1.5zm1.5 1.3v.9h.5v-.9h-.5zM3 10.8v1.9h1.2v-1.9H3zm8.8 0v1.9H13v-1.9h-1.2z"/></svg>`))

	IconCloud = ui.MustParseSVG([]byte(`<svg viewBox="0 0 16 16"><path d="M5.4 4.2a3.8 3.8 0 0 1 7.36 1.1A2.7 2.7 0 0 1 12.8 10.7H4.2a2.9 2.9 0 0 1-.4-5.77 3.78 3.78 0 0 1 1.6-.73zm2.6 2.3-2.2 2.2.95.95.55-.55v3.4h1.4V9.1l.55.55.95-.95L8 6.5z"/></svg>`))
)
