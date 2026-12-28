// Command hoursettle runs the Hoursettle server.
//
// "hoursettle demo" fills an empty database with sample data first. With the
// address of a test mail server, as in "hoursettle demo mail:1025", it sends
// email there.
// "hoursettle unlock <email>" lets a locked-out admin back in.
// "hoursettle signout" signs everyone out and cancels every link, for after a
// backup is restored.
// "hoursettle healthcheck" asks a running server whether it is well.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // so TZ works where the system has no zone files

	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/demo"
	"github.com/morganzwest/hoursettle/internal/fakestripe"
	"github.com/morganzwest/hoursettle/internal/httpapi"
	"github.com/morganzwest/hoursettle/migrations"
	"github.com/morganzwest/hoursettle/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listen := cmp.Or(os.Getenv("HOURSETTLE_ADDR"), "localhost:8080")
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		return checkHealth(ctx, listen)
	}
	proxy, err := strconv.ParseBool(cmp.Or(os.Getenv("HOURSETTLE_PROXY"), "false"))
	if err != nil {
		return errors.New("set HOURSETTLE_PROXY to true or false")
	}

	url := os.Getenv("HOURSETTLE_DATABASE_URL")
	if url == "" {
		return errors.New("set HOURSETTLE_DATABASE_URL to a Postgres address")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := waitFor(ctx, pool); err != nil {
		return fmt.Errorf("connect to the database: %w", err)
	}
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	if err := migrations.Up(ctx, db); err != nil {
		return fmt.Errorf("update the database: %w", err)
	}

	address := cmp.Or(os.Getenv("HOURSETTLE_URL"), app.DefaultURL)
	email, err := onOff("HOURSETTLE_EMAIL", "on")
	if err != nil {
		return err
	}
	connections, err := onOff("HOURSETTLE_CONNECTIONS", "on")
	if err != nil {
		return err
	}
	standIn := os.Getenv("HOURSETTLE_ACCOUNTING_URL") // see internal/bookstest/standin
	if standIn != "" {
		// Secrets and invoices would go to it.
		if u, err := neturl.Parse(standIn); err != nil || u.Hostname() != "localhost" {
			return errors.New("HOURSETTLE_ACCOUNTING_URL is for trying a pretend Xero or QuickBooks on this computer, so it must start with http://localhost")
		}
		log.Warn("accounting goes to a pretend service, not to Xero or QuickBooks", "address", standIn)
	}
	options := app.Options{
		URL: address, SecretKey: os.Getenv("HOURSETTLE_SECRET_KEY"), EmailOff: !email, ConnectionsOff: !connections, Log: log,
		BooksAt: standIn,
	}
	// The sample data never reaches the real Stripe.
	var pretend *fakestripe.Server
	if len(os.Args) > 1 && os.Args[1] == "demo" {
		pretend = fakestripe.New(time.Now)
		pretend.Site = address
		options.Stripe = pretend
	}
	hoursettle, err := app.New(pool, options)
	if err != nil {
		return fmt.Errorf("check HOURSETTLE_URL and HOURSETTLE_SECRET_KEY: %w", err)
	}
	if pretend != nil {
		pretend.Send = func(body []byte, signature string) {
			if err := hoursettle.StripeEvent(ctx, body, signature); err != nil {
				log.Warn("pretend payment not taken", "error", err)
			}
		}
	}
	switch args := os.Args[1:]; {
	case len(args) == 0:
	case len(args) <= 2 && args[0] == "demo":
		if err := demo.Load(ctx, pool, time.Now(), options, strings.Join(args[1:], "")); err != nil {
			return fmt.Errorf("load the sample data: %w", err)
		}
	case len(args) == 2 && args[0] == "unlock":
		link, err := hoursettle.Unlock(ctx, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("Passwords are on, and the passkeys and authenticator app of %s are removed.\nOpen this link to choose a new password:\n%s\n", args[1], link)
		return nil
	case len(args) == 1 && args[0] == "signout":
		if err := hoursettle.SignOutEveryone(ctx); err != nil {
			return err
		}
		fmt.Println("Everyone is signed out, and every invite and password link is cancelled.")
		return nil
	default:
		return fmt.Errorf("unknown command %q", strings.Join(args, " "))
	}

	sessions := scs.New()
	store := pgxstore.New(pool)
	defer store.StopCleanup()
	sessions.Store = store
	sessions.Lifetime = 14 * 24 * time.Hour
	sessions.Cookie.Name = "hoursettle"
	https := strings.HasPrefix(address, "https://")
	// Browsers send a secure cookie only over HTTPS.
	sessions.Cookie.Secure = https

	handler := httpapi.New(httpapi.Config{
		App: hoursettle, Sessions: sessions, Log: log, Web: web.Files, HTTPS: https, BehindProxy: proxy,
	})
	if pretend != nil {
		mux := http.NewServeMux()
		mux.Handle("/pretend-stripe/", pretend)
		mux.Handle("/", handler)
		handler = mux
	}
	server := &http.Server{
		Addr:              listen,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	// Sending email, and whatever else nobody waits for. Stopped before the
	// database is closed.
	var background sync.WaitGroup
	defer background.Wait()
	background.Go(func() { hoursettle.Run(ctx) })

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Info("listening", "addr", server.Addr)

	select {
	case err := <-failed:
		stop()
		return err
	case <-ctx.Done():
	}

	// Give requests in progress a moment to finish.
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// onOff reads a setting that is on or off.
func onOff(name, usual string) (bool, error) {
	switch cmp.Or(os.Getenv(name), usual) {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("set %s to on or off", name)
}

// checkHealth asks the server listening on this machine whether it is well.
func checkHealth(ctx context.Context, listen string) error {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("check HOURSETTLE_ADDR: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("localhost", port)+"/healthz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %s", res.Status)
	}
	return nil
}

// waitFor gives a database that is still starting up to 30 seconds.
func waitFor(ctx context.Context, pool *pgxpool.Pool) error {
	var err error
	for range 30 {
		if err = pool.Ping(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return err
}
