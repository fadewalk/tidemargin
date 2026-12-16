// Command tidemargin serves the TideMargin API and (optionally) the embedded
// web UI.
//
//	tidemargin -addr :8787
//	tidemargin -addr :8787 -web ./web/dist   # dev mode, serve from disk
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/api"
	"github.com/fadewalk/tidemargin/internal/auth"
	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/live"
	"github.com/fadewalk/tidemargin/internal/store"
	"github.com/fadewalk/tidemargin/web"
)

func main() {
	addr := flag.String("addr", ":8787", "listen address")
	webDir := flag.String("web", "", "serve web UI from this directory instead of the embedded build")
	dbPath := flag.String("db", envOr("TIDEMARGIN_DB", "tidemargin.db"), "SQLite database path (use :memory: for an ephemeral test)")
	configPath := flag.String("config", os.Getenv("TIDEMARGIN_CONFIG"), "optional capacity.yaml import path; only imported into an empty database")
	promURL := flag.String("prometheus", os.Getenv("TIDEMARGIN_PROMETHEUS"), "deprecated demo URL; configure data sources in the console instead")
	_ = flag.String("prometheus-user", os.Getenv("TIDEMARGIN_PROMETHEUS_USER"), "deprecated; use usernameEnv on a managed source")
	_ = flag.String("prometheus-password", os.Getenv("TIDEMARGIN_PROMETHEUS_PASSWORD"), "deprecated; use passwordEnv on a managed source")
	refresh := flag.Duration("refresh", 0, "override the cached refresh interval; 0 uses the saved setting")
	setupToken := flag.String("setup-token", os.Getenv("TIDEMARGIN_SETUP_TOKEN"), "token required for the first-run administrator setup; empty generates one and prints it to the log")
	flag.Parse()

	st, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open SQLite store: %v", err)
	}
	defer st.Close()

	if *configPath != "" {
		if err := importConfig(st, *configPath); err != nil {
			log.Fatalf("import capacity config: %v", err)
		}
	} else if empty, err := st.Empty(context.Background()); err == nil && empty {
		// A fresh clone has capacity.example.yaml but no database. Import it so
		// the first screen is a working catalog rather than an empty shell.
		if _, statErr := os.Stat("capacity.example.yaml"); statErr == nil {
			if err := importConfig(st, "capacity.example.yaml"); err != nil {
				log.Printf("example config import skipped: %v", err)
			} else {
				log.Printf("seeded SQLite from capacity.example.yaml")
			}
		}
	}
	if *promURL != "" {
		log.Printf("-prometheus is deprecated and ignored; add a Prometheus source in /sources")
	}

	settings, err := st.GetSettings(context.Background())
	if err != nil {
		log.Fatalf("read settings: %v", err)
	}
	cacheTTL := time.Duration(settings.RefreshSeconds) * time.Second
	if *refresh > 0 {
		cacheTTL = *refresh
	}
	registry := connector.DefaultRegistry()
	provider, err := live.NewFromStore(st, registry, cacheTTL)
	if err != nil {
		log.Fatalf("build managed provider: %v", err)
	}

	var fs http.FileSystem
	if *webDir != "" {
		fs = http.Dir(*webDir)
	} else {
		fs = http.FS(web.Dist())
	}

	setupTokenValue := strings.TrimSpace(*setupToken)
	generatedSetupToken := ""
	if setupTokenValue == "" {
		if users, err := st.CountUsers(context.Background()); err == nil && users == 0 {
			token, err := auth.GenerateSetupToken()
			if err != nil {
				log.Fatalf("generate setup token: %v", err)
			}
			setupTokenValue = token
			generatedSetupToken = token
		}
	}
	authService := auth.New(st, auth.Config{LDAP: auth.LDAPConfigFromEnv(), SetupToken: setupTokenValue})
	if setup, _ := authService.SetupRequired(context.Background()); setup {
		if generatedSetupToken != "" {
			log.Printf("first run: open the web UI and create the initial administrator; setup token: %s (set TIDEMARGIN_SETUP_TOKEN or -setup-token to pin it)", generatedSetupToken)
		} else {
			log.Printf("first run: open the web UI and create the initial administrator with the configured setup token (LDAP=%v)", authService.LDAPEnabled())
		}
	}
	go cleanupSessions(authService)

	mux := http.NewServeMux()
	server := api.NewManaged(provider, st, registry)
	if runner := server.TaskRunner(); runner != nil {
		runner.SetHour(settings.SnapshotHour)
		runner.StartScheduler(context.Background(), settings.SnapshotHour)
	}
	server.StartReportScheduler(context.Background())
	server.StartInventoryScheduler(context.Background())
	server.WithAuth(authService).Register(mux)
	mux.Handle("/", spaHandler{fs: fs, files: http.FileServer(fs)})

	resourceCount := 0
	if specs, err := st.ListResourceSpecs(context.Background()); err == nil {
		resourceCount = len(specs)
	}
	log.Printf("TideMargin %s listening on %s (SQLite %s, %d resources)", api.Version, *addr, *dbPath, resourceCount)
	if err := http.ListenAndServe(*addr, logRequests(mux)); err != nil {
		log.Fatal(err)
	}
}

func cleanupSessions(svc *auth.Service) {
	ctx := context.Background()
	for {
		if err := svc.CleanupExpiredSessions(ctx); err != nil {
			log.Printf("cleanup sessions: %v", err)
		}
		time.Sleep(time.Hour)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func importConfig(st *store.Store, path string) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := st.SeedFromConfig(ctx, cfg); err != nil {
		if errors.Is(err, store.ErrNotEmpty) {
			log.Printf("database already has data; -config import skipped")
			return nil
		}
		return err
	}
	log.Printf("capacity config: %s (%d resources, %d metric sources)", path, len(cfg.Resources), len(cfg.Sources))
	return nil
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
		if os.Getenv("TIDEMARGIN_QUIET") == "" {
			log.Printf("%s %s", r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}
