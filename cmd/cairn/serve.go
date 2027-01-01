package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"cairn/internal/app"
	"cairn/internal/config"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/web"
)

func (p places) options() app.Options {
	return app.Options{Settings: p.settings, Data: p.data, Scope: p.scope, Version: version}
}

// openStore opens the data where the settings say it is.
func openStore() (*store.Store, *config.Settings, error) {
	f := folders()
	m, err := config.Open(f.settings)
	if err != nil {
		return nil, nil, err
	}
	place := filepath.Join(f.data, "cairn.db")
	if k := m.Current().Database.Key; k != "" {
		keys, err := secrets.Open(f.settings, f.scope)
		if err != nil {
			return nil, nil, err
		}
		if place, err = keys.Get(k); err != nil {
			return nil, nil, fmt.Errorf("the database address %q is not in the key store: %w", k, err)
		}
	}
	db, err := store.Open(place)
	return db, m.Current(), err
}

func signInLink() (string, error) {
	db, s, err := openStore()
	if err != nil {
		return "", err
	}
	defer db.Close()
	return newLink(db, s.Channels.Web.Listen)
}

func newLink(db *store.Store, addr string) (string, error) {
	ctx := context.Background()
	owner, err := db.Owner(ctx)
	if err != nil {
		return "", err
	}
	secret, err := db.NewSignInLink(ctx, owner.ID)
	// The part after # never leaves the browser, so it cannot end up in a log.
	return "http://" + addr + "/#sign-in=" + secret, err
}

func serve(open bool) error {
	f := folders()
	cfg, err := config.Open(f.settings)
	if err != nil {
		return fmt.Errorf("the settings file has a mistake:\n%w", err)
	}
	addr := cfg.Current().Channels.Web.Listen
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		if !alreadyRunning(addr) {
			return fmt.Errorf("another program is using %s. Choose another address with channels.web.listen in %s", addr, filepath.Join(f.settings, "cairn.yaml"))
		}
		link, err := signInLink()
		if err != nil {
			return err
		}
		fmt.Println("Cairn is already running.\n\n  " + link)
		if open {
			return openBrowser(link)
		}
		return nil
	}
	defer listener.Close()
	addr = listener.Addr().String()

	o := f.options()
	o.Addr, o.Trial = addr, os.Getenv("CAIRN_TRIAL") != ""
	a, err := app.Open(o)
	if err != nil {
		return err
	}
	defer a.Close()
	if err := a.Start(); err != nil {
		return err
	}
	quit, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var updated atomic.Bool
	again := make(chan struct{}, 1)
	s := &web.Server{App: a, Quit: quit, Restart: func() { updated.Store(true); again <- struct{}{} }}
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	go func() { // notice edits made with a text editor
		for {
			select {
			case <-quit.Done():
				return
			case <-time.After(3 * time.Second):
				_ = a.Config.Reload()
			}
		}
	}()

	link, err := newLink(a.Store, addr)
	if err != nil {
		return err
	}
	if !o.Trial {
		fmt.Printf("Cairn is running. Open this link to sign in (it works once, within 5 minutes):\n\n  %s\n\nPress Ctrl+C to stop.\n", link)
	}
	if open {
		if err := openBrowser(link); err != nil {
			slog.Warn("could not open the browser", "error", err)
		}
	}
	select {
	case err := <-done:
		return err
	case <-quit.Done():
	case <-again:
		stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		_ = server.Close()
	}
	if updated.Load() {
		a.Close()
		return startUpdated(filepath.Join(f.data, "cairn.db"), addr)
	}
	return nil
}
