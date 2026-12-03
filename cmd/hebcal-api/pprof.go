package main

import (
	"net"
	"net/http"
	"net/http/pprof"
	"runtime"
	"time"
)

// startPprof serves net/http/pprof on addr, on a listener of its own so the
// profiles are never reachable through the API port. It returns once the
// address is bound, so a bad address fails startup rather than a later fetch.
//
// It also turns on the two sampled profiles Go leaves off by default: mutex
// contention (one event in 100) and blocking (events of a millisecond or
// more, which covers goroutines waiting for a download slot). Both cost
// little at those rates and are only enabled together with the listener.
func startPprof(addr string, logErr func(string)) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	runtime.SetMutexProfileFraction(100)
	runtime.SetBlockProfileRate(int(time.Millisecond))

	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		// no WriteTimeout: /profile and /trace stream for ?seconds=N
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			logErr("pprof listener: " + err.Error())
		}
	}()
	return nil
}
