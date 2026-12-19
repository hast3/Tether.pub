package server

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Certificate expiry for the lock icons on the Links and Endpoints cards: a direct TLS check of host:port from this server (no NPM needed).
// Answers are cached (30 minutes; 5 for a failed check) so opening the page never hammers the network. At most 80 names per request.
// shortcut: the cache is in memory only and grows by the number of distinct host:port asked about; upgrade if Links ever holds thousands.

type certRes struct {
	Expires int64 `json:"expires,omitempty"` // unix time the certificate ends; 0 = could not be read
	at      int64
}

var (
	certMu    sync.Mutex
	certCache = map[string]certRes{}
)

func certLookup(key string) certRes {
	certMu.Lock()
	r, ok := certCache[key]
	certMu.Unlock()
	if ok && time.Now().Unix()-r.at < map[bool]int64{true: 1800, false: 300}[r.Expires != 0] {
		return r
	}
	host, port, err := net.SplitHostPort(key)
	r = certRes{at: time.Now().Unix()}
	if err == nil {
		r.Expires, _ = certExpiry(net.JoinHostPort(host, port), host)
	}
	certMu.Lock()
	certCache[key] = r
	certMu.Unlock()
	return r
}

func validCertKey(k string) bool {
	h, p, err := net.SplitHostPort(k)
	n, e := strconv.Atoi(p)
	return err == nil && e == nil && n > 0 && n < 65536 && h != "" && len(h) <= 253 && len(k) <= 270
}

func (s *Server) handleCerts(w http.ResponseWriter, r *http.Request) {
	in := struct{ Hosts []string }{r.URL.Query()["h"]}
	if len(in.Hosts) > 80 {
		http.Error(w, "bad request", 400)
		return
	}
	out, mu, wg := map[string]certRes{}, sync.Mutex{}, sync.WaitGroup{}
	for _, k := range in.Hosts {
		if !validCertKey(k) {
			continue
		}
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			res := certLookup(k)
			mu.Lock()
			out[k] = res
			mu.Unlock()
		}(k)
	}
	wg.Wait()
	writeJSON(w, 200, out)
}
