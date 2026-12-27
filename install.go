package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"thali/internal/ai"
)

const (
	folder  = "/opt/thali"
	program = folder + "/thali"
	unit    = "/etc/systemd/system/thali.service"
	rules   = "/etc/thali.json"
	secrets = "/etc/thali-ai.env" // only root can read it; systemd hands it to the service
	diary   = "/var/lib/private/thali"
)

// It runs as a user of its own that owns nothing, and sees neither the home folders nor the data of the other apps.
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

func up(most time.Duration) bool {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if r, err := http.Get("http://127.0.0.1:" + port + "/healthz"); err == nil {
			var x struct{ App, Version, Build string }
			json.NewDecoder(r.Body).Decode(&x)
			r.Body.Close()
			if x.App == "thali" && x.Version == version && x.Build == build {
				return true
			}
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

// borrow finds the AI key of the planner or the job agent, in the home of whoever ran sudo, and takes it over after a yes.
func borrow() error {
	if _, err := os.Stat(secrets); err == nil {
		return nil
	}
	var k ai.Keys
	who := ""
	if u, err := user.Lookup(os.Getenv("SUDO_USER")); err == nil && u.Uid != "0" {
		for _, app := range [][2]string{{".life-agent", "planner"}, {".job-agent", "job agent"}} {
			b, err := os.ReadFile(filepath.Join(u.HomeDir, app[0], "secrets.json"))
			if err != nil || json.Unmarshal(b, &k) != nil || k.Claude == "" && k.Gemini == "" {
				continue
			}
			who = app[1]
			var s struct {
				Limits struct {
					Provider string `json:"ai_provider"`
				}
			}
			if b, err := os.ReadFile(filepath.Join(u.HomeDir, app[0], "settings.json")); err == nil && json.Unmarshal(b, &s) == nil {
				k.Provider = s.Limits.Provider
			}
			break
		}
	}
	if who != "" {
		fmt.Printf("\nThe %s on this computer has an AI key. Thali can use it too, for foods it does not know.\nOnly the message with that food in it is sent, nothing else from the diary.\nUse it? Press Enter for yes, or type no: ", who)
		reply, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if reply = strings.ToLower(strings.TrimSpace(reply)); err != nil && reply == "" || reply != "" && reply != "y" && reply != "yes" {
			k = ai.Keys{}
		}
	}
	text := "# The AI key that Thali uses for foods it does not know.\n"
	for _, v := range [][2]string{{"THALI_CLAUDE_KEY", k.Claude}, {"THALI_GEMINI_KEY", k.Gemini}, {"THALI_PROVIDER", k.Provider}} {
		if regexp.MustCompile(`^[A-Za-z0-9_.-]{4,300}$`).MatchString(v[1]) { // nothing that could mean more than itself in this file
			text += v[0] + "=" + v[1] + "\n"
		}
	}
	return os.WriteFile(secrets, []byte(text), 0o600)
}

func install() error {
	if os.Geteuid() != 0 {
		return errors.New("Run this with sudo.")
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
	if err := borrow(); err != nil {
		return err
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
	fmt.Printf("\nThali is on:\n\n  https://%s:%s\n\n", c.Host, https)
	return nil
}

func uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("Run this with sudo.")
	}
	if there, err := shared(); err == nil && there == "http://127.0.0.1:"+port {
		run("tailscale", "serve", "--https="+https, "off")
	}
	run("systemctl", "disable", "--now", "thali")
	for _, f := range []string{unit, rules, secrets, program, program + ".old", folder} {
		os.Remove(f)
	}
	run("systemctl", "daemon-reload")
	fmt.Println("Thali is removed. The diary is still in " + diary + ", in case you want it back. To delete it for good: sudo rm -r " + diary)
	return nil
}
