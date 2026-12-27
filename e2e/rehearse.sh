#!/usr/bin/env bash
# Rehearses the installation in a container that behaves like a server: Ubuntu with systemd, another program that Tailscale already shows, and a stand-in for tailscale itself.
# Needs Docker, and the program for Linux in out/thali. bash e2e/rehearse.sh [24.04|22.04]
set -uo pipefail
export MSYS_NO_PATHCONV=1 MSYS2_ARG_CONV_EXCL='*'
ubuntu=${1:-24.04}; box=thali-rehearse-${ubuntu//./}; failures=0
here=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd); cd "$here" || exit 1
root() { docker exec -i "$box" bash -c "$1"; }
check() { local what=$1 out; shift; if out=$("$@" 2>&1); then printf 'PASS  %s%s\n' "$what" "${out:+  [$(tr '\n' ' ' <<<"$out" | cut -c1-140)]}"; else printf 'FAIL  %s\n%s\n' "$what" "$out"; failures=$((failures+1)); fi; }
copy() { docker cp -q "$(cygpath -w "$1" 2>/dev/null || echo "$1")" "$box:$2"; }
me="-H 'Host: server.example.ts.net:8445' -H 'Tailscale-User-Login: asha@example.com'"
trap 'docker rm -f -v "$box" >/dev/null 2>&1' EXIT
docker build -q --build-arg "UBUNTU=$ubuntu" -t "thali-rehearse:$ubuntu" e2e >/dev/null && docker rm -f -v "$box" >/dev/null 2>&1
docker run -d --name "$box" --hostname server --memory 1g --memory-swap 1g --pids-limit 1024 --cgroupns private --cap-add SYS_ADMIN --cap-add SYS_PTRACE \
  --security-opt seccomp=unconfined --security-opt apparmor=unconfined --tmpfs /run --tmpfs /run/lock "thali-rehearse:$ubuntu" >/dev/null || exit 1
