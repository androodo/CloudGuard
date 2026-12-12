package main

import (
	"cloudguard/internal/api"
	"cloudguard/internal/core"
	"cloudguard/internal/demo"
	"cloudguard/internal/events"
	"cloudguard/internal/store"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"
)

func main() {
	port := flag.Int("port", 8787, "loopback port")
	ddb := flag.Int("ddb", 18743, "DynamoDB Local port")
	mem := flag.Bool("memory", false, "ephemeral demo")
	seed := flag.Bool("seed", false, "queue synthetic events")
	prefix := flag.String("prefix", "CloudGuardLocal", "local table prefix")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var s core.FindingStore = store.NewMemory()
	if !*mem {
		d, err := store.Local(ctx, *ddb, *prefix)
		if err != nil {
			log.Fatal(err)
		}
		s = d
	}
	e := core.New(s)
	q := events.NewLocal(ctx, events.Handler(e))
	if *seed {
		for _, a := range []string{demo.Main, demo.Other} {
			if err := demo.Seed(ctx, s, q, a); err != nil {
				log.Fatal(err)
			}
		}
	}
	go demo.Run(ctx, e, demo.Main, demo.Other)
	mux := http.NewServeMux()
	mux.Handle("/api/", api.API{Engine: e, Auth: api.LocalAuth, Queue: q})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "cloudguard-local") })
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	server := &http.Server{Addr: addr, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr && r.Host != fmt.Sprintf("localhost:%d", *port) {
			http.Error(w, "invalid host", 400)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})}
	go func() { <-ctx.Done(); _ = server.Close() }()
	log.Printf("CloudGuard synthetic console http://%s (memory=%t)", addr, *mem)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
