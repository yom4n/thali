#!/usr/bin/env bash
# Rehearses that Thali keeps up with its repository: a container like a server, and a repository in it that gets new versions, good and bad. Needs out/thali.
#   bash e2e/rehearse-updates.sh [24.04|22.04]     GO_ARCHIVE=file: the Go of go.dev, when it is here already
set -uo pipefail
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
ubuntu=${1:-24.04}; box=thali-updates-${ubuntu//./}; failures=0
here=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd); cd "$here" || exit 1
root() { docker exec -i "$box" bash -c "$1"; }
win() { cygpath -w "$1" 2>/dev/null || echo "$1"; }
check() { local what=$1 out; shift; if out=$("$@" 2>&1); then printf 'PASS  %s%s\n' "$what" "${out:+  [$(tr '\n' ' ' <<<"$out" | cut -c1-140)]}"; else printf 'FAIL  %s\n%s\n' "$what" "$out"; failures=$((failures+1)); fi; }
trap 'docker rm -f -v "$box" >/dev/null 2>&1; rm -rf "$here/out/rehearse-$box"' EXIT
docker build -q --build-arg "UBUNTU=$ubuntu" -t "thali-rehearse:$ubuntu" e2e >/dev/null && docker rm -f -v "$box" >/dev/null 2>&1
docker run -d --name "$box" --hostname server --memory 3g --memory-swap 3g --pids-limit 1024 --cgroupns private --cap-add SYS_ADMIN --cap-add SYS_PTRACE \
  --security-opt seccomp=unconfined --security-opt apparmor=unconfined --tmpfs /run --tmpfs /run/lock "thali-rehearse:$ubuntu" >/dev/null || exit 1
