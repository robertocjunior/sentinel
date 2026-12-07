package main

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/ssh"
	"github.com/charmbracelet/wish"
	"github.com/charmbracelet/wish/activeterm"
	"github.com/charmbracelet/wish/bubbletea"
	"github.com/charmbracelet/wish/logging"
	"github.com/robertocjunior/sentinel/internal/app"
	"github.com/robertocjunior/sentinel/internal/config"
	"github.com/robertocjunior/sentinel/internal/crypto"
	"github.com/robertocjunior/sentinel/internal/i18n"
	"github.com/robertocjunior/sentinel/internal/store"
	"github.com/robertocjunior/sentinel/internal/winrm"
)

func main() {
	cfg := config.Load()
	if err := i18n.Init(cfg.Lang); err != nil {
		log.Fatalf("i18n init failed: %v", err)
	}

	masterKey, err := crypto.LoadOrCreateKey(cfg.MasterKey, cfg.MasterKeyPath())
	if err != nil {
		log.Fatalf("master key init failed: %v", err)
	}
	box, err := crypto.NewBox(masterKey)
	if err != nil {
		log.Fatalf("crypto init failed: %v", err)
	}

	st, err := store.Open(cfg.DBPath(), box)
	if err != nil {
		log.Fatalf("store open failed: %v", err)
	}
	defer st.Close()

	winrmClient := winrm.NewClient()

	srv, err := wish.NewServer(
		wish.WithAddress(net.JoinHostPort(cfg.SSHHost, cfg.SSHPort)),
		wish.WithHostKeyPath(cfg.HostKeyPath()),
		wish.WithIdleTimeout(time.Duration(cfg.IdleMinutes)*time.Minute),
		wish.WithMiddleware(
			bubbletea.Middleware(func(s ssh.Session) (tea.Model, []tea.ProgramOption) {
				renderer := bubbletea.MakeRenderer(s)
				m := app.New(st, winrmClient, renderer, s.User())
				go func() {
					<-s.Context().Done()
					m.Close()
				}()
				return m, []tea.ProgramOption{
					tea.WithAltScreen(),
					tea.WithMouseCellMotion(),
				}
			}),
			activeterm.Middleware(),
			logging.Middleware(),
		),
	)
	if err != nil {
		log.Fatalf("ssh server init failed: %v", err)
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	log.Printf("sentinel listening on %s:%s (data: %s, lang: %s)", cfg.SSHHost, cfg.SSHPort, cfg.DataDir, i18n.Lang())
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
			log.Fatalf("ssh server failed: %v", err)
		}
	}()

	<-done
	log.Println("shutting down sentinel...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		log.Fatalf("shutdown failed: %v", err)
	}
}
