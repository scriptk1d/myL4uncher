package app

import (
	"image/color"
	"testing"

	"github.com/scriptk1d/myL4uncher/pkg/screencap"
	"github.com/scriptk1d/nothing/ui"
)

func TestPinWindowHost_ViewReactivityAndMutations(t *testing.T) {
	pm := screencap.NewPinManager()
	it := pm.AddColorCardPin(color.NRGBA{R: 56, G: 189, B: 248, A: 255})
	host := newPinWindowHost(pm)

	fp := &floatingPin{
		id:     it.ID,
		revSig: ui.NewSignal[uint64](1),
		bmp:    ui.NewBitmap(it.EffectiveImage()),
	}

	tt := ui.NewTester(host.buildPinView(it.ID, fp), 320, 220)
	defer tt.Close()
	tt.Advance(0)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("floating pin view has untracked signal reads: %v", unt)
	}

	// Verify mutations update underlying pin state cleanly.
	host.cycleAlphaBG(it.ID)
	if got := pm.Get(it.ID).AlphaBgMode; got != screencap.AlphaBgCheckerboard {
		t.Fatalf("expected AlphaBgCheckerboard after 1st cycle, got %v", got)
	}
	host.cycleAlphaBG(it.ID)
	if got := pm.Get(it.ID).AlphaBgMode; got != screencap.AlphaBgWhite {
		t.Fatalf("expected AlphaBgWhite after cycle, got %v", got)
	}
	host.mutatePin(it.ID, func(p *screencap.PinItem) {
		p.RotationSteps = (p.RotationSteps + 1) % 4
		p.Opacity = 0.65
		p.Grayscale = true
	})
	updated := pm.Get(it.ID)
	if updated.RotationSteps != 1 || updated.Opacity != 0.65 || !updated.Grayscale {
		t.Fatalf("unexpected pin state after mutatePin: %+v", updated)
	}
	fp.revSig.Set(fp.revSig.Peek() + 1)
	tt.Advance(0)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("floating pin view untracked signal reads after update: %v", unt)
	}
}
