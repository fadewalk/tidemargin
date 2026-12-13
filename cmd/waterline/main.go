// Command waterline serves the Waterline API and (optionally) the embedded
// web UI.
//
//	waterline -addr :8787
//	waterline -addr :8787 -web ./web/dist   # dev mode, serve from disk
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"waterline/internal/api"
	"waterline/internal/config"
	"waterline/internal/connector"
	"waterline/internal/demo"
	"waterline/internal/live"
	"waterline/internal/model"
	"waterline/web"
)

func main() {
	addr := flag.String("addr", ":8787", "listen address")
	webDir := flag.String("web", "", "serve web UI from this directory instead of the embedded build")
	configPath := flag.String("config", os.Getenv("WATERLINE_CONFIG"), "path to capacity.yaml; when set, resources and sources come from the file")
	promURL := flag.String("prometheus", os.Getenv("WATERLINE_PROMETHEUS"), "Prometheus/VictoriaMetrics base URL; ignored when -config is set")
	promUser := flag.String("prometheus-user", os.Getenv("WATERLINE_PROMETHEUS_USER"), "optional basic-auth username (prefer env)")
	promPass := flag.String("prometheus-password", os.Getenv("WATERLINE_PROMETHEUS_PASSWORD"), "optional basic-auth password (prefer env)")
	refresh := flag.Duration("refresh", 30*time.Second, "live source cache TTL")
	flag.Parse()

	var provider model.Provider = demo.Provider{}
	switch {
	case *configPath != "":
		cfg, err := config.Load(*configPath)
		if err != nil {
			log.Fatalf("load capacity config: %v", err)
		}
		p, err := live.NewFromConfig(cfg, *refresh)
		if err != nil {
			log.Fatalf("build provider from %s: %v", *configPath, err)
		}
		provider = p
		log.Printf("capacity config: %s (%d resources, %d metric sources)", *configPath, len(cfg.Resources), len(cfg.Sources))
		if *promURL != "" {
			log.Printf("-prometheus ignored because -config is set")
		}
	case *promURL != "":
		conn := connector.NewPrometheus(connector.PrometheusConfig{
			URL: *promURL, Username: *promUser, Password: *promPass,
		})
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := conn.Health(ctx)
		cancel()
		if err != nil {
			log.Printf("prometheus unavailable at %s, falling back to demo data: %v", *promURL, err)
		} else {
			provider = live.New(conn, *refresh)
			log.Printf("metrics source: prometheus %s", *promURL)
		}
	}

	var fs http.FileSystem
	if *webDir != "" {
		fs = http.Dir(*webDir)
	} else {
		fs = http.FS(web.Dist())
	}

	mux := http.NewServeMux()
	api.New(provider).Register(mux)
	mux.Handle("/", spaHandler{fs: fs, files: http.FileServer(fs)})

	log.Printf("Waterline %s listening on %s", api.Version, *addr)
	if err := http.ListenAndServe(*addr, logRequests(mux)); err != nil {
		log.Fatal(err)
	}
}

// spaHandler serves static assets and falls back to index.html for client-side
// routes. API 404s are left alone.
type spaHandler struct {
	fs    http.FileSystem
	files http.Handler
}

func (h spaHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if f, err := h.fs.Open(name); err == nil {
		_ = f.Close()
		h.files.ServeHTTP(w, r)
		return
	}
	// Unknown path: let the SPA router handle it.
	r2 := r.Clone(r.Context())
	r2.URL.Path = "/"
	h.files.ServeHTTP(w, r2)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("WATERLINE_QUIET") == "" {
			log.Printf("%s %s", r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}
