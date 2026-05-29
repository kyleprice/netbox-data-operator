package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/kyleprice/netbox-data-operator/internal/config"
	"github.com/kyleprice/netbox-data-operator/internal/health"
	"github.com/kyleprice/netbox-data-operator/internal/netbox"
	"github.com/kyleprice/netbox-data-operator/internal/sync"
)

func main() {
	configPath := flag.String("config", config.DefaultConfigPath, "path to config YAML")
	once := flag.Bool("once", false, "run a single sync cycle and exit")
	kubeconfig := flag.String("kubeconfig", "", "path to kubeconfig (empty uses in-cluster config)")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Error("load config", "error", err)
		os.Exit(1)
	}

	interval, err := cfg.SyncInterval()
	if err != nil {
		log.Error("parse sync interval", "error", err)
		os.Exit(1)
	}

	k8sConfig, err := restConfig(*kubeconfig)
	if err != nil {
		log.Error("kubernetes config", "error", err)
		os.Exit(1)
	}

	k8sClient, err := kubernetes.NewForConfig(k8sConfig)
	if err != nil {
		log.Error("kubernetes client", "error", err)
		os.Exit(1)
	}

	nbClient := netbox.NewClient(cfg.NetBox.URL, cfg.NetBox.Token, cfg.NetBox.InsecureSkipTLSVerify)
	syncer := sync.New(cfg, k8sClient, nbClient, log)

	healthSrv := health.NewServer()
	httpServer := &http.Server{
		Addr:    cfg.Server.ListenAddr,
		Handler: healthSrv.Handler(),
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	go func() {
		log.Info("health server listening", "addr", cfg.Server.ListenAddr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("health server", "error", err)
			cancel()
		}
	}()

	run := func() error {
		if err := syncer.RunOnce(ctx); err != nil {
			return err
		}
		healthSrv.SetReady(true)
		return nil
	}

	if *once {
		if err := run(); err != nil {
			log.Error("sync failed", "error", err)
			os.Exit(1)
		}
		shutdown(ctx, httpServer)
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	if err := run(); err != nil {
		log.Error("initial sync failed", "error", err)
	}

	for {
		select {
		case <-ctx.Done():
			shutdown(ctx, httpServer)
			return
		case <-ticker.C:
			if err := syncer.RunOnce(ctx); err != nil {
				log.Error("sync failed", "error", err)
			}
		}
	}
}

func restConfig(kubeconfig string) (*rest.Config, error) {
	if kubeconfig != "" {
		return clientcmd.BuildConfigFromFlags("", kubeconfig)
	}
	return rest.InClusterConfig()
}

func shutdown(ctx context.Context, srv *http.Server) {
	shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
