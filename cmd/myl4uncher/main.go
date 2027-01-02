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
	app.ConfigureRuntimeMemory()
	if app.IsScreenRecWorkerArgs(os.Args[1:]) {
		os.Exit(app.RunScreenRecWorker(os.Args[1:]))
	}
	relaunching := app.WaitForRelaunchParent(os.Args[1:])
	filteredArgs := app.StripInternalLaunchArgs(os.Args[1:])
	if len(filteredArgs) > 0 {
		if cmd, ok := app.ParseCLICommand(filteredArgs); ok && cmd.Action == "help" {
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
	locked := desktop.App.RequestSingleInstanceLock()
	if !locked && relaunching {
		for i := 0; i < 30 && !locked; i++ {
			time.Sleep(100 * time.Millisecond)
			locked = desktop.App.RequestSingleInstanceLock()
		}
	}
	if !locked {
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
		if len(filteredArgs) > 0 {
			launcher.HandleStartupArgs(filteredArgs)
		}
	})

	if err := desktop.App.Run(); err != nil {
		log.Print(err)
		time.Sleep(25 * time.Millisecond)
		os.Exit(1)
	}
}
