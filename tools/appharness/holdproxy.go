package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"sync"

	"github.com/pkg/errors"
)

// holdProxy is another address for the run's server, through which a flow
// can hold Files' downloads with nothing sent yet, as a stalled transfer
// would, so a Download stays on its way for as long as the flow needs while
// everything else answers. Taking the server offline instead leaves the app
// to notice, after which it won't start a Download at all.
type holdProxy struct {
	URL      string
	listener net.Listener

	mu sync.Mutex
	// release is closed to let the held downloads go on; nil while none
	// are held.
	release chan struct{}
}

// fileDownload matches the app's routes for a File's bytes and a Track's.
var fileDownload = regexp.MustCompile(`^/mobile/files/[0-9]+(/tracks/[0-9]+)?/download$`)

func startHoldProxy(ctx context.Context, target string) (*holdProxy, error) {
	to, err := url.Parse(target)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errors.WithStack(err)
	}
	p := &holdProxy{URL: "http://" + listener.Addr().String(), listener: listener}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(to) },
		// Each part as it comes, as the server sends it, for the event
		// stream and a download's progress.
		FlushInterval: -1,
		ErrorLog:      log.New(logOut(ctx), "appharness: hold proxy: ", 0),
	}
	go func() {
		_ = http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if fileDownload.MatchString(r.URL.Path) {
				if release := p.held(); release != nil {
					select {
					case <-release:
					case <-r.Context().Done():
						// The app stopped it, as a pause does.
						return
					}
				}
			}
			proxy.ServeHTTP(w, r)
		}))
	}()
	return p, nil
}

func (p *holdProxy) held() chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.release
}

// hold holds every File's download asked for from now on until letGo.
func (p *holdProxy) hold() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.release == nil {
		p.release = make(chan struct{})
	}
}

// letGo lets the held downloads go on, and the ones after them.
func (p *holdProxy) letGo() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.release != nil {
		close(p.release)
		p.release = nil
	}
}

func (p *holdProxy) Close() {
	p.letGo()
	_ = p.listener.Close()
}
