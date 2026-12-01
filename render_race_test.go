package gockup

import (
	"sync"
	"testing"

	"github.com/lichdotdev/gockup/dsl"
)

// EGL crashed (SIGSEGV in eglInitialize) when a board snapshot and another
// render made their GPU contexts at the same time.
func TestRendersAtTheSameTimeDoNotCrash(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=120 height=200 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := NewSession(NewRegistry()).render(f.Screens[0], 1); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// a snapshot at scale 0 (a context with no PxPerDp) made the GPU panic on an
// empty framebuffer
func TestRenderOfNothingIsAnError(t *testing.T) {
	f, err := dsl.Parse(`screen "A" width=120 height=200 { Spacer }`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSession(NewRegistry()).render(f.Screens[0], 0); err == nil {
		t.Error("a render at scale 0 gave an image")
	}
}
