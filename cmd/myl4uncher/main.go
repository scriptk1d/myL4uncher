package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/app"
	"github.com/scriptk1d/myL4uncher/internal/appicon"
	"github.com/scriptk1d/nothing/desktop"
)

func main() {
	if len(os.Args) > 1 {
		if cmd, ok := app.ParseCLICommand(os.Args[1:]); ok && cmd.Action == "help" {
			fmt.Println(app.CLIUsageText())
			return
		}
	}
	desktop.PrepareLinuxRuntime(desktop.LinuxDesktopEntryOptions{
		Slug:        "io.github.scriptk1d.myl4uncher",
		Name:        "myL4uncher",
		GenericName: "Productivity Launcher & Developer Workbench",
		Comment:     "Desktop Launcher, Calculator, Clipboard History, Password Vault, Notes, and LAN File Sharing",
		Categories:  "Utility;Development;System;Network;",
	})
	app.SyncLinuxRendererEnv()
	appicon.EnsureLinuxPortalIdentity()

	desktop.App.SetName("myL4uncher")
	_ = desktop.ApplyTransparentCanvasGTKCSS()
	if !desktop.App.RequestSingleInstanceLock() {
		return
	}

	desktop.App.SetActivationPolicy(desktop.ActivationPolicyAccessory)
	desktop.App.OnWindowAllClosed(func() {}) // Keep running as background tray launcher

	launcher := app.New()
	launcher.ApplyEarlyTheme()

	desktop.App.OnSecondInstance(func(args []string, _ string) {
		launcher.HandleCommandArgs(args)
	})
	desktop.App.WhenReady(func() {
		launcher.Ready()
		if len(os.Args) > 1 {
			launcher.HandleStartupArgs(os.Args[1:])
		}
	})

	if err := desktop.App.Run(); err != nil {
		log.Print(err)
		time.Sleep(25 * time.Millisecond)
		os.Exit(1)
	}
}
