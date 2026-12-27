#!/usr/bin/env bash
# Rehearses the installation on a container that behaves like the ProBook: Ubuntu with systemd, a planner with an AI key, an older Home, and a stand-in for tailscale.
# Uses the container of the planner's rehearsals and the Home of Panes, both next to this project. OLD_HOME: an older home-page, to be brought up to date.
set -uo pipefail
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
ubuntu=${1:-24.04}; box=thali-rehearse-${ubuntu//./}; failures=0
here=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd); panes=$here/../panes
cd "$here/../life-agent" && . docker/box.sh
root() { docker exec -i "$box" bash -c "$1"; }
check() { local what=$1 out; shift; if out=$("$@" 2>&1); then printf 'PASS  %s%s\n' "$what" "${out:+  [$(tr '\n' ' ' <<<"$out" | cut -c1-140)]}"; else printf 'FAIL  %s\n%s\n' "$what" "$out"; failures=$((failures+1)); fi; }
copy() { docker cp -q "$(cygpath -w "$1" 2>/dev/null || echo "$1")" "$box:$2"; }
me="-H 'Host: probook.example.ts.net:8445' -H 'Tailscale-User-Login: asha@example.com'"
trap 'docker rm -f -v "$box" >/dev/null 2>&1' EXIT
start_box "$ubuntu" "$box" || exit 1
root 'command -v curl >/dev/null || { apt-get update -qq && apt-get install -y -qq curl >/dev/null 2>&1; }
id asha >/dev/null 2>&1 || useradd -m asha
command -v sudo >/dev/null || { apt-get update -qq && apt-get install -y -qq sudo >/dev/null 2>&1; }; echo "asha ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/asha
mkdir -p /home/asha/.life-agent && echo "{\"gemini_key\":\"gem-secret-0123456789\",\"telegram_token\":\"not-for-thali\"}" > /home/asha/.life-agent/secrets.json && echo "{\"limits\":{\"ai_provider\":\"gemini\"}}" > /home/asha/.life-agent/settings.json && chmod 700 /home/asha/.life-agent && chmod 600 /home/asha/.life-agent/* && chown -R asha /home/asha
cat > /usr/local/bin/tailscale && chmod 755 /usr/local/bin/tailscale
echo "{\"TCP\":{\"443\":{\"HTTPS\":true}},\"Web\":{\"probook.example.ts.net:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"http://127.0.0.1:8765\"}}}}}" > /opt/ts.json' <<'STANDIN'
#!/usr/bin/env python3
import json, re, sys
s, a = json.load(open("/opt/ts.json")), sys.argv[1:]
if a == ["status", "--json"]: print(json.dumps({"BackendState": "Running", "Self": {"DNSName": "probook.example.ts.net.", "UserID": 7}, "User": {"7": {"LoginName": "asha@example.com"}}, "CertDomains": ["x"]}))
elif a == ["serve", "status", "--json"]: print(json.dumps(s))
elif a[:2] == ["serve", "--bg"] and (m := re.fullmatch(r"--https=(\d+)", a[2])): s["TCP"][m[1]] = {"HTTPS": True}; s["Web"][f"probook.example.ts.net:{m[1]}"] = {"Handlers": {"/": {"Proxy": a[3]}}}; json.dump(s, open("/opt/ts.json", "w"))
elif len(a) == 3 and a[2] == "off" and (m := re.fullmatch(r"--https=(\d+)", a[1])): del s["TCP"][m[1]], s["Web"][f"probook.example.ts.net:{m[1]}"]; json.dump(s, open("/opt/ts.json", "w"))
else: sys.exit(f"unexpected call: {a}")
STANDIN
if [ -n "${OLD_HOME:-}" ]; then copy "$OLD_HOME" /root/old-home; root 'chmod 700 /root/old-home'; check "an older Home is there already" root '/root/old-home install laptop.example.ts.net | tail -1; curl -sf http://127.0.0.1:8768/healthz'; fi
# exactly what deploy.ps1 does
tar -czf "$here/out/upload-$box.tar.gz" -C "$here/out" thali -C "$panes/out" home-page; copy "$here/out/upload-$box.tar.gz" /home/asha/thali-upload.tar.gz; rm "$here/out/upload-$box.tar.gz"; root 'chown asha /home/asha/thali-upload.tar.gz'
remote=$(sed -n "s/^\$remote = '\(.*\)'$/\1/p" "$here/install/deploy.ps1"); [ -n "$remote" ] || { echo "deploy.ps1 changed"; exit 1; }
printf '%s\n' "$remote && sudo ~/.thali-upload/home-page install laptop.example.ts.net; result=\$?; rm -rf ~/.thali-upload; exit \$result" | docker exec -i "$box" bash -c 'cat > /tmp/remote.sh'
check "without sudo it changes nothing" root "mkdir /tmp/x && tar -xzf /home/asha/thali-upload.tar.gz -C /tmp/x && chmod 755 /tmp/x /tmp/x/* && ! runuser -u asha -- /tmp/x/thali install && ! test -e /opt/thali; r=\$?; rm -rf /tmp/x; exit \$r"
check "the command of the laptop installs both" root "echo | runuser -l asha -c 'bash /tmp/remote.sh' && ! ls -d /home/asha/.thali-upload /home/asha/thali-upload.tar.gz 2>/dev/null"
check "it answers, and Home shows it as on" root "curl -sf http://127.0.0.1:8769/healthz && for i in \$(seq 30); do curl -s -H 'Host: probook.example.ts.net:8444' -H 'Tailscale-User-Login: asha@example.com' http://127.0.0.1:8768/api/home | grep -o '\"id\":\"food\",\"name\":\"Food\",\"url\":\"https://probook.example.ts.net:8445\",\"up\":true' && exit 0; sleep 1; done; exit 1"
check "Tailscale shows it at 8445, and the others as before" root "python3 -c 'import json; w=json.load(open(\"/opt/ts.json\"))[\"Web\"]; print(sorted((k.split(\":\")[1], v[\"Handlers\"][\"/\"][\"Proxy\"]) for k,v in w.items())); assert w[\"probook.example.ts.net:8445\"][\"Handlers\"][\"/\"][\"Proxy\"]==\"http://127.0.0.1:8769\" and \"probook.example.ts.net:443\" in w'"
check "the owner can write down lunch" root "curl -sf $me -H 'X-Thali: 1' -d '{\"id\":\"rehearsal-1\",\"text\":\"2 roti dal\",\"now\":\"2026-12-27T14:10\"}' http://127.0.0.1:8769/api/log | grep -o '\"name\":\"Roti\"'"
check "it finds a packaged food on Open Food Facts, from inside its cage" root "curl -sf $me -H 'X-Thali: 1' -d '{\"id\":\"rehearsal-2\",\"text\":\"1 packet too yumm chips\",\"now\":\"2026-12-27T17:10\"}' http://127.0.0.1:8769/api/log >/dev/null && for i in \$(seq 15); do curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"food\":\"off-[0-9]*\"' && exit 0; sleep 1; done; exit 1"
check "nobody else gets in" root "for h in '' '-H Tailscale-User-Login:eve@example.com'; do test \$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: probook.example.ts.net:8445' \$h http://127.0.0.1:8769/api/day?d=2026-12-27) = 403 || exit 1; done"
check "it uses the AI key of the planner, which only root can read" root "curl -sf $me http://127.0.0.1:8769/api/settings | grep -o '\"who\":\"gemini\"' && stat -c '%a %U' /etc/thali-ai.env | grep -x '600 root' && ! grep -qi -e telegram -e not-for /etc/thali-ai.env"
pid='$(systemctl show -p MainPID --value thali)'
check "only on 127.0.0.1, as a user of its own" root "ss -ltnH 'sport = :8769' | awk '{print \$4}' | grep -x 127.0.0.1:8769 && ps -o user= -p $pid | grep -vx -e root -e asha"
root 'echo secret > /home/asha/notes.txt; chmod -R a+rX /home/asha'
check "it sees no home folder, and writes nowhere but in its own" root "! nsenter -t $pid -m -- cat /home/asha/notes.txt && ! nsenter -t $pid -m -- touch /etc/x /opt/x /usr/x"
check "it is small" root "awk '/VmRSS/{print int(\$2/1024) \" MB\"; exit (\$2>200000)}' /proc/$pid/status; systemctl show -p MemoryCurrent --value thali | awk '{print int(\$1/1048576) \" MB with its cache\"}'"
check "it starts with the computer, and again after a crash, with the diary" root "systemctl is-enabled thali && old=$pid && kill -9 \$old && for i in \$(seq 40); do sleep .5; curl -sf http://127.0.0.1:8769/healthz >/dev/null && test \$old != $pid && curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"name\":\"Dal\"' && exit 0; done; exit 1"
check "there is a backup from today" root "ls -la /var/lib/private/thali/backup | grep -o 'thali-20.*db'"
root 'cp /opt/thali/thali /root/again'
check "a new version keeps the diary and the key" root "chmod 700 /root/again && /root/again install </dev/null >/dev/null && curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"name\":\"Roti\"' && grep -q gem-secret /etc/thali-ai.env"
check "something else at the port is left alone" root "cp /opt/ts.json /tmp/ts; sed -i 's#127.0.0.1:8769#127.0.0.1:9999#' /opt/ts.json; ! /root/again install; r=\$?; cp /tmp/ts /opt/ts.json; exit \$r"
check "it can be removed, the diary stays, and so do the others" root "/root/again uninstall && ! test -e /opt/thali && ! test -e /etc/thali-ai.env && test -s /var/lib/private/thali/thali.db && systemctl is-active home-page && ! grep -q 8445 /opt/ts.json"
check "installed again, the diary is back" root "echo no | /root/again install >/dev/null && curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"name\":\"Roti\"'"
echo "$failures failed"; exit $failures
