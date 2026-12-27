package uikit

import (
	"github.com/egoist/mygo/ui"
	"github.com/scriptk1d/nothing/icons"
)

// Vector icon tokens sourced from upstream github.com/scriptk1d/nothing/icons,
// supplemented with sharp square-cornered calculator and color swatch glyphs.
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
)
