package keep

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// App is a program that runs as a service and follows its repository.
type App struct {
	Name    string   // of the service, and of the folder in /opt
	Title   string   // for people
	Program string   // the file of the running program
	Pkg     string   // what is built
	Paths   []string // what it is made of; empty: everything
	Unit    string   // how it is started now, to notice a version that wants something else
	Up      func(build string, most time.Duration) bool
	Build   func() string // the version that runs now
}

func (a App) unit(kind string) string { return "/etc/systemd/system/" + a.Name + "-update." + kind }
func (a App) key() string             { return "/etc/" + a.Name + "-github" }
func (a App) folder() string          { return filepath.Dir(a.Program) }
func (a App) updater() string         { return filepath.Join(a.folder(), "updater") }
func (a App) rules() string           { return filepath.Join(a.folder(), "updater.json") }
func (a App) told() string            { return filepath.Join(a.folder(), "update.json") }

type rules struct{ Repo, Go string }

// Told is what the app can show about its updates.
type Told struct {
	State string `json:"state"` // on, new, password, broken
	Build string `json:"build,omitempty"`
	At    int64  `json:"at"`
}

// Said reads it. Nothing when the app does not follow a repository.
func (a App) Said() (t Told) {
	b, _ := os.ReadFile(a.told())
	json.Unmarshal(b, &t)
	return
}

func (a App) tell(state, build string) {
	b, _ := json.Marshal(Told{state, build, time.Now().Unix()})
	if os.WriteFile(a.told()+".new", b, 0o644) == nil {
		os.Chmod(a.told()+".new", 0o644)
		os.Rename(a.told()+".new", a.told())
	}
}

const official = "go1.27.0" // of go.dev, with the sums published there
var sums = map[string]string{"amd64": "675c26c449cbb18fc24b74650de1eabbae6e16f64326fd85a283fb3b58280685", "arm64": "51798d2c42d0e1c6ed7fd9f48728b4193abac9e8aad6dbac2fe96a81f5909bda"}

var number = regexp.MustCompile(`go1\.(\d+)`)

// compiler finds a Go that can fetch newer ones by itself, or gets the official one.
func compiler() (string, error) {
	for _, p := range []string{"/usr/local/go/bin/go", "/usr/bin/go"} {
		c := exec.Command(p, "version")
		c.Env = []string{"HOME=/nonexistent", "GOTOOLCHAIN=local", "PATH=/usr/bin:/bin"}
		if b, err := c.Output(); err == nil {
			if m := number.FindSubmatch(b); m != nil {
				if n, _ := strconv.Atoi(string(m[1])); n >= 21 {
					return p, nil
				}
			}
		}
	}
	sum := sums[runtime.GOARCH]
	if sum == "" {
		return "", errors.New("Install Go from https://go.dev/dl first.")
	}
	if _, err := os.Stat("/usr/local/go"); err == nil {
		return "", errors.New("The Go in /usr/local/go is too old. Install a newer one from https://go.dev/dl")
	}
	fmt.Println("Getting Go, which builds new versions (70 MB) ...")
	r, err := (&http.Client{Timeout: 15 * time.Minute}).Get("https://go.dev/dl/" + official + ".linux-" + runtime.GOARCH + ".tar.gz")
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	f, err := os.CreateTemp("", "go-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, 400<<20)); err != nil {
		return "", err
	}
	if r.StatusCode != 200 || hex.EncodeToString(h.Sum(nil)) != sum {
		return "", errors.New("What came from go.dev is not what was expected. Nothing was installed.")
	}
	f.Seek(0, io.SeekStart)
	const part = "/usr/local/.go-new"
	os.RemoveAll(part)
	if err := unpack(f, part); err != nil {
		os.RemoveAll(part)
		return "", err
	}
	if err := os.Rename(part+"/go", "/usr/local/go"); err != nil {
		return "", err
	}
	return "/usr/local/go/bin/go", os.RemoveAll(part)
}

