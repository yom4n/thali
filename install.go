package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"thali/internal/keep"
)

const (
	folder  = "/opt/thali"
	program = folder + "/thali"
	unit    = "/etc/systemd/system/thali.service"
	rules   = "/etc/thali.json"
	secrets = "/etc/thali-ai.env" // optional: an AI key, instead of entering it in Settings. systemd hands it to the service
	diary   = "/var/lib/private/thali"
	home    = "https://github.com/yom4n/thali" // where new versions are
)

// It runs as a user of its own that owns nothing, and sees neither the home folders nor the data of other programs.
const service = `[Unit]
Description=Thali: food diary
After=network-online.target tailscaled.service
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
ExecStart=` + program + ` serve
DynamicUser=yes
StateDirectory=thali
StateDirectoryMode=0700
EnvironmentFile=-` + secrets + `
Restart=always
RestartSec=5
TimeoutStopSec=15
MemoryMax=250M
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
CapabilityBoundingSet=
UMask=0077

[Install]
WantedBy=multi-user.target
`

func run(name string, args ...string) (string, error) {
	b, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return string(b), fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), strings.TrimSpace(string(b)))
	}
	return string(b), nil
}

// root says why this computer or this user cannot do it.
func root() error {
	if runtime.GOOS != "linux" {
		return errors.New("This needs a Linux computer. To look at Thali here: thali try")
	}
	if os.Geteuid() != 0 {
		return errors.New("Run this with sudo.")
	}
	return nil
}

// itself is how it keeps up with new versions, when that is wanted.
var itself = keep.App{Name: "thali", Title: "Thali", Program: program, Pkg: ".", Paths: []string{".", ":!docs", ":!e2e", ":!install", ":!tools", ":!README.md"}, Unit: service, Up: answers, Build: func() string { _, _, b := asks(); return b }}

func asks() (app, version, build string) {
	r, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return
	}
	defer r.Body.Close()
	var x struct{ App, Version, Build string }
	json.NewDecoder(r.Body).Decode(&x)
	return x.App, x.Version, x.Build
}

// answers waits until that version answers, or any version when none is named.
func answers(wanted string, most time.Duration) bool {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if a, _, b := asks(); a == "thali" && (wanted == "" || b == wanted) {
			return true
		}
	}
	return false
}

func up(most time.Duration) bool {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if a, v, b := asks(); a == "thali" && v == version && b == build {
			return true
		}
	}
	return false
}

// shared says what Tailscale already shows at the port: "" for nothing.
func shared() (string, error) {
	b, err := exec.Command("tailscale", "serve", "status", "--json").Output()
	if err != nil {
		return "", errors.New("Tailscale did not say what it shares.")
	}
	var s struct {
		TCP map[string]struct{ TCPForward string }
		Web map[string]struct {
			Handlers map[string]struct{ Proxy, Path, Text string }
		}
	}
	if len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &s); err != nil {
			return "", err
		}
	}
	for host, w := range s.Web {
		if strings.HasSuffix(host, ":"+https) {
			for _, h := range w.Handlers {
				return h.Proxy + h.Path + h.Text, nil
			}
		}
	}
	return s.TCP[https].TCPForward, nil
}

// wishes is what can be said to "install".
type wishes struct {
	apps   string   // a page to link to
	share  []string // other programs here that use the same Gemini key
	follow bool     // install new versions by itself
}

func wish(args []string) (w wishes, err error) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--follow":
			w.follow = true
		case args[i] == "--share" && i+1 < len(args):
			i++
			for _, p := range strings.Split(args[i], ",") {
				if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
					return w, fmt.Errorf("%s is no number of a port, such as 8765.", p)
				}
				w.share = append(w.share, "http://127.0.0.1:"+p)
			}
		case strings.HasPrefix(args[i], "-") || w.apps != "":
			return w, fmt.Errorf("%s is not understood. See: thali", args[i])
		default:
			w.apps = args[i]
		}
	}
	return w, nil
}

// before is what was said the last time.
func before() (had config) {
	if b, err := os.ReadFile(rules); err == nil {
		json.Unmarshal(b, &had)
	}
	return
}

// page keeps the link to the owner's other apps, unless a new one is given.
func page(apps string) (string, error) {
	if apps == "" {
		return before().Apps, nil
	}
	if u, err := url.Parse(apps); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return "", fmt.Errorf("%s is no address of a page. It starts with https://", apps)
	}
	return apps, nil
}

