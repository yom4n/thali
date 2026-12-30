// Thali is a food diary: text what you ate, the way you would text a friend, and it knows the calories, macros, vitamins and minerals.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"thali/internal/ai"
	"thali/internal/food"
	"thali/internal/label"
	"thali/internal/store"
	"thali/internal/web"
)

const (
	version = "1.3.0"
	port    = "8769"
	https   = "8445"
)

var build = "" // the commit, set when it is built

type config struct {
	Host  string   `json:"host"`            // this computer on Tailscale
	Owner string   `json:"owner"`           // the only account that may open it
	Apps  string   `json:"apps,omitempty"`  // a page to link to from Settings
	Share []string `json:"share,omitempty"` // other programs on this computer that use the same Gemini key and count it in the same way
}

func serve(c config, dir, at string, local bool, k ai.Keys) error {
	st, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer st.Close()
	table := food.New()
	if err := st.Teach(table); err != nil {
		return err
	}
	s := &web.Server{Host: c.Host, Port: https, Owner: c.Owner, Local: local, Version: version, Build: build, Store: st, Table: table, Default: k, Apps: c.Apps, Told: func() any { return itself.Said() }, Brain: ai.New(ai.Keys{}), Labels: label.New()}
	s.Brain.Use(s.Keys())
	if s.Usage, err = st.Usage(); err != nil {
		return err
	}
	s.Usage.App, s.Usage.Tint, s.Usage.Models, s.Usage.Others = "Thali", 3, ai.GeminiModels, c.Share
	s.Usage.Key = func() string { return s.Keys().Gemini }
	s.Brain.Book = s.Usage
	if local {
		s.Usage.Others = strings.Fields(os.Getenv("THALI_SHARE"))
		s.Brain.Claude = os.Getenv("THALI_CLAUDE")
		if g := os.Getenv("THALI_GEMINI"); g != "" {
			s.Brain.Gemini = g
		}
		if l := os.Getenv("THALI_LABELS"); l == "off" {
			s.Labels = nil
		} else if l != "" {
			s.Labels.URL = l
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go s.Resume()
	go func() {
		for {
			if err := st.Backup(time.Now()); err != nil {
				log.Print("backup: ", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}()
	srv := &http.Server{Addr: at, Handler: s.Handler(), ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	go func() {
		<-ctx.Done()
		wait, done := context.WithTimeout(context.Background(), 2*time.Second)
		defer done()
		if srv.Shutdown(wait) != nil { // the phones that listen for changes never hang up by themselves
			srv.Close()
		}
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// keys takes the AI keys out of the environment, so that they are in one place less.
func keys() ai.Keys {
	take := func(name string) string { v := os.Getenv(name); os.Unsetenv(name); return v }
	return ai.Keys{Claude: take("THALI_CLAUDE_KEY"), Gemini: take("THALI_GEMINI_KEY"), Provider: take("THALI_PROVIDER")}
}

func main() {
	log.SetFlags(0)
	var err error
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		var c config
		b, e := os.ReadFile(rules)
		if err = e; err == nil {
			if err = json.Unmarshal(b, &c); err == nil {
				err = serve(c, os.Getenv("STATE_DIRECTORY"), "127.0.0.1:"+port, false, keys())
			}
		}
	case "try":
		dir := os.Getenv("THALI_HOME")
		if dir == "" {
			dir = filepath.Join(os.TempDir(), "thali-try")
		}
		at := os.Getenv("THALI_AT")
		if at == "" {
			at = "127.0.0.1:18769"
		}
		fmt.Println("http://" + at + "/   its diary is in " + dir)
		err = serve(config{}, dir, at, true, keys())
	case "install":
		var w wishes
		if w, err = wish(os.Args[2:]); err == nil {
			err = install(w)
		}
	case "unit": // how it wants to be started
		fmt.Print(service)
	case "update-look":
		err = itself.Look()
	case "update-place":
		err = itself.Place()
	case "follow":
		if len(os.Args) == 3 && os.Args[2] == "off" {
			if err = root(); err == nil {
				itself.Off()
				fmt.Println("It installs nothing by itself any more.")
			}
		} else {
			fmt.Println("thali follow off     install no more new versions by itself (with sudo)")
		}
	case "uninstall":
		err = uninstall()
	case "version":
		fmt.Println(version, build)
	default:
		fmt.Println("thali install     set it up on this Linux computer, or bring it up to date (with sudo)\n                    https://...        also link to that page from Settings\n                    --follow           and install new versions from GitHub by itself, every minute\n                    --share 8765,8766  other programs here that use the same Gemini key\nthali follow off  install no more new versions by itself (with sudo)\nthali uninstall   remove it, but keep the diary (with sudo)\nthali try         look at it on this computer, with a diary of its own")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
