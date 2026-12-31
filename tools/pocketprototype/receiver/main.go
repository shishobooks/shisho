// Command receiver acknowledges synthetic A4 visits on a private test LAN.
// It has no access to Shisho or the user's books.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"sync"
	"time"
)

var probe = regexp.MustCompile("^/probe/([0-9a-f]{8})/37$")

type receiver struct {
	mu        sync.Mutex
	seen      map[string]bool
	dropFirst bool
}

func newReceiver(drop bool) *receiver {
	return &receiver{seen: make(map[string]bool), dropFirst: drop}
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	match := probe.FindStringSubmatch(req.URL.Path)
	if req.Method != http.MethodPost || match == nil || req.ContentLength != 0 {
		http.NotFound(w, req)
		return
	}
	id := match[1]
	r.mu.Lock()
	defer r.mu.Unlock()
	duplicate := r.seen[id]
	if !duplicate && len(r.seen) >= 1024 {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	r.seen[id] = true
	log.Printf("trial=%s seconds=37 duplicate=%t unique=%d", id, duplicate, len(r.seen))
	if r.dropFirst {
		r.dropFirst = false
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func main() {
	ip := flag.String("ip", "", "Private IPv4 address of this computer on the isolated test network")
	drop := flag.Bool("drop-first", false, "Record the first visit but respond with 503")
	flag.Parse()
	addr, err := netip.ParseAddr(*ip)
	if err != nil || !addr.Is4() || !addr.IsPrivate() {
		log.Fatal("Use --ip with this computer's private LAN IPv4 address")
	}
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", net.JoinHostPort(*ip, "0"))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("A4 serial command: target %s %d", *ip, listener.Addr().(*net.TCPAddr).Port)
	srv := &http.Server{Handler: newReceiver(*drop), ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 4096}
	log.Fatal(srv.Serve(listener))
}
