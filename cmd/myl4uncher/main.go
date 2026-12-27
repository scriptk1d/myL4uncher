package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/scriptk1d/myL4uncher/internal/app"
	"github.com/scriptk1d/myL4uncher/internal/platformfx"
)

func main() {
	platformfx.PrepareLinuxRuntime()

	mygo.App.SetName("myL4uncher")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {}) // Keep running as background tray launcher

	launcher := app.New()
	launcher.ApplyEarlyTheme()

	mygo.App.OnSecondInstance(func([]string, string) {
		launcher.ToggleMain()
	})
	mygo.App.WhenReady(launcher.Ready)

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
