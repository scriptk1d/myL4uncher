//go:build nofakecgo && !cgo && (linux || darwin) && (amd64 || arm64)

package screencap

// Ensure purego provides the single shared fakecgo runtime (_cgo_init / crosscall2)
// when building with -tags=nofakecgo so gogpu/wgpu (goffi) and UI (purego) link cleanly
// both in full desktop binaries and standalone pkg/screencap test binaries.
import _ "github.com/ebitengine/purego"
