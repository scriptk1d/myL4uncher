package app

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

// CLICommand represents a parsed first-instance or second-instance CLI command invocation.
type CLICommand struct {
	Action      string // "toggle", "show", "hide", "super", "settings", "feature", "snip", "pin", "pin_show", "pin_hide", "pin_group", "history", "help"
	FeatureCode string
	PinArg      string
	PinGroup    string
	SnipOpts    SnipLaunchOptions
}

// ParseCLICommand parses rich launcher & screenshot CLI flags (both --flag and subcommand forms).
func ParseCLICommand(args []string) (CLICommand, bool) {
	var cmd CLICommand
	matched := false

	parseWxH := func(s string) (int, int, bool) {
		parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "x")
		if len(parts) != 2 {
			return 0, 0, false
		}
		w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
			return 0, 0, false
		}
		return w, h, true
	}

	parseRegion := func(s string) (image.Rectangle, bool) {
		parts := strings.Split(strings.TrimSpace(s), ",")
		if len(parts) != 4 {
			return image.Rectangle{}, false
		}
		x, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		y, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		w, e3 := strconv.Atoi(strings.TrimSpace(parts[2]))
		h, e4 := strconv.Atoi(strings.TrimSpace(parts[3]))
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || w <= 0 || h <= 0 {
			return image.Rectangle{}, false
		}
		return image.Rect(x, y, x+w, y+h), true
	}

	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if arg == "" {
			continue
		}
		nextVal := func() (string, bool) {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				return strings.TrimSpace(args[i]), true
			}
			return "", false
		}
		switch arg {
		case "--help", "-h", "help":
			cmd.Action = "help"
			return cmd, true
		case "--toggle":
			cmd.Action = "toggle"
			matched = true
		case "--show":
			cmd.Action = "show"
			matched = true
		case "--hide", "--silent", "--autostart":
			cmd.Action = "hide"
			matched = true
		case "--super":
			cmd.Action = "super"
			matched = true
		case "--settings":
			cmd.Action = "settings"
			matched = true
		case "--feature":
			if v, ok := nextVal(); ok && v != "" {
				cmd.Action = "feature"
				cmd.FeatureCode = v
				matched = true
			}
		case "--snip", "snip":
			cmd.Action = "snip"
			matched = true
		case "--snip-last", "snip-last":
			cmd.Action = "snip"
			cmd.SnipOpts.RepeatLast = true
			matched = true
		case "--active-window":
			cmd.Action = "snip"
			cmd.SnipOpts.Mode = screencap.ModeActiveWindow
			matched = true
		case "--fullscreen":
			cmd.Action = "snip"
			cmd.SnipOpts.Mode = screencap.ModeFullScreen
			if cmd.SnipOpts.AutoAction == "" {
				cmd.SnipOpts.AutoAction = "copy"
			}
			matched = true
		case "--super-snip":
			cmd.Action = "snip"
			cmd.SnipOpts.SuperSnip = true
			matched = true
		case "--whiteboard":
			cmd.Action = "snip"
			cmd.SnipOpts.Mode = screencap.ModeWhiteboard
			if v, ok := nextVal(); ok {
				if w, h, okWH := parseWxH(v); okWH {
					cmd.SnipOpts.CustomW = w
					cmd.SnipOpts.CustomH = h
				}
			}
			matched = true
		case "--transparent-whiteboard":
			cmd.Action = "snip"
			cmd.SnipOpts.Mode = screencap.ModeTransparentWhiteboard
			if v, ok := nextVal(); ok {
				if w, h, okWH := parseWxH(v); okWH {
					cmd.SnipOpts.CustomW = w
					cmd.SnipOpts.CustomH = h
				}
			}
			matched = true
		case "--history":
			cmd.Action = "history"
			matched = true
		case "--pin", "pin", "--pin-clipboard":
			cmd.Action = "pin"
			if arg != "--pin-clipboard" {
				if v, ok := nextVal(); ok {
					cmd.PinArg = v
				}
			}
			matched = true
		case "--pin-show":
			cmd.Action = "pin_show"
			if v, ok := nextVal(); ok {
				cmd.PinGroup = v
			}
			matched = true
		case "--pin-hide":
			cmd.Action = "pin_hide"
			if v, ok := nextVal(); ok {
				cmd.PinGroup = v
			}
			matched = true
		case "--pin-group":
			cmd.Action = "pin_group"
			if v, ok := nextVal(); ok {
				cmd.PinGroup = v
			}
			matched = true

		// Capture & export modifiers (imply --snip if no primary action set yet)
		case "--delay":
			if v, ok := nextVal(); ok {
				if sec, err := strconv.Atoi(v); err == nil && sec >= 0 && sec <= 30 {
					cmd.SnipOpts.DelaySec = sec
					if cmd.Action == "" {
						cmd.Action = "snip"
					}
					matched = true
				}
			}
		case "--region":
			if v, ok := nextVal(); ok {
				if r, okR := parseRegion(v); okR {
					cmd.SnipOpts.InitialRect = r
					if cmd.Action == "" {
						cmd.Action = "snip"
					}
					matched = true
				}
			}
		case "--size":
			if v, ok := nextVal(); ok {
				if w, h, okWH := parseWxH(v); okWH {
					cmd.SnipOpts.CustomW = w
					cmd.SnipOpts.CustomH = h
					if cmd.Action == "" {
						cmd.Action = "snip"
					}
					matched = true
				}
			}
		case "--unit":
			if v, ok := nextVal(); ok {
				if strings.EqualFold(v, "dip") {
					cmd.SnipOpts.Unit = screencap.UnitDIP
				} else {
					cmd.SnipOpts.Unit = screencap.UnitPX
				}
				matched = true
			}
		case "--ratio":
			if v, ok := nextVal(); ok {
				cmd.SnipOpts.AspectRatio = screencap.AspectRatio(v)
				matched = true
			}
		case "--round":
			if v, ok := nextVal(); ok {
				if rad, err := strconv.Atoi(v); err == nil && rad >= 0 && rad <= 64 {
					cmd.SnipOpts.CornerRadius = rad
					matched = true
				}
			}
		case "--cursor":
			b := true
			cmd.SnipOpts.IncludeCursor = &b
			matched = true
		case "--no-cursor":
			b := false
			cmd.SnipOpts.IncludeCursor = &b
			matched = true
		case "--shadow":
			b := true
			cmd.SnipOpts.ShadowExport = &b
			matched = true
		case "--copy":
			cmd.SnipOpts.AutoAction = "copy"
			if cmd.Action == "" {
				cmd.Action = "snip"
			}
			matched = true
		case "--copy-file":
			cmd.SnipOpts.AutoAction = "copy_file"
			if cmd.Action == "" {
				cmd.Action = "snip"
			}
			matched = true
		case "--save", "--quick-save":
			cmd.SnipOpts.AutoAction = "save"
			if cmd.Action == "" {
				cmd.Action = "snip"
			}
			matched = true
		case "--output", "-o":
			if v, ok := nextVal(); ok && v != "" {
				cmd.SnipOpts.OutputPath = v
				cmd.SnipOpts.AutoAction = "save"
				if cmd.Action == "" {
					cmd.Action = "snip"
				}
				matched = true
			}
		case "--ocr":
			cmd.SnipOpts.AutoAction = "ocr"
			if cmd.Action == "" {
				cmd.Action = "snip"
			}
			matched = true
		case "--qr":
			cmd.SnipOpts.AutoAction = "qr"
			if cmd.Action == "" {
				cmd.Action = "snip"
			}
			matched = true
		case "--share":
			cmd.SnipOpts.AutoAction = "share"
			if cmd.Action == "" {
				cmd.Action = "snip"
			}
			matched = true
		case "--external":
			if v, ok := nextVal(); ok && v != "" {
				cmd.SnipOpts.ExternalCmd = v
				cmd.SnipOpts.AutoAction = "external"
				if cmd.Action == "" {
					cmd.Action = "snip"
				}
				matched = true
			}
		}
	}
	return cmd, matched
}

