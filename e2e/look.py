"""Pictures of every screen with a made-up diary, in out/look. python e2e/look.py [light|dark]"""
import json, os, pathlib, shutil, subprocess, sys, tempfile, urllib.request, uuid
from datetime import datetime, timedelta
from playwright.sync_api import sync_playwright

sys.stdout.reconfigure(encoding="utf-8")
R = pathlib.Path(__file__).parent.parent
OUT = R / "out/look"; OUT.mkdir(parents=True, exist_ok=True)
EXE = R / ("out/thali.exe" if os.name == "nt" else "out/thali")
AT = "127.0.0.1:18790"; U = f"http://{AT}/"
home = tempfile.mkdtemp(prefix="thali-look-")
srv = subprocess.Popen([EXE, "try"], env={**os.environ, "THALI_HOME": home, "THALI_AT": AT, "THALI_LABELS": "off"}, stdout=subprocess.DEVNULL)


def api(method, path, body=None):
    r = urllib.request.Request(U + path, method=method, data=json.dumps(body).encode() if body is not None else None, headers={"X-Thali": "1", "Content-Type": "application/json"})
    return json.load(urllib.request.urlopen(r, timeout=10))


def log(text, now, **more):
    return api("POST", "api/log", {"id": str(uuid.uuid4()), "text": text, "now": now, **more})


WEEK = [["2 aloo paratha and dahi", "rajma chawal and salad", "chai and 2 samosa", "3 roti, bhindi and dal"], ["oats with milk and banana", "4 roti, matar paneer, raita", "roasted chana and chai", "chicken curry and rice"], ["poha and chai", "chole bhature", "banana shake", "2 roti and palak paneer"],
        ["3 egg omelette and 2 brown bread", "dal chawal with ghee", "1 scoop whey, 10 almonds", "3 roti, egg curry"], ["2 besan chilla", "veg biryani and raita", "chai and 4 biscuit", "paneer bhurji and 3 roti"], ["idli sambar", "3 roti, lauki, dal", "bhel puri", "chicken tikka 8 pieces and salad"]]


def fill():
    now = datetime.now()
    day0 = (now - timedelta(hours=5)).replace(hour=12)
    for n in range(1, 29):
        d = day0 - timedelta(days=n)
        if n in (9, 17): continue
        for text, hm in zip(WEEK[n % len(WEEK)], ("09:10", "13:40", "17:20", "21:05")):
            log(text, f"{d:%Y-%m-%d}T{hm}")
    d = f"{day0:%Y-%m-%d}"
    log("oats with milk and a banana", d + "T09:12"); log("10 almonds and chai", d + "T11:05")
    api("PUT", "api/targets", {"kcal": 2300, "p": 120, "c": 290, "f": 70, "fib": 35, "sex": "m", "age": 25, "cm": 175, "kg": 70, "move": 1.55, "goal": "keep"})
    return d


if __name__ == "__main__":
    modes = sys.argv[1:] or ["light", "dark"]; bad = []
    try:
        for _ in range(60):
            try: urllib.request.urlopen(U + "healthz", timeout=1); break
            except Exception: __import__("time").sleep(0.1)
        today = fill()
        with sync_playwright() as p:
            b = p.chromium.launch(channel="chrome")
            for mode in modes:
                for name, size in (("phone", (393, 830)), ("laptop", (1366, 800))):
                    c = b.new_context(viewport={"width": size[0], "height": size[1]}, color_scheme=mode, device_scale_factor=2 if name == "phone" else 1, has_touch=name == "phone", is_mobile=name == "phone", timezone_id="Asia/Kolkata", locale="en-IN")
                    g = c.new_page(); g.on("pageerror", lambda e: bad.append(str(e))); g.on("console", lambda m: bad.append(m.text) if m.type in ("error", "warning") else None)
                    shot = lambda what: g.screenshot(path=str(OUT / f"{mode}-{name}-{what}.png"))
                    g.goto(U); g.wait_for_selector(".item"); g.wait_for_timeout(1500); shot("1-day")
                    g.get_by_label("What did you eat?").click(); g.wait_for_timeout(700); shot("2-awake")
                    g.keyboard.type("2 roti, dal, aloo gobi and khow suey"); g.wait_for_timeout(900); shot("3-typing")
                    if name == "phone" and mode == modes[0]:
                        g.keyboard.press("Enter")
                        for k in range(5): shot(f"4-flying-{k}")
                        g.wait_for_timeout(1500); shot("5-landed")
                    else: g.keyboard.press("Escape"); g.get_by_label("What did you eat?").fill(""); g.wait_for_timeout(300)
                    g.locator(".item").first.click(); g.wait_for_timeout(900); shot("6-item"); g.keyboard.press("Escape"); g.wait_for_timeout(500)
                    g.locator(".more").click(); g.wait_for_timeout(700); shot("7-minerals"); g.locator(".more").click(); g.wait_for_timeout(400)
                    g.get_by_label("Over time").click(); g.wait_for_timeout(1500); shot("8-trends"); g.evaluate("scrollTo(0, 900)"); g.wait_for_timeout(300); shot("9-trends-low")
                    g.get_by_label("Back to the day").click(); g.wait_for_timeout(700); g.get_by_label("Settings", exact=True).click(); g.wait_for_timeout(1200); shot("a-settings")
                    c.close()
            b.close()
    finally:
        srv.kill(); srv.wait(); shutil.rmtree(home, ignore_errors=True)
    print("\n".join(dict.fromkeys(bad)) or "no errors in the browser")
