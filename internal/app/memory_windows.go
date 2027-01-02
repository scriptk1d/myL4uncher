//go:build windows

package app

import "syscall"

var (
	memKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProcess        = memKernel32.NewProc("GetCurrentProcess")
	procSetProcessWorkingSetSize = memKernel32.NewProc("SetProcessWorkingSetSize")
)

// trimNativeHeap asks Windows to trim unused pages from the process working set after
// heavy 4K screenshot/recording buffers and windows are released.
func trimNativeHeap() {
	h, _, _ := procGetCurrentProcess.Call()
	if h == 0 {
		return
	}
	negOne := ^uintptr(0)
	_, _, _ = procSetProcessWorkingSetSize.Call(h, negOne, negOne)
}
