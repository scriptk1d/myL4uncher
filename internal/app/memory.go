package app

import (
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
)

var (
	reclaimMu    sync.Mutex
	reclaimTimer *time.Timer
)

// ConfigureRuntimeMemory tunes Go's garbage collector for a resident desktop tray launcher
// so transient 4K screenshot/recording spikes never stay pinned in process RSS when idle.
func ConfigureRuntimeMemory() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(256 << 20)
	}
}

// reclaimMemorySoon schedules a debounced GPU buffer release + GC + OS page return (MADV_DONTNEED).
func reclaimMemorySoon(delay time.Duration) {
	if delay <= 0 {
		delay = 350 * time.Millisecond
	}
	reclaimMu.Lock()
	if reclaimTimer != nil {
		reclaimTimer.Reset(delay)
		reclaimMu.Unlock()
		return
	}
	reclaimTimer = time.AfterFunc(delay, func() {
		reclaimMu.Lock()
		reclaimTimer = nil
		reclaimMu.Unlock()
		screencap.ReleaseIdleGPUBuffers()
		runtime.GC()
		debug.FreeOSMemory()
	})
	reclaimMu.Unlock()
}
