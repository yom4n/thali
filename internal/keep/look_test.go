package keep

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) string {
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	c.Dir = dir
	b, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s", args, b)
	}
	return strings.TrimSpace(string(b))
}

func write(t *testing.T, dir, name, text string) {
	os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const program = "package main\n\nvar build = \"\"\n\nfunc main() { println(\"%\" + build) }\n"

func TestFollow(t *testing.T) {
	was := address
	defer func() { address = was }()
	address = regexp.MustCompile(`.`)
	from, dir := t.TempDir(), filepath.Join(t.TempDir(), "keep")
	git(t, from, "init", "-q", "-b", "main")
	write(t, from, "go.mod", "module x\n\ngo 1.21\n")
	write(t, from, "app/main.go", strings.Replace(program, "%", "one ", 1))
	git(t, from, "add", "-A")
	git(t, from, "commit", "-qm", "one")
	out := "program"
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	said, now := []string{}, time.Now()
	cache, _ := exec.Command("go", "env", "GOCACHE").Output()
	s := Source{Dir: dir, Repo: filepath.ToSlash(from), Go: "go", Cache: strings.TrimSpace(string(cache)), Paths: []string{"app", "go.mod"}, Builds: []Build{{out, "./app", "-X 'main.build={build}'"}}, Say: func(x string) { said = append(said, x) }}
	look := func(running string, want bool) string {
		t.Helper()
		b, err := s.Look(t.Context(), running, now)
		if err != nil || (b != "") != want {
			t.Fatalf("%q %v %v", b, err, said)
		}
		return b
	}
	look("", false) // the first time it only learns what is there
	look("", false)
	write(t, from, "README.md", "x")
	git(t, from, "add", "-A")
	git(t, from, "commit", "-qm", "words")
	head := git(t, from, "log", "-1", "--date=format:%d %b %Y", "--format=%h, %cd", "--", "app", "go.mod")
	look(head, false) // nothing of the program has changed
	write(t, from, "app/main.go", strings.Replace(program, "%", "two ", 1))
	git(t, from, "commit", "-qam", "two")
	b := look(head, true)
	got, err := exec.Command(filepath.Join(dir, "new", out)).CombinedOutput()
	if err != nil || strings.TrimSpace(string(got)) != "two "+b || b != git(t, from, "log", "-1", "--date=format:%d %b %Y", "--format=%h, %cd") {
		t.Fatalf("%q %q %v", got, b, err)
	}
	look(b, false) // each version once

	write(t, from, "app/main.go", "package main\n\nfunc main() { nonsense }\n") // cannot be built: again later, and at last left out
	git(t, from, "commit", "-qam", "bad")
	for i := range 5 {
		if _, err := s.Look(t.Context(), b, now); err == nil {
			t.Fatal("built nonsense", i)
		}
		if i < 4 {
			look(b, false) // not again at once
		}
		now = now.Add(3 * time.Hour)
	}
	look(b, false)
	git(t, from, "revert", "--no-edit", "HEAD")
	b = look(b, true)

	os.Rename(from, from+"-away") // GitHub is away: said once
	look(b, false)
	look(b, false)
	os.Rename(from+"-away", from)
	look(b, false)
	if len(said) != 1 {
		t.Fatal(said)
	}
	git(t, from, "commit", "-q", "--amend", "-m", "another past") // a history that was rewritten
	write(t, from, "app/main.go", strings.Replace(program, "%", "four ", 1))
	git(t, from, "commit", "-qam", "four")
	look(b, true)
}

func TestAddress(t *testing.T) {
	for _, good := range []string{"https://github.com/yom4n/thali", "git@github.com:yom4n/x.git", "http://127.0.0.1:9000/x.git"} {
		if !Good(good) {
			t.Error(good)
		}
	}
	for _, bad := range []string{"", "--upload-pack=x", "ext::sh -c x", "http://example.com/x", "git@evil.example:x/y", "https://x/y z", "/etc", "https://a/b;c", "file:///etc"} {
		if Good(bad) {
			t.Error(bad)
		}
	}
}
