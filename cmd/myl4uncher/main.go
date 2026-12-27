package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/scriptk1d/myL4uncher/internal/app"
)

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	mygo.App.SetName("myL4uncher")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {}) // Keep running as background tray launcher

	launcher := app.New()
	launcher.ApplyEarlyTheme()

	mygo.App.OnSecondInstance(func([]string, string) {
		launcher.ShowMain()
	})
	mygo.App.WhenReady(launcher.Ready)

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
