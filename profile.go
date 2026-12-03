package gockup

import (
	"net"
	"net/http"
	_ "net/http/pprof"
	"runtime"
	"time"
)

// serveProfiler serves Go's profiler on addr, for what makes the window slow:
// the CPU, and the waits for the window's lock, recorded only with it on.
func serveProfiler(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	runtime.SetMutexProfileFraction(1)
	runtime.SetBlockProfileRate(int(time.Millisecond))
	go http.Serve(l, nil)
	return nil
}
