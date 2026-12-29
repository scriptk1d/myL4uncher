package main

import (
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/scriptk1d/myL4uncher/internal/app"
	"github.com/scriptk1d/myL4uncher/internal/platformfx"
)

// transparentCanvasGTKCSS overrides desktop user GTK4 stylesheets (such as KDE
// Plasma's ~/.config/gtk-4.0/gtk.css at GTK_STYLE_PROVIDER_PRIORITY_USER) so
// fixed-canvas Wayland panel windows never paint a GTK theme background outside
// the active opaque launcher bar.
const transparentCanvasGTKCSS = `
window.mygo-transparent,
window.mygo-transparent.background,
window.mygo-transparent.csd,
window.mygo-transparent.solid-csd,
window.mygo-transparent > contents,
window.mygo-transparent > box,
window.mygo-transparent box,
window.mygo-transparent graphicsoffload,
window.mygo-transparent widget {
	background: none;
	background-color: transparent;
	background-image: none;
	box-shadow: none;
	border: none;
	outline: none;
	border-radius: 0;
}
`

func main() {
	platformfx.PrepareLinuxRuntime()

	mygo.App.SetName("myL4uncher")
	_ = mygo.Theme.SetGTKCSS(transparentCanvasGTKCSS)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {}) // Keep running as background tray launcher

	launcher := app.New()
	launcher.ApplyEarlyTheme()

	mygo.App.OnSecondInstance(func(args []string, _ string) {
		launcher.HandleCommandArgs(args)
	})
	mygo.App.WhenReady(func() {
		launcher.Ready()
		if len(os.Args) > 1 {
			launcher.HandleStartupArgs(os.Args[1:])
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
