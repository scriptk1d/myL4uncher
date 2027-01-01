package screencap

import (
	"image"
	"image/color"
	"testing"
)

func TestRenderAllSixNumberStyles(t *testing.T) {
	styles := []NumberStyle{
		NumberFilledCircle,
		NumberHollowCircle,
		NumberFilledSquare,
		NumberHollowSquare,
		NumberPin,
		NumberPlain,
	}

	bg := color.NRGBA{R: 30, G: 34, B: 44, A: 255}
	fg := color.NRGBA{R: 239, G: 68, B: 68, A: 255}

	makeBase := func() *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, 120, 120))
		for y := 0; y < 120; y++ {
			for x := 0; x < 120; x++ {
				img.SetNRGBA(x, y, bg)
			}
		}
		return img
	}

	rendered := make(map[NumberStyle]*image.NRGBA, len(styles))
	for i, st := range styles {
		doc := NewDocument(makeBase())
		doc.Add(Annotation{
			Tool:        ToolNumber,
			X:           60,
			Y:           60,
			Color:       FromNRGBA(fg),
			StrokeWidth: 32,
			StepNumber:  i + 1,
			NumberStyle: st,
		})
		out := doc.Render()
		rendered[st] = out

		changed := 0
		for y := 20; y < 100; y++ {
			for x := 20; x < 100; x++ {
				if out.NRGBAAt(x, y) != bg {
					changed++
				}
			}
		}
		if changed < 20 {
			t.Fatalf("number style %q rendered too few pixels (%d)", st, changed)
		}
	}

	// Verify HollowCircle preserves background inside the ring (between digit and ring edge),
	// whereas FilledCircle fills that interior with red.
	filledPx := rendered[NumberFilledCircle].NRGBAAt(70, 60)
	hollowPx := rendered[NumberHollowCircle].NRGBAAt(70, 60)
	if filledPx.R < 200 || filledPx.G > 100 {
		t.Fatalf("expected FilledCircle interior at (70,60) to be red, got %+v", filledPx)
	}
	if hollowPx != bg {
		t.Fatalf("expected HollowCircle interior at (70,60) to stay background %+v, got %+v", bg, hollowPx)
	}
}