func unpack(from io.Reader, to string) error {
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(to) // nothing in the archive can lead out of the folder
	if err != nil {
		return err
	}
	defer root.Close()
	z, err := gzip.NewReader(from)
	if err != nil {
		return err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o755)
		case tar.TypeReg:
			if err = root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				return err
			}
			var f *os.File
			if f, err = root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode)&0o755); err == nil {
				_, err = io.Copy(f, t)
				if e := f.Close(); err == nil {
					err = e
				}
			}
		}
		if err != nil {
			return err
		}
	}
}

func run(name string, args ...string) error {
	if b, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), strings.TrimSpace(string(b)))
	}
	return nil
}

// On makes it look every minute. As root. key is a file with a key that may read the repository, or empty for a public one.
func (a App) On(repo, key string) error {
	if !Good(repo) {
		return errors.New("That is no address of a repository: " + repo)
	}
	var missing []string
	for tool, pack := range map[string]string{"git": "git", "ssh": "openssh-client"} {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, pack)
		}
	}
	if len(missing) > 0 {
		fmt.Println("Installing " + strings.Join(missing, " and ") + " ...")
		os.Setenv("DEBIAN_FRONTEND", "noninteractive")
		run("apt-get", "update", "-qq")
		if err := run("apt-get", append([]string{"-o", "DPkg::Lock::Timeout=600", "install", "-y", "-qq", "--no-install-recommends", "ca-certificates"}, missing...)...); err != nil {
			return err
		}
	}
	goes, err := compiler()
	if err != nil {
		return err
	}
	credential := ""
	if key != "" {
		b, err := os.ReadFile(key)
		if err != nil {
			return err
		}
		if err := os.WriteFile(a.key(), b, 0o600); err != nil {
			return err
		}
		os.Chmod(a.key(), 0o600)
		credential = "LoadCredential=github:" + a.key() + "\n"
	}
	self, err := os.ReadFile(a.Program)
	if err != nil {
		return err
	}
	// A copy that no update replaces: what has rights here only changes when you install by hand.
	os.Remove(a.updater())
	if err := os.WriteFile(a.updater(), self, 0o755); err != nil {
		return err
	}
	j, _ := json.Marshal(rules{repo, goes})
	service := `[Unit]
Description=Looks for a new version of ` + a.Title + ` on GitHub
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
# This part looks and builds. It is a user of its own that owns nothing.
ExecStart=` + a.updater() + ` update-look
# This part has rights: it puts the finished file in place, and puts the old one back when the new one does not start.
ExecStartPost=+` + a.updater() + ` update-place
DynamicUser=yes
StateDirectory=` + a.Name + `-update
StateDirectoryMode=0700
` + credential + `TimeoutStartSec=3600
Nice=10
IOSchedulingClass=idle
MemoryMax=3G
SyslogLevel=notice
LogLevelMax=notice
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
RestrictNamespaces=yes
RestrictSUIDSGID=yes
LockPersonality=yes
CapabilityBoundingSet=
UMask=0077
`
	timer := `[Unit]
Description=Looks for a new version of ` + a.Title + ` every minute

[Timer]
OnCalendar=minutely
AccuracySec=5s
Persistent=true

[Install]
WantedBy=timers.target
`
	for _, f := range [][2]string{{a.rules(), string(j)}, {a.unit("service"), service}, {a.unit("timer"), timer}} {
		if err := os.WriteFile(f[0], []byte(f[1]), 0o644); err != nil {
			return err
		}
		os.Chmod(f[0], 0o644)
	}
	run("systemctl", "stop", a.Name+"-update.timer")
	if err := run("systemctl", "daemon-reload"); err != nil {
		return err
	}
	fmt.Println("Looking at GitHub for the first time ...")
	if err := run("systemctl", "start", a.Name+"-update.service"); err != nil {
		b, _ := exec.Command("journalctl", "-u", a.Name+"-update.service", "-n", "8", "--no-pager", "-o", "cat").Output()
		return fmt.Errorf("It cannot follow GitHub yet. %s is installed and runs. The reason:\n%s", a.Title, b)
	}
	a.tell("on", "")
	if err := run("systemctl", "enable", "--now", a.Name+"-update.timer"); err != nil {
		return err
	}
	fmt.Println("From now on it looks at GitHub every minute, and installs new versions by itself.")
	return nil
}

