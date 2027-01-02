//go:build linux

package app

import (
	"sync"

	"github.com/ebitengine/purego"
)

var (
	mallocTrimOnce sync.Once
	mallocTrimFn   func(uintptr) int32
)

// trimNativeHeap invokes glibc's malloc_trim(0) via purego (CGO_ENABLED=0) so freed GTK4, GSK,
// Cairo, Pango, GdkPixbuf, and Mesa/Vulkan C-heap arenas are returned to the Linux kernel instead
// of staying pinned in process RSS after screenshots or screen recording windows close.
func trimNativeHeap() {
	mallocTrimOnce.Do(func() {
		defer func() { _ = recover() }()
		lib, err := purego.Dlopen("libc.so.6", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil || lib == 0 {
			return
		}
		sym, err := purego.Dlsym(lib, "malloc_trim")
		if err != nil || sym == 0 {
			return
		}
		purego.RegisterFunc(&mallocTrimFn, sym)
	})
	if mallocTrimFn != nil {
		_ = mallocTrimFn(0)
	}
}
