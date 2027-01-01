//go:build windows

package screencap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// ShareImageNative invokes the Windows 10+ native Share UI for filePath using a zero-CGO
// WinRT DataTransferManager bridge, falling back to Explorer file reveal if unavailable.
func ShareImageNative(ctx context.Context, filePath, title string) error {
	clean := strings.TrimSpace(filePath)
	if clean == "" {
		return errors.New("empty file path to share")
	}
	abs, err := filepath.Abs(clean)
	if err == nil {
		clean = abs
	}
	if _, err := os.Stat(clean); err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		title = filepath.Base(clean)
	}

	ps, err := exec.LookPath("powershell")
	if err != nil {
		return exec.CommandContext(ctx, "explorer.exe", "/select,"+clean).Start()
	}

	// Use WinRT DataTransferManagerInterop.ShowShareUIForWindow attached to the foreground window.
	escapedPath := strings.ReplaceAll(clean, "'", "''")
	escapedTitle := strings.ReplaceAll(title, "'", "''")
	script := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class WinShareHost {
    [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
}
"@
[Windows.Storage.StorageFile, Windows.Storage, ContentType=WindowsRuntime] | Out-Null
[Windows.ApplicationModel.DataTransfer.DataTransferManager, Windows.ApplicationModel.DataTransfer, ContentType=WindowsRuntime] | Out-Null
$hwnd = [WinShareHost]::GetForegroundWindow()
$file = [Windows.Storage.StorageFile]::GetFileFromPathAsync('%s').GetAwaiter().GetResult()
$dtm = [Windows.ApplicationModel.DataTransfer.DataTransferManager]::GetForCurrentView()
if ($dtm -ne $null) {
    $dtm.add_DataRequested({
        param($sender, $args)
        $req = $args.Request
        $req.Data.Properties.Title = '%s'
        $req.Data.SetStorageItems(@($file))
    })
    [Windows.ApplicationModel.DataTransfer.DataTransferManager]::ShowShareUI()
} else {
    Start-Process explorer.exe -ArgumentList ('/select,"' + '%s' + '"')
}
`, escapedPath, escapedTitle, escapedPath)

	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Run(); err != nil {
		// Graceful fallback to opening Explorer with the file selected.
		return exec.CommandContext(ctx, "explorer.exe", "/select,"+clean).Start()
	}
	return nil
}