root 'for i in $(seq 90); do s=$(systemctl is-system-running 2>/dev/null); case $s in running|degraded) exit 0 ;; esac; sleep 1; done; exit 1' || { echo "The container did not start."; exit 1; }
root 'command -v git >/dev/null && command -v curl >/dev/null || { apt-get update -qq; apt-get install -y -qq git curl openssh-client >/dev/null 2>&1; }
cat > /usr/local/bin/tailscale && chmod 755 /usr/local/bin/tailscale; echo "{\"TCP\":{},\"Web\":{}}" > /opt/ts.json' <<'STANDIN'
#!/usr/bin/env python3
import json, sys
s, a = json.load(open("/opt/ts.json")), sys.argv[1:]
if a == ["status", "--json"]: print(json.dumps({"BackendState": "Running", "Self": {"DNSName": "server.example.ts.net.", "UserID": 7}, "User": {"7": {"LoginName": "asha@example.com"}}, "CertDomains": ["x"]}))
elif a == ["serve", "status", "--json"]: print(json.dumps(s))
elif a[:3] == ["serve", "--bg", "--https=8445"]: s["TCP"]["8445"] = {"HTTPS": True}; s["Web"]["server.example.ts.net:8445"] = {"Handlers": {"/": {"Proxy": a[3]}}}; json.dump(s, open("/opt/ts.json", "w"))
STANDIN
[ -z "${GO_ARCHIVE:-}" ] || { docker cp -q "$(win "$GO_ARCHIVE")" "$box:/tmp/go.tgz"; root 'tar -xzf /tmp/go.tgz -C /usr/local && rm /tmp/go.tgz'; }
# the repository: what is here now, as one version
tmp=out/rehearse-$box; rm -rf "$tmp"; mkdir -p "$tmp"; git ls-files -z -co --exclude-standard | xargs -0 tar -cf "$tmp/tree.tar" 2>/dev/null
docker cp -q "$(win "$here/$tmp/tree.tar")" "$box:/tmp/tree.tar"; docker cp -q "$(win "$here/out/thali")" "$box:/root/thali"
root 'set -e; mkdir -p /srv/work && cd /srv/work && tar -xf /tmp/tree.tar && find . -type f -exec chmod 644 {} + && git init -q -b main && git config user.name asha && git config user.email asha@example.com && git add -A && git commit -qm one
git clone -q --bare . /srv/repo.git && git remote add origin /srv/repo.git && printf "#!/bin/sh\ncd /srv/work && git add -A && git commit -qm \"\$1\" && git push -q origin main && git -C /srv/repo.git update-server-info\n" > /usr/local/bin/publish && chmod 755 /usr/local/bin/publish && git -C /srv/repo.git update-server-info
cat > /etc/systemd/system/repo.service <<U
[Service]
ExecStart=/usr/bin/python3 -m http.server 9000 --bind 127.0.0.1 --directory /srv
[Install]
WantedBy=multi-user.target
U
systemctl enable -q --now repo; chmod 755 /root/thali'
build() { root 'curl -s http://127.0.0.1:8769/healthz' | sed 's/.*"build":"\([^"]*\)".*/\1/'; }
wait_for() { for _ in $(seq "$1"); do [ "$(build)" = "$2" ] && { echo "$2"; return 0; }; sleep 2; done; echo "still $(build)"; root 'journalctl -u thali-update -n 12 --no-pager -o cat'; return 1; }
last() { root 'cd /srv/work && git log -1 "--date=format:%d %b %Y" "--format=%h, %cd" -- . ":!docs" ":!e2e" ":!install" ":!tools" ":!README.md"'; }
said() { root 'cat /opt/thali/update.json'; }
export -f build wait_for last said root; export box
check "a bad address is refused" root '! THALI_REPO=ext::sh /root/thali install --follow && ! test -e /etc/systemd/system/thali-update.timer; /root/thali uninstall >/dev/null'
check "it installs, and follows the repository" root 'THALI_REPO=http://127.0.0.1:9000/repo.git /root/thali install --share 8765,8766 --follow | tail -5 && systemctl is-active thali-update.timer && grep -c 127.0.0.1:8766 /etc/thali.json'
first=$(build)
check "what was installed by hand stays" root "sleep 1; systemctl start thali-update && curl -s http://127.0.0.1:8769/healthz | grep -F '$first' && grep '\"on\"' /opt/thali/update.json"
root 'cd /srv/work && sed -i "s/Text what you ate./Everything in one place/" internal/web/static/index.html && publish two'; two=$(last)
check "a push arrives by itself" bash -c "wait_for 200 '$two' && root 'curl -s -H \"Host: server.example.ts.net:8445\" -H \"Tailscale-User-Login: asha@example.com\" http://127.0.0.1:8769/ | grep -o \"Everything in one place\"'"
root 'cd /srv/work && echo more >> README.md && publish words'
check "words alone are no new version" root "systemctl start thali-update && curl -s http://127.0.0.1:8769/healthz | grep -F '$two'"
root 'cd /srv/work && printf "package main\n\nimport \"os\"\n\nfunc init() {\n\tif os.Args[1] == \"serve\" {\n\t\tos.Exit(3)\n\t}\n}\n" > broken.go && publish broken'
check "one that does not start is taken back" bash -c 'for i in $(seq 200); do said | grep -q broken && break; sleep 2; done; said | grep broken && wait_for 20 "'"$two"'"'
crash=$(root 'cd /srv/work && printf "package main\n\nfunc init() { panic(\"broken\") }\n" > broken.go && publish crash >/dev/null && git log -1 --format=%h')
check "one that crashes at once is not even tried" bash -c 'for i in $(seq 200); do said | grep -q "'"$crash"'" && break; sleep 2; done; said | grep "broken.*'"$crash"'" && wait_for 5 "'"$two"'"'
root 'cd /srv/work && rm broken.go && sed -i "s/^MemoryMax=250M/MemoryMax=260M/" install.go && publish unit'
check "one that has to be started in another way waits for you" bash -c 'for i in $(seq 200); do said | grep -q password && break; sleep 2; done; said | grep password && wait_for 5 "'"$two"'"'
root 'cd /srv/work && sed -i "s/^MemoryMax=260M/MemoryMax=250M/" install.go && sed -i "s/Everything in one place/All of it/" internal/web/static/index.html && publish good'; good=$(last)
check "the next good one is installed again" wait_for 200 "$good"
check "looking has no rights" root 'printf "[Service]\nExecStart=\nExecStart=/bin/sh -c \"id -un; id -u; cat /etc/shadow; touch /opt/thali/x /etc/x; ls /home/asha\"\nExecStartPost=\n" > /run/try.conf; mkdir -p /run/systemd/system/thali-update.service.d && cp /run/try.conf /run/systemd/system/thali-update.service.d/ && systemctl daemon-reload; systemctl start thali-update; r=$(journalctl -u thali-update -n 9 --no-pager -o cat); rm -r /run/systemd/system/thali-update.service.d; systemctl daemon-reload; echo "$r" | grep -v "Permission denied\|Read-only" | head -4; test $(echo "$r" | grep -c "denied\|Read-only") -ge 3 && ! test -e /opt/thali/x'
check "it is quiet when there is nothing new" root 'n=$(journalctl -u thali-update --no-pager -o cat | wc -l); sleep 65; m=$(journalctl -u thali-update --no-pager -o cat | wc -l); echo "$n lines, then $m"; test $n = $m'
check "it can be removed" root '/opt/thali/thali uninstall && ! ls -d /opt/thali /etc/thali* /etc/systemd/system/thali* /var/lib/private/thali-update 2>/dev/null'
echo "$failures failed"; exit $failures
