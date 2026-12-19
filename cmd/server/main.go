package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/hast3/tether/internal/server"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := flag.String("addr", ":"+port, "listen address")
	data := flag.String("data", "data", "data directory (SQLite lives here)")
	cert := flag.String("tls-cert", "", "TLS certificate (omit to serve plain HTTP, e.g. behind a reverse proxy)")
	key := flag.String("tls-key", "", "TLS key")
	reset := flag.Bool("reset-admin-password", false, "set a new random admin password, print it and exit (MFA is kept)")
	resetMFA := flag.Bool("reset-admin-mfa", false, "clear the admin's two-step sign-in and recovery codes so the next sign-in sets it up again (password is kept), then exit")
	viewer := flag.Bool("setup-viewer", false, "create or reset the read-only 'viewer' login, print its password and MFA secret, and exit")
	flag.Parse()

	if err := os.MkdirAll(*data, 0o700); err != nil {
		log.Fatal(err)
	}
	s, err := server.New(filepath.Join(*data, "tether.db"), *cert != "")
	if err != nil {
		log.Fatal(err)
	}
	if *reset {
		pw, err := s.ResetAdminPassword()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("admin password:", pw)
		return
	}
	if *resetMFA {
		if err := s.ResetAdminMFA(); err != nil {
			log.Fatal(err)
		}
		fmt.Println("admin two-step sign-in cleared. Sign in with your password; you will set it up again.")
		return
	}
	if *viewer {
		pw, secret, err := s.SetupViewer()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("viewer password:", pw)
		fmt.Println("viewer mfa secret:", secret)
		return
	}
	s.Start()
	srv := &http.Server{Addr: *addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("Tether listening on %s", *addr)
	if *cert != "" {
		log.Fatal(srv.ListenAndServeTLS(*cert, *key))
	}
	log.Fatal(srv.ListenAndServe())
}