// CLIUsageText returns formatted command-line help for all launcher and screenshot options.
func CLIUsageText() string {
	return strings.TrimSpace(`
myL4uncher CLI Options:
  --toggle | --show | --hide | --silent | --super | --settings
  --feature <code>                Open any built-in feature by code
  --snip [options]                Launch F1 full-screen snip & annotation overlay
  --snip-last                     Repeat last captured screen region
  --active-window                 Capture active foreground window
  --fullscreen                    Capture full screen
  --super-snip                    Launch Super Snip & scroll-stitch mode
  --whiteboard [WxH]              Launch solid whiteboard annotation mode
  --transparent-whiteboard [WxH]  Launch transparent whiteboard mode
  --history                       Replay screenshot history in F1 overlay
  --pin [path|url|#hex|text]      Pin clipboard, file, web image, color, or text
  --pin-show [group]              Show floating pins (optionally filtered by group)
  --pin-hide [group]              Hide floating pins (optionally filtered by group)
  --pin-group <name>              Switch active pin group

Snip / Capture Modifiers:
  --delay <0-30>                  Countdown delay in seconds
  --region <x,y,w,h>              Pre-lock capture region in DIPs
  --size <WxH>                    Pre-lock centered custom capture dimensions
  --unit <px|dip>                 Dimension display/input unit
  --ratio <free|1:1|4:3|3:2|16:9|21:9>  Fixed aspect ratio lock
  --round <0-64>                  Rounded rectangle capture corner radius
  --cursor | --no-cursor          Include or hide OS cursor pointer
  --shadow                        Export with soft drop shadow & border
  --copy | --copy-file | --save | -o <path> | --ocr | --qr | --share | --external <cmd>
`)
}

func (a *Application) executeCLICommand(cmd CLICommand) bool {
	switch cmd.Action {
	case "help":
		fmt.Println(CLIUsageText())
		return true
	case "toggle":
		a.ToggleMain()
		return true
	case "show":
		a.ShowMain()
		return true
	case "hide":
		a.hideMainPanel()
		return true
	case "super":
		a.ToggleSuperPanel()
		return true
	case "settings":
		a.OpenSettings()
		return true
	case "feature":
		a.ShowMainWithFeature(cmd.FeatureCode, core.Payload{})
		return true
	case "snip":
		if a.snipHost != nil {
			a.snipHost.StartSnipWithOptions(cmd.SnipOpts)
			return true
		}
	case "history":
		if a.snipHost != nil {
			opts := cmd.SnipOpts
			opts.HasHistoryIndex = true
			opts.OpenHistoryIdx = 0
			a.snipHost.StartSnipWithOptions(opts)
			return true
		}
	case "pin":
		if a.shotProv != nil {
			a.shotProv.PinFromCLI(cmd.PinArg)
			return true
		}
	case "pin_show":
		if a.shotProv != nil {
			a.shotProv.PinManager().SetGroupVisible(cmd.PinGroup, true)
			return true
		}
	case "pin_hide":
		if a.shotProv != nil {
			a.shotProv.PinManager().SetGroupVisible(cmd.PinGroup, false)
			return true
		}
	case "pin_group":
		if a.shotProv != nil && cmd.PinGroup != "" {
			a.shotProv.PinManager().SetActiveGroup(cmd.PinGroup)
			return true
		}
	}
	return false
}
