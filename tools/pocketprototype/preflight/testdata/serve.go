// Private HTTPS origin inside the network-isolated test container.
package main

import (
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

func main() {
	payload, err := os.ReadFile("/lab/release.bin")
	if err != nil {
		log.Fatal(err)
	}
	fault, err := os.ReadFile("/lab/fault")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /update", func(w http.ResponseWriter, _ *http.Request) {
		if string(fault) == "redirect" {
			w.Header().Set("Location", "https://10.0.2.2:8443/other")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		body := payload
		if string(fault) == "truncated" {
			body = body[:len(body)/2]
		}
		_, _ = w.Write(body)
	})
	server := http.Server{Addr: "127.0.0.1:8443", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServeTLS("/lab/tls.pem", "/lab/key.pem"))
}