func install(w wishes) error {
	if err := root(); err != nil {
		return err
	}
	b, err := exec.Command("tailscale", "status", "--json").Output()
	var t struct {
		BackendState string
		CertDomains  []string
		Self         struct {
			DNSName string
			UserID  json.Number
			Tags    []string
		}
		User map[string]struct{ LoginName string }
	}
	if err != nil || json.Unmarshal(b, &t) != nil || t.BackendState != "Running" {
		return errors.New("Tailscale is not connected on this computer. Run: sudo tailscale up")
	}
	c := config{Host: strings.ToLower(strings.TrimSuffix(t.Self.DNSName, ".")), Owner: t.User[t.Self.UserID.String()].LoginName}
	if c.Host == "" || c.Owner == "" || len(t.Self.Tags) > 0 {
		return errors.New("Tailscale did not say who owns this computer.")
	}
	if len(t.CertDomains) == 0 {
		return errors.New("Turn on HTTPS Certificates at https://login.tailscale.com/admin/dns, then run this again.")
	}
	there, err := shared()
	if err != nil {
		return err
	}
	mine := "http://127.0.0.1:" + port
	if there != "" && there != mine {
		return fmt.Errorf("Tailscale already shares something else at port %s (%s). Nothing was changed.", https, there)
	}
	if c.Apps, err = page(w.apps); err != nil {
		return err
	}
	if c.Share = w.share; len(c.Share) == 0 {
		c.Share = before().Share
	}

	fmt.Println("Copying the program ...")
	self, err := os.Executable()
	if err != nil {
		return err
	}
	bin, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	had := false
	if self != program {
		if _, err := os.Stat(program); err == nil {
			had = os.Rename(program, program+".old") == nil
		}
		if err := os.WriteFile(program, bin, 0o755); err != nil {
			return err
		}
		if err := os.Chmod(program, 0o755); err != nil { // whatever root's umask is
			return err
		}
	}
	j, _ := json.MarshalIndent(c, "", " ")
	for _, f := range []struct{ name, text string }{{rules, string(j) + "\n"}, {unit, service}} {
		if err := os.WriteFile(f.name, []byte(f.text), 0o644); err != nil {
			return err
		}
		if err := os.Chmod(f.name, 0o644); err != nil {
			return err
		}
	}
	fmt.Println("Starting it ...")
	for _, a := range [][]string{{"daemon-reload"}, {"enable", "thali"}, {"restart", "thali"}} {
		if _, err := run("systemctl", a...); err != nil {
			return err
		}
	}
	if !up(30 * time.Second) {
		if had && os.Rename(program+".old", program) == nil {
			run("systemctl", "restart", "thali")
			return errors.New("The new version did not start, so the one before it runs again. See: journalctl -u thali")
		}
		return errors.New("It did not start. See: journalctl -u thali")
	}
	if there == "" {
		fmt.Println("Opening it to your own devices through Tailscale ...")
		if _, err := run("timeout", "120", "tailscale", "serve", "--bg", "--https="+https, mine); err != nil {
			return err
		}
		if there, err = shared(); err != nil || there != mine {
			return errors.New("Tailscale did not accept that. Try: sudo tailscale serve --bg --https=" + https + " " + mine)
		}
	}
	if w.follow || itself.Follows() { // again when it did before: the part that has rights comes from this version too
		from := home
		if r := os.Getenv("THALI_REPO"); r != "" { // a copy of your own
			from = r
		}
		if err := itself.On(from, ""); err != nil {
			return err
		}
	}
	fmt.Printf("\nThali is on:\n\n  https://%s:%s\n\n", c.Host, https)
	return nil
}

func uninstall() error {
	if err := root(); err != nil {
		return err
	}
	if there, err := shared(); err == nil && there == "http://127.0.0.1:"+port {
		run("tailscale", "serve", "--https="+https, "off")
	}
	itself.Off()
	run("systemctl", "disable", "--now", "thali")
	for _, f := range []string{unit, rules, secrets, program, program + ".old", folder} {
		os.Remove(f)
	}
	run("systemctl", "daemon-reload")
	fmt.Println("Thali is removed. The diary is still in " + diary + ", in case you want it back. To delete it for good: sudo rm -r " + diary)
	return nil
}
