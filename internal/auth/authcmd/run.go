// Package authcmd wires the identity server and its listeners.
package authcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"go.xchunk.org/vela/internal/auth/account"
	"go.xchunk.org/vela/internal/auth/adminsock"
	"go.xchunk.org/vela/internal/auth/config"
	"go.xchunk.org/vela/internal/auth/provider"
	"go.xchunk.org/vela/internal/auth/store"
	"go.xchunk.org/vela/internal/auth/web"
)

// Main runs the requested identity server command and returns its exit code.
func Main(ctx context.Context, args []string) int {
	if err := execute(ctx, args, os.LookupEnv, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "vela-auth:", err)
		return 1
	}
	return 0
}

func execute(ctx context.Context, args []string, lookup func(string) (string, bool), stdout, stderr io.Writer) error {
	serveCommand := func(cmd *cobra.Command, _ []string) error {
		cfg, err := config.Load(cmd.Flags(), lookup)
		if err != nil {
			return err
		}
		opts := &slog.HandlerOptions{Level: cfg.LogLevel}
		var handler slog.Handler = slog.NewJSONHandler(stderr, opts)
		if cfg.LogFormat == "text" {
			handler = slog.NewTextHandler(stderr, opts)
		}
		providerOpts := &slog.HandlerOptions{Level: cfg.LogLevel, ReplaceAttr: safeProviderLogAttr}
		var providerHandler slog.Handler = slog.NewJSONHandler(stderr, providerOpts)
		if cfg.LogFormat == "text" {
			providerHandler = slog.NewTextHandler(stderr, providerOpts)
		}
		priorLogger := slog.Default()
		slog.SetDefault(slog.New(providerHandler))
		defer slog.SetDefault(priorLogger)
		return serve(cmd.Context(), cfg, slog.New(handler), time.Now)
	}
	root := &cobra.Command{
		Use: "vela-auth", SilenceUsage: true, SilenceErrors: true,
		Args: cobra.NoArgs, RunE: serveCommand,
	}
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	config.RegisterFlags(root.PersistentFlags())
	root.AddCommand(&cobra.Command{Use: "serve", Args: cobra.NoArgs, RunE: serveCommand})
	var out string
	backup := &cobra.Command{
		Use: "backup", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(out) == "" {
				return errors.New("--out is required")
			}
			cfg, err := config.Load(cmd.Flags(), lookup)
			if err != nil {
				return err
			}
			return store.Backup(cmd.Context(), cfg.DB, out)
		},
	}
	backup.Flags().StringVar(&out, "out", "", "new backup file")
	root.AddCommand(backup)
	root.AddCommand(&cobra.Command{
		Use: "healthcheck", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(cmd.Flags(), lookup)
			if err != nil {
				return err
			}
			return healthcheck(cmd.Context(), cfg.Listen)
		},
	})
	root.AddCommand(&cobra.Command{
		Use: "version", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			version := "dev"
			if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
				version = info.Main.Version
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "vela-auth %s\n", version)
			return err
		},
	})
	return root.ExecuteContext(ctx)
}

// Provider error attributes can embed redirect URLs and request details.
func safeProviderLogAttr(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 0 {
		switch attr.Key {
		case slog.TimeKey, slog.LevelKey, slog.MessageKey:
			return attr
		}
	}
	return slog.Attr{}
}

func serve(ctx context.Context, cfg *config.Config, logger *slog.Logger, now func() time.Time) error {
	db, err := store.Open(ctx, cfg.DB)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := db.Cleanup(ctx, now(), cfg.SessionIdle); err != nil {
		return err
	}
	protocol, err := provider.New(ctx, provider.Options{
		Issuer: cfg.Issuer, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, RedirectURI: cfg.RedirectURI,
		Insecure: cfg.Insecure, Idle: cfg.SessionIdle, Logger: logger,
	}, db, now)
	if err != nil {
		return err
	}
	httpListener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	defer func() { _ = httpListener.Close() }()
	adminListener, err := adminsock.ListenAdmin(cfg.Socket)
	if err != nil {
		return err
	}
	defer func() { _ = adminListener.Close() }()

	accounts := account.NewWithSessionLimits(db, now, cfg.SessionIdle, cfg.SessionMax)
	handler, err := web.New(web.Options{Issuer: cfg.Issuer, ClientURL: cfg.ClientURL, SiteTitle: cfg.SiteTitle,
		Insecure: cfg.Insecure, TrustedProxies: cfg.TrustedProxies, Protocol: protocol.Serve, DirectoryClient: protocol.AuthorizeDirectoryClient}, accounts,
		account.NewAuthRequests(db, now, cfg.SessionIdle), logger, db.Ping)
	if err != nil {
		return err
	}
	publicServer := newServer(handler)
	adminServer := newServer(adminsock.Handler(accounts, cfg.Issuer))
	done := make(chan error, 2)
	go func() { done <- publicServer.Serve(httpListener) }()
	go func() { done <- adminServer.Serve(adminListener) }()

	cleanupContext, stopCleanup := context.WithCancel(ctx)
	cleaned := make(chan struct{})
	go func() {
		defer close(cleaned)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		keyTicker := time.NewTicker(24 * time.Hour)
		defer keyTicker.Stop()
		for {
			select {
			case <-cleanupContext.Done():
				return
			case <-keyTicker.C:
				if err := protocol.MaintainKeys(cleanupContext); err != nil && cleanupContext.Err() == nil {
					logger.Error("identity key maintenance failed")
				}
			case <-ticker.C:
				if err := db.Cleanup(cleanupContext, now(), cfg.SessionIdle); err != nil && cleanupContext.Err() == nil {
					logger.Error("identity cleanup failed")
				}
			}
		}
	}()
	defer func() {
		stopCleanup()
		<-cleaned
	}()

	var serveErr error
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = fmt.Errorf("serve identity requests: %w", err)
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return errors.Join(serveErr, publicServer.Shutdown(shutdown), adminServer.Shutdown(shutdown))
}

func newServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second,
	}
}

func healthcheck(ctx context.Context, listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	loopback := "127.0.0.1"
	if ip := net.ParseIP(host); ip != nil {
		switch {
		case ip.IsLoopback():
			loopback = ip.String()
		case ip.To4() == nil:
			loopback = "::1"
		}
	}
	target := "http://" + net.JoinHostPort(loopback, port) + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: HTTP %d", res.StatusCode)
	}
	return nil
}
