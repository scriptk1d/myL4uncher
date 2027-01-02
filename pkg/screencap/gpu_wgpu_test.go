package screencap

import (
	"image"
	"image/color"
	"testing"

	"github.com/gogpu/naga"
)

func TestWGSLComputeShadersCompileToSPIRV(t *testing.T) {
	shaders := []struct {
		name string
		src  string
	}{
		{"box_blur", wgslBoxBlurPass},
		{"mosaic", wgslMosaic},
		{"grayscale", wgslGrayscale},
		{"invert", wgslInvert},
	}
	for _, tc := range shaders {
		t.Run(tc.name, func(t *testing.T) {
			spirv, err := naga.Compile(tc.src)
			if err != nil {
				t.Fatalf("naga.Compile(%s) failed: %v", tc.name, err)
			}
			if len(spirv) < 20 {
				t.Fatalf("naga.Compile(%s) produced unexpectedly small SPIR-V (%d bytes)", tc.name, len(spirv))
			}
			// Check SPIR-V magic number 0x07230203 (little-endian).
			if spirv[0] != 0x03 || spirv[1] != 0x02 || spirv[2] != 0x23 || spirv[3] != 0x07 {
				t.Fatalf("naga.Compile(%s) invalid SPIR-V magic: %x", tc.name, spirv[:4])
			}
		})
	}
}

func TestGPUComputeParityAndFallback(t *testing.T) {
	info := GPUInfo()
	t.Logf("gogpu/wgpu hardware compute: available=%v backend=%q adapter=%q type=%q",
		info.Available, info.Backend, info.AdapterName, info.DeviceType)

	// Build a 320x240 non-trivial pattern (> gpuBlurMinPixels & > gpuMosaicMinPixels).
	const w, h = 320, 240
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			src.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x*7 + y*3) & 255),
				G: uint8((x*3 + y*11) & 255),
				B: uint8((x*13 + y*5) & 255),
				A: uint8(180 + ((x + y) % 76)),
			})
		}
	}

	// Verify multi-pass blur works seamlessly (via GPU if present, or SIMD CPU fallback).
	gotBlur := boxBlurMultiPassNRGBA(src, 8, 2)
	wantBlur := boxBlurNRGBACPU(boxBlurNRGBACPU(src, 8), 8)
	if len(gotBlur.Pix) != len(wantBlur.Pix) {
		t.Fatalf("blur size mismatch: got %d want %d", len(gotBlur.Pix), len(wantBlur.Pix))
	}
	for i := range gotBlur.Pix {
		if gotBlur.Pix[i] != wantBlur.Pix[i] {
			t.Fatalf("boxBlurMultiPassNRGBA mismatch at byte %d: got %d want %d", i, gotBlur.Pix[i], wantBlur.Pix[i])
		}
	}

	// Verify grayscale & invert work identically on large 640x512 images (> gpuFilterMinPixels).
	large := image.NewNRGBA(image.Rect(0, 0, 640, 512))
	for i := range large.Pix {
		large.Pix[i] = uint8((i*37 + 19) & 255)
	}
	gotGray := ToGrayscale(large)
	wantGray := CloneNRGBA(large)
	grayscaleNRGBAPix(wantGray.Pix)
	for i := range gotGray.Pix {
		if gotGray.Pix[i] != wantGray.Pix[i] {
			t.Fatalf("ToGrayscale mismatch at byte %d: got %d want %d", i, gotGray.Pix[i], wantGray.Pix[i])
		}
	}

	gotInv := InvertColors(large)
	wantInv := CloneNRGBA(large)
	invertNRGBAPix(wantInv.Pix)
	for i := range gotInv.Pix {
		if gotInv.Pix[i] != wantInv.Pix[i] {
			t.Fatalf("InvertColors mismatch at byte %d: got %d want %d", i, gotInv.Pix[i], wantInv.Pix[i])
		}
	}
	ReleaseIdleGPUBuffers()
	// Verify full teardown + subsequent re-initialization works cleanly with identical output.
	gotInv2 := InvertColors(large)
	for i := range gotInv2.Pix {
		if gotInv2.Pix[i] != wantInv.Pix[i] {
			t.Fatalf("InvertColors after ReleaseIdleGPUBuffers mismatch at byte %d: got %d want %d", i, gotInv2.Pix[i], wantInv.Pix[i])
		}
	}
	ReleaseIdleGPUBuffers()
}

func TestClosedPinQueueCompactsToPNGAndRestores(t *testing.T) {
	pm := NewPinManager()
	img := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 251), G: uint8(y % 251), B: 140, A: 255})
		}
	}
	it := pm.AddImagePin("mem-test", img)
	it.Document().Add(Annotation{Tool: ToolRect, X: 20, Y: 20, W: 100, H: 80})

	if !pm.ClosePin(it.ID) {
		t.Fatal("expected ClosePin to succeed")
	}
	pm.mu.RLock()
	if len(pm.closedQueue) != 1 {
		pm.mu.RUnlock()
		t.Fatalf("expected 1 closed pin, got %d", len(pm.closedQueue))
	}
	closedItem := pm.closedQueue[0]
	if closedItem.SourceImage != nil || closedItem.Doc != nil {
		pm.mu.RUnlock()
		t.Fatal("expected closed pin to drop uncompressed SourceImage and Doc to save RAM")
	}
	if len(closedItem.closedPNG) == 0 || len(closedItem.closedPNG) >= len(img.Pix)/2 {
		pm.mu.RUnlock()
		t.Fatalf("expected compact closedPNG bytes, got %d (raw=%d)", len(closedItem.closedPNG), len(img.Pix))
	}
	pm.mu.RUnlock()

	// Verify SaveBackup + RestoreBackup keeps closed pins compacted without decoding raw RGBA on startup.
	dir := t.TempDir()
	if err := pm.SaveBackup(dir); err != nil {
		t.Fatalf("SaveBackup failed: %v", err)
	}
	pm2 := NewPinManager()
	if _, _, err := pm2.RestoreBackup(dir, nil); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	pm2.mu.RLock()
	if len(pm2.closedQueue) != 1 || pm2.closedQueue[0].SourceImage != nil || len(pm2.closedQueue[0].closedPNG) == 0 {
		pm2.mu.RUnlock()
		t.Fatal("expected RestoreBackup to keep closed queue compacted as PNG bytes")
	}
	pm2.mu.RUnlock()

	restored := pm2.RestoreLastClosed()
	if restored == nil || restored.SourceImage == nil {
		t.Fatal("expected RestoreLastClosed to transparently decode SourceImage")
	}
	if restored.SourceImage.Bounds().Dx() != 640 || restored.SourceImage.Bounds().Dy() != 480 {
		t.Fatalf("unexpected restored dimensions: %v", restored.SourceImage.Bounds())
	}
	if restored.Doc == nil || len(restored.Doc.Annotations) != 1 {
		t.Fatalf("expected restored annotation preserved, got doc=%v", restored.Doc)
	}
}
