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
	reclaimMu     sync.Mutex
	reclaimTimer  *time.Timer
	reclaimFollow *time.Timer
)

// ConfigureRuntimeMemory tunes Go's garbage collector for a resident desktop tray launcher
// so transient 4K screenshot/recording spikes never stay pinned in process RSS when idle.
func ConfigureRuntimeMemory() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(40)
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(160 << 20)
	}
}

func runMemoryReclaimPass() {
	screencap.ReleaseIdleGPUBuffers()
	runtime.GC()
	debug.FreeOSMemory()
	trimNativeHeap()
}

// reclaimMemorySoon schedules a debounced GPU device/buffer teardown + GC + OS page return
// (Go MADV_DONTNEED + Linux glibc malloc_trim(0) / Windows SetProcessWorkingSetSize).
// A brief follow-up pass runs 1.2s later to reclaim finalizer-freed native/Go allocations.
func reclaimMemorySoon(delay time.Duration) {
	if delay <= 0 {
		delay = 300 * time.Millisecond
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
		if reclaimFollow != nil {
			reclaimFollow.Stop()
		}
		reclaimFollow = time.AfterFunc(1200*time.Millisecond, func() {
			reclaimMu.Lock()
			reclaimFollow = nil
			reclaimMu.Unlock()
			runMemoryReclaimPass()
		})
		reclaimMu.Unlock()
		runMemoryReclaimPass()
	})
	reclaimMu.Unlock()
}
