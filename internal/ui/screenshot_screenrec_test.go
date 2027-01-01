package ui

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/builtin/screenrec"
	"github.com/scriptk1d/myL4uncher/internal/builtin/screenshot"
	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/ui"
)

func TestScreenshotAndScreenRecStudio_RenderAndAuditScreenshots(t *testing.T) {
	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	shotProv := screenshot.NewProvider(cfgStore, tmp)
	recProv := screenrec.NewProvider(cfgStore, tmp)

	// Seed a rich sample image and one pin so the UI renders realistic populated state.
	sampleImg := screencap.NewWhiteboard(800, 460, color.NRGBA{R: 30, G: 41, B: 59, A: 255})
	doc := screencap.NewDocument(sampleImg)
	doc.Add(screencap.Annotation{Tool: screencap.ToolRoundRect, X: 40, Y: 40, W: 220, H: 120, CornerRadius: 12, Color: screencap.RGBAJSON{R: 56, G: 189, B: 248, A: 255}, StrokeWidth: 4})
	doc.Add(screencap.Annotation{Tool: screencap.ToolArrow, Points: []screencap.PointF{{X: 270, Y: 100}, {X: 440, Y: 180}}, ArrowStyle: screencap.ArrowClassic, ArrowDirection: screencap.ArrowForward, Color: screencap.RGBAJSON{R: 239, G: 68, B: 68, A: 255}, StrokeWidth: 4})
	doc.Add(screencap.Annotation{Tool: screencap.ToolNumber, X: 460, Y: 190, Color: screencap.RGBAJSON{R: 239, G: 68, B: 68, A: 255}, FontScale: 2})
	doc.Add(screencap.Annotation{Tool: screencap.ToolText, X: 495, Y: 175, Text: "STEP 1 PRO", Filled: true, FillColor: screencap.RGBAJSON{R: 15, G: 23, B: 42, A: 230}, Color: screencap.RGBAJSON{R: 248, G: 250, B: 252, A: 255}, FontScale: 2})
	pngBytes, err := screencap.EncodePNG(doc.Render())
	if err != nil {
		t.Fatalf("encode sample png: %v", err)
	}
	shotProv.PinManager().AddColorCardPin(color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	shotProv.PinManager().AddImagePin("Demo Capture", doc.Render())

	outDir := os.Getenv("MYL4UNCHER_CAPTURE_NEW_DIR")
	if outDir != "" {
		_ = os.MkdirAll(outDir, 0o755)
	}

	themes := []struct {
		name   string
		mode   string
		scheme string
	}{
		{"dark", "dark", "Catppuccin Mocha"},
		{"light", "light", "Catppuccin Latte"},
	}

	for _, th := range themes {
		i18n.Set("zh-CN")
		uikit.ThemeModeSignal.Set(th.mode)
		uikit.ThemeSchemeSignal.Set(th.scheme)
		uikit.SyncThemeManager()

		// 1. Screenshot & Pin Studio
		{
			sess := shotProv.OpenSession(core.SessionContext{
				FeatureCode: "screenshot.studio",
				Payload:     core.InspectImage(pngBytes),
			})
			host := NewDetachedHost(sess, ui.NewSignal(""), ui.NewSignal(""), nil, nil)
			tt := ui.NewTester(host.View, 1200, 750)
			tt.Advance(0)
			if unt := tt.Untracked(); len(unt) > 0 {
				t.Errorf("screenshot.studio (%s) untracked signal reads: %v", th.name, unt)
			}
			if outDir != "" {
				saveAuditPNG(t, outDir, "screenshot-studio-"+th.name+".png", tt)
			}
			tt.Close()
			sess.Close()
		}

		// 2. Screen Recorder Studio
		{
			sess := recProv.OpenSession(core.SessionContext{
				FeatureCode: "screenrec.studio",
			})
			host := NewDetachedHost(sess, ui.NewSignal(""), ui.NewSignal(""), nil, nil)
			tt := ui.NewTester(host.View, 980, 640)
			tt.Advance(0)
			if unt := tt.Untracked(); len(unt) > 0 {
				t.Errorf("screenrec.studio (%s) untracked signal reads: %v", th.name, unt)
			}
			if outDir != "" {
				saveAuditPNG(t, outDir, "screenrec-studio-"+th.name+".png", tt)
			}
			tt.Close()
			sess.Close()
		}
	}
}

func TestChaos_7Dimensions_ScreenshotAndScreenRec(t *testing.T) {
	// Dimension 1: Inaction / Empty / Boundary
	if s := screencap.SamplePixel(nil, 10, 10); s.Valid {
		t.Fatalf("expected invalid sample on nil image")
	}
	if _, err := screencap.ImportPaletteJSON(`{"swatches":[]}`); err == nil {
		t.Fatalf("expected error on empty swatches palette")
	}
	if _, err := screencap.ExtractText(context.Background(), nil, ""); err == nil {
		t.Fatalf("expected error on nil OCR image")
	}
	if err := screencap.SendToExternalApp(context.Background(), "", ""); err == nil {
		t.Fatalf("expected error on empty external command")
	}

	// Dimension 2: Error paths & corrupted disk state recovery
	corruptDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(corruptDir, "history.json"), []byte("{not-valid-json"), 0o600)
	hs := screencap.NewHistoryStore(corruptDir, 10)
	if len(hs.List()) != 0 {
		t.Fatalf("expected graceful empty list on corrupted history.json")
	}
	rhs := pkgrec.NewHistoryStore(corruptDir, 10)
	if len(rhs.List()) != 0 {
		t.Fatalf("expected graceful empty list on corrupted recording history.json")
	}

	// Dimension 3: Repetition & Idempotency
	doc := screencap.NewDocument(screencap.NewWhiteboard(200, 120, color.NRGBA{R: 255, G: 255, B: 255, A: 255}))
	for i := 0; i < 10; i++ {
		if doc.Undo() {
			t.Fatalf("unexpected Undo success on empty stack")
		}
		if doc.Redo() {
			t.Fatalf("unexpected Redo success on empty stack")
		}
	}
	rec := pkgrec.NewRecorder(rhs)
	for i := 0; i < 5; i++ {
		rec.Stop()
		rec.Cancel()
	}

	// Dimension 4: Out-of-Order Operations
	if rec.Pause() || rec.Resume() {
		t.Fatalf("Pause/Resume must return false when idle")
	}
	ann := doc.Add(screencap.Annotation{Tool: screencap.ToolRect, X: 10, Y: 10, W: 50, H: 40})
	doc.Delete(ann.ID)
	if doc.RotateBy(ann.ID, 45) {
		t.Fatalf("RotateBy on deleted annotation must fail")
	}

	// Dimension 5: Concurrency & Race Safety
	pm := screencap.NewPinManager()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			it := pm.AddColorCardPin(color.NRGBA{R: uint8(idx * 30), G: 100, B: 200, A: 255})
			pm.Update(it.ID, func(p *screencap.PinItem) {
				p.Opacity = 0.7
				p.RotationSteps = idx % 4
			})
			_ = pm.ToggleSolo(it.ID)
			_ = pm.ToggleSolo(it.ID)
			_ = pm.Items("")
		}(g)
	}
	wg.Wait()
	if len(pm.Items("")) != 8 {
		t.Fatalf("expected 8 concurrent pins, got %d", len(pm.Items("")))
	}

	// Dimension 6: Interruption & Cancellation
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := screencap.Capture(ctx, screencap.CaptureOptions{Mode: screencap.ModeWhiteboard, DelaySec: 5}); err == nil {
		t.Fatalf("expected canceled context error during delayed capture")
	}

	// Dimension 7: Environment / Live Theme & Language Switch mid-session
	tmp := t.TempDir()
	cfgStore := store.NewConfigStore(filepath.Join(tmp, "config.json"))
	shotProv := screenshot.NewProvider(cfgStore, tmp)
	sess := shotProv.OpenSession(core.SessionContext{FeatureCode: "screenshot.studio"})
	host := NewDetachedHost(sess, ui.NewSignal(""), ui.NewSignal(""), nil, nil)
	tt := ui.NewTester(host.View, 1100, 700)
	tt.Advance(0)
	i18n.Set("en-US")
	uikit.ThemeModeSignal.Set("light")
	uikit.SyncThemeManager()
	tt.Advance(16 * time.Millisecond)
	i18n.Set("zh-CN")
	uikit.ThemeModeSignal.Set("dark")
	uikit.SyncThemeManager()
	tt.Advance(16 * time.Millisecond)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Errorf("untracked signal reads after live theme/lang switch: %v", unt)
	}
	tt.Close()
	sess.Close()

	// Verify ConstrainRect invariants across all aspect ratios
	baseRect := image.Rect(0, 0, 160, 160)
	r169 := screencap.ConstrainRect(baseRect, screencap.Ratio16x9)
	if r169.Dx() != 160 || r169.Dy() != 90 {
		t.Fatalf("expected 160x90 for 16:9 ratio, got %dx%d", r169.Dx(), r169.Dy())
	}
}
