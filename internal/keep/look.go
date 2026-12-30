// Package keep lets a program follow its own repository: it looks for a new version, builds it, and puts it in the place of the running one.
//
// Looking and building need no rights at all. Only putting it in place does, and that part never runs anything of the new version itself.
package keep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// GitHub's own key, as published at https://api.github.com/meta
const hosts = "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n"

// Source is a repository that is followed.
type Source struct {
	Dir    string   // a folder of its own
	Repo   string   // where to look
	Key    string   // file with a key that may read it; empty for a public one
	Go     string   // the go command
	Paths  []string // what the program is made of, as git writes it. A change anywhere else is no new version. Empty: everything
	Builds []Build
	Cache  string            // what was built before; empty: in its own folder
	Quiet  func(c *exec.Cmd) // how to start a program without a window; may be nil
	Say    func(string)
}

// Build is one program that is made of it. {build} in Flags becomes the name of the version.
type Build struct{ Out, Pkg, Flags string }

type state struct {
	Tried  string // each version is tried once
	Failed string // but one that could not be built is tried again, later and later
	Times  int
	Wait   int64
	Away   bool
}

var address = regexp.MustCompile(`^(https://[A-Za-z0-9./_-]+|git@github\.com:[A-Za-z0-9._-]+/[A-Za-z0-9._-]+|http://127\.0\.0\.1:\d+/[A-Za-z0-9./_-]+)$`)

// Good says whether something can be the address of a repository.
func Good(repo string) bool { return address.MatchString(repo) }

func (s Source) run(ctx context.Context, most time.Duration, dir, name string, args ...string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, most)
	defer stop()
	c := exec.CommandContext(ctx, name, args...)
	if s.Quiet != nil {
		s.Quiet(c)
	}
	c.Dir, c.WaitDelay = dir, 5*time.Second
	slash, cache := filepath.ToSlash, s.Cache
	if cache == "" {
		cache = filepath.Join(s.Dir, "cache")
	}
	ssh := "ssh -o BatchMode=yes -o ConnectTimeout=15 -o StrictHostKeyChecking=yes -o UserKnownHostsFile=\"" + slash(filepath.Join(s.Dir, "hosts")) + "\""
	if s.Key != "" {
		ssh += " -o IdentitiesOnly=yes -i \"" + slash(s.Key) + "\""
	}
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_SSH_COMMAND="+ssh,
		"CGO_ENABLED=0", "GOFLAGS=-mod=readonly", "GOTOOLCHAIN=auto", "GOWORK=off", "GOENV=off", "GOPATH="+filepath.Join(s.Dir, "go"), "GOCACHE="+cache)
	if runtime.GOOS != "windows" {
		c.Env = append(c.Env, "HOME="+s.Dir)
	}
	var out, wrong bytes.Buffer
	c.Stdout, c.Stderr = &out, &wrong
	err := c.Run()
	if err != nil {
		text := strings.TrimSpace(wrong.String())
		if len(text) > 1500 {
			text = text[len(text)-1500:]
		}
		err = fmt.Errorf("%s: %s", err, text)
	}
	return strings.TrimSpace(out.String()), err
}

func (s Source) git(ctx context.Context, args ...string) (string, error) {
	return s.run(ctx, 3*time.Minute, filepath.Join(s.Dir, "source"), "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.autocrlf=false"}, args...)...)
}

func (s Source) load() (x state) {
	b, _ := os.ReadFile(filepath.Join(s.Dir, "state.json"))
	json.Unmarshal(b, &x)
	return
}

func (s Source) keep(x state) {
	b, _ := json.Marshal(x)
	f := filepath.Join(s.Dir, "state.json")
	if os.WriteFile(f+".new", b, 0o600) == nil {
		os.Rename(f+".new", f)
	}
}

// Look asks whether there is a new version, and builds it into the folder "new". It gives the name of that version, or nothing.
// The first time it only learns what is there: what was installed by hand stays until the next change.
func (s Source) Look(ctx context.Context, running string, now time.Time) (string, error) {
	if !Good(s.Repo) {
		return "", errors.New("That is no address of a repository: " + s.Repo)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "hosts"), []byte(hosts), 0o600); err != nil {
		return "", err
	}
	x, tree := s.load(), filepath.Join(s.Dir, "source")
	if from, err := s.git(ctx, "remote", "get-url", "origin"); err != nil || from != s.Repo { // never looked, stopped halfway, or it moved
		os.RemoveAll(tree)
		if _, err := s.run(ctx, 10*time.Minute, s.Dir, "git", "-c", "core.autocrlf=false", "clone", "-q", "--branch", "main", "--single-branch", s.Repo, tree); err != nil {
			os.RemoveAll(tree)
			return "", fmt.Errorf("The repository could not be read. %w", err)
		}
		head, err := s.git(ctx, "rev-parse", "HEAD")
		if err != nil {
			return "", err
		}
		s.keep(state{Tried: head})
		return "", nil
	}
	if _, err := s.git(ctx, "fetch", "-q", "origin", "main"); err != nil {
		if !x.Away {
			s.Say("GitHub cannot be reached. It is tried again every minute.")
			x.Away = true
			s.keep(x)
		}
		return "", nil
	}
	if x.Away {
		x.Away = false
		s.keep(x)
	}
	head, err := s.git(ctx, "rev-parse", "FETCH_HEAD")
	if err != nil || head == x.Tried || head == x.Failed && now.Unix() < x.Wait {
		return "", err
	}
	if _, err := s.git(ctx, "reset", "-q", "--hard", head); err != nil {
		return "", err
	}
	if _, err := s.git(ctx, "clean", "-q", "-dfx"); err != nil {
		return "", err
	}
	args := append([]string{"log", "-1", "--date=format:%d %b %Y", "--format=%h, %cd", "--"}, s.Paths...)
	build, err := s.git(ctx, args...)
	if err != nil {
		return "", err
	}
	if build == "" || build == running { // the change was somewhere else
		s.keep(state{Tried: head})
		return "", nil
	}
	if err := s.make(ctx, tree, build); err != nil {
		if head != x.Failed {
			x = state{Tried: x.Tried, Failed: head}
		}
		x.Times++
		x.Wait = now.Add(time.Duration(x.Times*x.Times) * 5 * time.Minute).Unix()
		if x.Times >= 5 {
			x = state{Tried: head}
			s.keep(x)
			return "", fmt.Errorf("Version %s cannot be built, and is left out. %w", build, err)
		}
		s.keep(x)
		return "", fmt.Errorf("Version %s could not be built. It is tried again. %w", build, err)
	}
	s.keep(state{Tried: head})
	return build, nil
}

func (s Source) make(ctx context.Context, tree, build string) error {
	to := filepath.Join(s.Dir, "new")
	os.RemoveAll(to)
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, b := range s.Builds {
		if _, err := s.run(ctx, 20*time.Minute, tree, s.Go, "build", "-p", "2", "-trimpath", "-ldflags", strings.ReplaceAll(b.Flags, "{build}", build), "-o", filepath.Join(to, b.Out), b.Pkg); err != nil {
			os.RemoveAll(to)
			return err
		}
	}
	return nil
}
