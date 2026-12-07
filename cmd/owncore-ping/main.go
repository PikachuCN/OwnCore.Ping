package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	owncoreping "owncore.ping"
	"owncore.ping/internal/alert"
	"owncore.ping/internal/geo"
	"owncore.ping/internal/hub"
	"owncore.ping/internal/model"
	"owncore.ping/internal/network"
	"owncore.ping/internal/scheduler"
	"owncore.ping/internal/server"
	"owncore.ping/internal/skin"
	"owncore.ping/internal/store"
	"owncore.ping/internal/version"
)

// Version is injected at build time via -ldflags "-X main.Version=...".
var Version = version.Default

type networkProberAdapter struct {
	prober *network.Prober
}

func (a *networkProberAdapter) ProbeTarget(
	ctx context.Context,
	target model.ServerTarget,
	probeNodeID, originCountry string,
	opts scheduler.ProbeOptions,
) (model.ProbeSample, *model.TracerouteSnapshot) {
	res := a.prober.ProbeTarget(ctx, target, network.ProbeOptions{
		ProbeNodeID:   probeNodeID,
		OriginCountry: originCountry,
		Samples:       opts.SamplesPerRound,
		Timeout:       opts.Timeout,
		MaxTraceHops:  opts.MaxTraceHops,
		RunTrace:      opts.RunTrace,
	})
	return res.Sample, res.Trace
}

func (a *networkProberAdapter) RunTrace(
	ctx context.Context,
	target model.ServerTarget,
	probeNodeID, originCountry string,
	maxHops int,
	timeout time.Duration,
) *model.TracerouteSnapshot {
	snap, err := a.prober.TraceTarget(ctx, target.ID, target.Host, "", network.ProbeOptions{
		ProbeNodeID:   probeNodeID,
		OriginCountry: originCountry,
		Timeout:       timeout,
		MaxTraceHops:  maxHops,
		RunTrace:      true,
	})
	if err != nil || len(snap.Hops) == 0 {
		return nil
	}
	return &snap
}

const (
	routeEnrichmentVersionKey = "route_enrichment_v"
	routeEnrichmentVersion    = 1
)

func ensureRouteEnrichmentBaseline(st *store.Store, geoResolver *geo.Resolver) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	curVer, err := st.GetMaintenanceInt(ctx, routeEnrichmentVersionKey)
	if err != nil {
		log.Printf("check route enrichment version failed: %v", err)
		return
	}
	if curVer >= routeEnrichmentVersion {
		return
	}

	nodes, err := st.ListNodes(ctx, "all")
	if err != nil {
		log.Printf("list nodes for route enrichment baseline failed: %v", err)
		return
	}
	nodeRegionByID := make(map[string]string, len(nodes))
	for _, n := range nodes {
		region := strings.TrimSpace(n.RegionCode)
		if region == "" && geoResolver != nil && network.IsPublicIP(n.PublicIP) {
			if info := geoResolver.LookupIP(n.PublicIP); !info.IsPrivate && info.CountryCode != "" {
				region = info.CountryCode
			}
		}
		nodeRegionByID[n.ID] = region
	}

	updated, err := st.ReenrichTracerouteSnapshots(ctx, geoResolver, nodeRegionByID)
	if err != nil {
		log.Printf("route enrichment baseline v%d failed: %v", routeEnrichmentVersion, err)
		return
	}
	if err := st.SetMaintenanceInt(ctx, routeEnrichmentVersionKey, routeEnrichmentVersion); err != nil {
		log.Printf("record route enrichment version failed: %v", err)
		return
	}
	if updated > 0 {
		log.Printf("Route enrichment baseline v%d completed: re-evaluated %d traceroute snapshots", routeEnrichmentVersion, updated)
	}
}

func envOrDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func main() {
	addr := flag.String("addr", envOrDefault("OWNCORE_ADDR", ":8080"), "HTTP listen address (env: OWNCORE_ADDR)")
	dataDir := flag.String("data-dir", envOrDefault("OWNCORE_DATA_DIR", "./data"), "persistent data directory for SQLite and GeoIP (env: OWNCORE_DATA_DIR)")
	downloadsDir := flag.String("downloads-dir", envOrDefault("OWNCORE_DOWNLOADS_DIR", "./build"), "optional directory serving owncore-agent binaries at /downloads/ (env: OWNCORE_DOWNLOADS_DIR)")
	agentReleaseURL := flag.String("agent-release-url", envOrDefault("OWNCORE_AGENT_RELEASE_URL", server.DefaultAgentReleaseBaseURL), "base GitHub Releases URL for Agent one-click installer downloads (env: OWNCORE_AGENT_RELEASE_URL)")
	adminUser := flag.String("admin-user", envOrDefault("OWNCORE_ADMIN_USER", "admin"), "initial bootstrap admin username (env: OWNCORE_ADMIN_USER)")
	adminPass := flag.String("admin-pass", envOrDefault("OWNCORE_ADMIN_PASS", ""), "initial bootstrap admin password; random strong password generated if empty (env: OWNCORE_ADMIN_PASS)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("owncore-ping %s\n", Version)
		return
	}

	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[owncore-ping] ")

	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		log.Fatalf("create data directory %s failed: %v", *dataDir, err)
	}

	dbPath := filepath.Join(*dataDir, "owncore.db")
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open sqlite store %s failed: %v", dbPath, err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			log.Printf("close sqlite store error: %v", err)
		}
	}()

	bootCtx, bootCancel := context.WithTimeout(context.Background(), 15*time.Second)
	user, generatedPass, created, err := st.EnsureBootstrapAdmin(bootCtx, *adminUser, *adminPass)
	if err != nil {
		bootCancel()
		log.Fatalf("bootstrap admin user failed: %v", err)
	}
	if created {
		if generatedPass != "" {
			log.Println("============================================================")
			log.Printf("Initial admin account created (printed ONCE):")
			log.Printf("  Username: %s", user)
			log.Printf("  Password: %s", generatedPass)
			log.Printf("Please log in at /admin and change this password promptly.")
			log.Println("============================================================")
		} else {
			log.Printf("Initial admin account %q initialized from flag/environment.", user)
		}
	}

	settings, err := st.GetSettings(bootCtx)
	if err != nil {
		bootCancel()
		log.Fatalf("load system settings failed: %v", err)
	}
	bootCancel()

	geoDir := settings.GeoDir
	if strings.TrimSpace(geoDir) == "" || geoDir == "./data/geo" {
		geoDir = filepath.Join(*dataDir, "geo")
	}
	geoResolver, err := geo.NewResolver(geoDir, "", "")
	if err != nil {
		log.Fatalf("initialize geo resolver failed: %v", err)
	}
	defer func() { _ = geoResolver.Close() }()

	geoStatus := geoResolver.Status()
	log.Printf("GeoIP status: countryLoaded=%v asnLoaded=%v fallback=%v (%s)",
		geoStatus.CountryLoaded, geoStatus.ASNLoaded, geoStatus.UsingFallback, geoStatus.Message)

	ensureRouteEnrichmentBaseline(st, geoResolver)

	nodeHub := hub.New(st, geoResolver, nil)
	alertEngine := alert.NewEngine(st, nodeHub.BroadcastAlertEvent)
	nodeHub.SetAlertEngine(alertEngine)

	localCaps := network.DetectNodeCapabilities(false)
	log.Printf("Local probe capabilities: os=%s/%s icmp=%s(ok=%v) trace=%s(ok=%v)",
		localCaps.OS, localCaps.Arch, localCaps.ICMPMode, localCaps.CanICMP, localCaps.TraceMode, localCaps.CanTrace)

	prober := network.NewProber(geoResolver)
	sched := scheduler.New(st, nodeHub, &networkProberAdapter{prober: prober}, scheduler.Options{
		Geo:               geoResolver,
		ReportNotifier:    alertEngine,
		LocalCapabilities: &localCaps,
	})

	skinMgr := skin.NewManager(filepath.Join(*dataDir, "skins"), filepath.Join(*dataDir, "wallpapers"))
	log.Printf("Skin manager initialized: %d skins loaded (skins=%s)", len(skinMgr.ListSummaries()), skinMgr.SkinsDir())

	webFS, err := owncoreping.WebDistFS()
	if err != nil {
		log.Fatalf("load embedded frontend/dist failed: %v", err)
	}

	srv := server.New(server.Options{
		Store:               st,
		Hub:                 nodeHub,
		AlertEngine:         alertEngine,
		Geo:                 geoResolver,
		Scheduler:           sched,
		Skins:               skinMgr,
		WebFS:               webFS,
		DownloadsDir:        *downloadsDir,
		AgentReleaseBaseURL: *agentReleaseURL,
		Version:             Version,
	})

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	runCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	sched.Start(runCtx)

	errCh := make(chan error, 1)
	go func() {
		log.Printf("OwnCore.Ping Center v%s listening on %s (data=%s)", Version, *addr, *dataDir)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-runCtx.Done():
		log.Println("Shutdown signal received; stopping scheduler, WebSocket hub, and HTTP server...")
	case serveErr := <-errCh:
		if serveErr != nil {
			log.Fatalf("HTTP server error: %v", serveErr)
		}
	}

	sched.Stop()
	nodeHub.CloseAll()

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP server graceful shutdown error: %v", err)
	}
	log.Println("OwnCore.Ping Center stopped cleanly.")
}