// Follows says whether it looks for new versions.
func (a App) Follows() bool { _, err := os.Stat(a.unit("timer")); return err == nil }

// Off ends that. As root.
func (a App) Off() {
	run("systemctl", "disable", "--now", a.Name+"-update.timer")
	run("systemctl", "stop", a.Name+"-update.service")
	for _, f := range []string{a.unit("timer"), a.unit("service"), a.key(), a.updater(), a.rules(), a.told()} {
		os.Remove(f)
	}
	os.RemoveAll("/var/lib/private/" + a.Name + "-update")
	os.Remove("/var/lib/" + a.Name + "-update")
	run("systemctl", "daemon-reload")
}

// Look is the part without rights.
func (a App) Look() error {
	var r rules
	b, err := os.ReadFile(a.rules())
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	key := ""
	if d := os.Getenv("CREDENTIALS_DIRECTORY"); d != "" {
		key = filepath.Join(d, "github")
	}
	dir := os.Getenv("STATE_DIRECTORY")
	s := Source{Dir: dir, Repo: r.Repo, Key: key, Go: r.Go, Paths: a.Paths, Builds: []Build{{"program", a.Pkg, "-s -w -X 'main.build={build}'"}}, Say: func(t string) { fmt.Println(t) }}
	build, err := s.Look(context.Background(), a.Build(), time.Now())
	if err != nil {
		if s.load().Tried != "" { // a version that cannot be built is no reason to stop looking
			fmt.Println(err)
			return nil
		}
		return err
	}
	if build == "" {
		return nil
	}
	fmt.Println("Built " + build)
	unit, err := exec.Command(filepath.Join(dir, "new", "program"), "unit").Output()
	if err != nil { // it stops at once, so it is not even tried
		unit = []byte(broken)
	}
	if err := os.WriteFile(filepath.Join(dir, "new", "unit"), unit, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "new", "build"), []byte(build), 0o600) // last: now it is complete
}

const broken = "does not start"

func small(root *os.Root, name string) (string, error) {
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	return string(b), err
}

// Place is the part with rights. It runs nothing of the new version itself, and follows no link out of the folder where it was built.
func (a App) Place() error {
	root, err := os.OpenRoot("/var/lib/private/" + a.Name + "-update")
	if err != nil {
		return err
	}
	defer root.Close()
	build, err := small(root, "new/build")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.RemoveAll("new")
	if build = strings.TrimSpace(build); !regexp.MustCompile(`^[0-9a-f]{7,40}, \d\d [A-Z][a-z]{2} \d{4}$`).MatchString(build) {
		return errors.New("The new version has no proper name.")
	}
	unit, err := small(root, "new/unit")
	if unit == broken {
		a.tell("broken", build)
		return errors.New("Version " + build + " does not start at all, so it was left out.")
	}
	if err != nil || unit != a.Unit {
		a.tell("password", build)
		return errors.New("Version " + build + " wants to be started in another way. Install it by hand once.")
	}
	f, err := root.Open("new/program")
	if err != nil {
		return err
	}
	defer f.Close()
	if s, err := f.Stat(); err != nil || !s.Mode().IsRegular() || s.Size() > 300<<20 {
		return errors.New("The new version is no proper file.")
	}
	next, old := a.Program+".new", a.Program+".old"
	os.Remove(next)
	to, err := os.OpenFile(next, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err = io.Copy(to, f); err == nil {
		err = to.Sync()
	}
	if e := to.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(next, 0o755)
	}
	if err != nil {
		os.Remove(next)
		return err
	}
	if err := os.Rename(a.Program, old); err != nil {
		return err
	}
	if err := os.Rename(next, a.Program); err != nil {
		os.Rename(old, a.Program)
		return err
	}
	run("systemctl", "restart", a.Name)
	if a.Up(build, 40*time.Second) {
		a.tell("new", build)
		fmt.Println("Installed " + build)
		return nil
	}
	os.Rename(old, a.Program)
	a.tell("broken", build)
	run("systemctl", "restart", a.Name)
	if !a.Up("", 40*time.Second) {
		return errors.New("Version " + build + " did not start, and the one before it does not answer either.")
	}
	return errors.New("Version " + build + " did not start, so the one before it runs again.")
}
