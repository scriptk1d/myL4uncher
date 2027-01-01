package app

import (
	"testing"

	pkgrec "github.com/scriptk1d/myL4uncher/pkg/screenrec"
	"github.com/scriptk1d/nothing/ui"
)

func TestRecOverlayHost_ViewReactivity(t *testing.T) {
	layer := pkgrec.NewLiveAnnotationLayer()
	host := newRecOverlayHost(layer)

	tt := ui.NewTester(host.buildView(), 960, 580)
	defer tt.Close()
	tt.Advance(0)
	if unt := tt.Untracked(); len(unt) > 0 {
		t.Fatalf("live recording overlay has untracked signal reads: %v", unt)
	}
}