# On a busy computer systemd takes a moment before it can even be asked.
root 'for i in $(seq 90); do s=$(systemctl is-system-running 2>/dev/null); case $s in running|degraded) exit 0 ;; esac; sleep 1; done; exit 1' || { echo "The container did not start."; exit 1; }
root 'cat > /usr/local/bin/tailscale && chmod 755 /usr/local/bin/tailscale
echo "{\"TCP\":{\"443\":{\"HTTPS\":true}},\"Web\":{\"server.example.ts.net:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"http://127.0.0.1:8765\"}}}}}" > /opt/ts.json' <<'STANDIN'
#!/usr/bin/env python3
import json, re, sys
s, a = json.load(open("/opt/ts.json")), sys.argv[1:]
if a == ["status", "--json"]: print(json.dumps({"BackendState": "Running", "Self": {"DNSName": "server.example.ts.net.", "UserID": 7}, "User": {"7": {"LoginName": "asha@example.com"}}, "CertDomains": ["x"]}))
elif a == ["serve", "status", "--json"]: print(json.dumps(s))
elif a[:2] == ["serve", "--bg"] and (m := re.fullmatch(r"--https=(\d+)", a[2])): s["TCP"][m[1]] = {"HTTPS": True}; s["Web"][f"server.example.ts.net:{m[1]}"] = {"Handlers": {"/": {"Proxy": a[3]}}}; json.dump(s, open("/opt/ts.json", "w"))
elif len(a) == 3 and a[2] == "off" and (m := re.fullmatch(r"--https=(\d+)", a[1])): del s["TCP"][m[1]], s["Web"][f"server.example.ts.net:{m[1]}"]; json.dump(s, open("/opt/ts.json", "w"))
else: sys.exit(f"unexpected call: {a}")
STANDIN
# exactly what deploy.ps1 does
tar -czf "out/upload-$box.tar.gz" -C out thali; copy "out/upload-$box.tar.gz" /home/asha/thali-upload.tar.gz; rm "out/upload-$box.tar.gz"; root 'chown asha /home/asha/thali-upload.tar.gz'
remote=$(sed -n "s/^\$remote = '\(.*\)'$/\1/p" install/deploy.ps1); [ -n "$remote" ] || { echo "deploy.ps1 changed"; exit 1; }
printf '%s\n' "$remote https://server.example.ts.net:8444/; result=\$?; rm -rf ~/.thali-upload; exit \$result" | docker exec -i "$box" bash -c 'cat > /tmp/remote.sh'
check "without sudo it changes nothing" root "mkdir /tmp/x && tar -xzf /home/asha/thali-upload.tar.gz -C /tmp/x && chmod 755 /tmp/x /tmp/x/* && ! runuser -u asha -- /tmp/x/thali install && ! test -e /opt/thali; r=\$?; rm -rf /tmp/x; exit \$r"
check "the command of deploy.ps1 installs it, and asks nothing" root "runuser -l asha -c 'bash /tmp/remote.sh' </dev/null && ! ls -d /home/asha/.thali-upload /home/asha/thali-upload.tar.gz 2>/dev/null"
check "it answers, and links to the page that was given" root "curl -sf http://127.0.0.1:8769/healthz && curl -sf $me http://127.0.0.1:8769/api/settings | grep -o '\"apps\":\"https://server.example.ts.net:8444/\"'"
check "Tailscale shows it at 8445, and the other program as before" root "python3 -c 'import json; w=json.load(open(\"/opt/ts.json\"))[\"Web\"]; print(sorted((k.split(\":\")[1], v[\"Handlers\"][\"/\"][\"Proxy\"]) for k,v in w.items())); assert w[\"server.example.ts.net:8445\"][\"Handlers\"][\"/\"][\"Proxy\"]==\"http://127.0.0.1:8769\" and \"server.example.ts.net:443\" in w'"
check "the owner can write down lunch" root "curl -sf $me -H 'X-Thali: 1' -d '{\"id\":\"rehearsal-1\",\"text\":\"2 roti dal\",\"now\":\"2026-12-27T14:10\"}' http://127.0.0.1:8769/api/log | grep -o '\"name\":\"Roti\"'"
check "it finds a packaged food on Open Food Facts, from inside its cage" root "curl -sf $me -H 'X-Thali: 1' -d '{\"id\":\"rehearsal-2\",\"text\":\"1 packet too yumm chips\",\"now\":\"2026-12-27T17:10\"}' http://127.0.0.1:8769/api/log >/dev/null && for i in \$(seq 15); do curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"food\":\"off-[0-9]*\"' && exit 0; sleep 1; done; exit 1"
check "nobody else gets in" root "for h in '' '-H Tailscale-User-Login:eve@example.com'; do test \$(curl -s -o /dev/null -w '%{http_code}' -H 'Host: server.example.ts.net:8445' \$h http://127.0.0.1:8769/api/day?d=2026-12-27) = 403 || exit 1; done"
check "without a key there is no AI, and one entered in Settings is used" root "curl -sf $me http://127.0.0.1:8769/api/settings | grep -o '\"who\":\"\"' && curl -sf $me -X PUT -H 'X-Thali: 1' -d '{\"key\":\"made-up-key-0123456789\"}' http://127.0.0.1:8769/api/ai | grep -o '\"who\":\"gemini\"' && ! curl -sf $me http://127.0.0.1:8769/api/settings | grep made-up"
pid='$(systemctl show -p MainPID --value thali)'
check "only on 127.0.0.1, as a user of its own" root "ss -ltnH 'sport = :8769' | awk '{print \$4}' | grep -x 127.0.0.1:8769 && ps -o user= -p $pid | grep -vx -e root -e asha"
root 'echo secret > /home/asha/notes.txt; chmod -R a+rX /home/asha'
check "it sees no home folder, and writes nowhere but in its own" root "! nsenter -t $pid -m -- cat /home/asha/notes.txt && ! nsenter -t $pid -m -- touch /etc/x /opt/x /usr/x"
check "it is small" root "awk '/VmRSS/{print int(\$2/1024) \" MB\"; exit (\$2>200000)}' /proc/$pid/status; systemctl show -p MemoryCurrent --value thali | awk '{print int(\$1/1048576) \" MB with its cache\"}'"
check "it starts with the computer, and again after a crash, with the diary" root "systemctl is-enabled thali && old=$pid && kill -9 \$old && for i in \$(seq 40); do sleep .5; curl -sf http://127.0.0.1:8769/healthz >/dev/null && test \$old != $pid && curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"name\":\"Dal\"' && exit 0; done; exit 1"
check "there is a backup from today" root "ls -la /var/lib/private/thali/backup | grep -o 'thali-20.*db'"
root 'cp /opt/thali/thali /root/again'
check "a new version keeps the diary, the key and the link" root "chmod 700 /root/again && /root/again install </dev/null >/dev/null && curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"name\":\"Roti\"' && curl -sf $me http://127.0.0.1:8769/api/settings | grep -o '\"who\":\"gemini\"' && grep -q 8444 /etc/thali.json"
check "a link that is none changes nothing" root "! /root/again install nonsense && grep -q 8444 /etc/thali.json"
check "something else at the port is left alone" root "cp /opt/ts.json /tmp/ts; sed -i 's#127.0.0.1:8769#127.0.0.1:9999#' /opt/ts.json; ! /root/again install; r=\$?; cp /tmp/ts /opt/ts.json; exit \$r"
check "it can be removed, the diary stays, and so does the other program" root "/root/again uninstall && ! test -e /opt/thali && test -s /var/lib/private/thali/thali.db && ! grep -q 8445 /opt/ts.json && grep -q 8765 /opt/ts.json"
root 'echo THALI_CLAUDE_KEY=made-up-key-9876543210 > /etc/thali-ai.env; chmod 600 /etc/thali-ai.env'
check "installed again, the diary is back, and a key can also come from /etc/thali-ai.env" root "/root/again install >/dev/null && curl -sf $me http://127.0.0.1:8769/api/day?d=2026-12-27 | grep -o '\"name\":\"Roti\"' && curl -sf $me http://127.0.0.1:8769/api/settings | grep -o '\"spare\":true'"
echo "$failures failed"; exit $failures
