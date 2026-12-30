"""The app in Chrome, the way it is used: writing, undoing, correcting, swiping, without a connection, on two devices. python e2e/ui.py"""
import http.server, json, os, pathlib, re, shutil, subprocess, sys, tempfile, threading, time, urllib.parse, urllib.request
from datetime import datetime, timedelta
from playwright.sync_api import sync_playwright, expect

sys.stdout.reconfigure(encoding="utf-8")
R = pathlib.Path(__file__).parent.parent
EXE = R / ("out/thali.exe" if os.name == "nt" else "out/thali")
AT = "127.0.0.1:18791"; U = f"http://{AT}/"
FOOD = dict(id="", name="Khow suey", qty=1, unit="bowl", grams=350, kcal=150, protein_g=5, carbs_g=16, fat_g=7.3, fibre_g=1, sugar_g=2, saturated_fat_g=4, sodium_mg=300, potassium_mg=150, calcium_mg=20, iron_mg=.8, magnesium_mg=18, zinc_mg=.5, vitamin_a_ug=20, vitamin_c_mg=3, vitamin_d_ug=0, vitamin_b12_ug=.1, folate_ug=15)


class Claude(http.server.BaseHTTPRequestHandler):
    wait = 1.2

    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"])); time.sleep(self.wait)
        text = json.dumps({"parts": [{"part": 1, "foods": [FOOD]}]})
        b = json.dumps({"id": "m", "type": "message", "role": "assistant", "model": "claude-opus-5-6", "stop_reason": "end_turn", "content": [{"type": "text", "text": text}], "usage": {"input_tokens": 1, "output_tokens": 1}}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)

    def log_message(self, *a): pass


ai = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Claude); threading.Thread(target=ai.serve_forever, daemon=True).start()


class Google(http.server.BaseHTTPRequestHandler):
    """Gemini with its web search, for a key that may search."""
    chip = '<style>.chip { font: 14px sans-serif; border: 1px solid #888; border-radius: 16px; padding: 6px 12px; display: inline-block; margin: 8px 0; background: #fff }</style><div class="chip"><a href="https://www.google.com/search?q=mohinga">mohinga calories</a></div>'

    def do_POST(self):
        q = json.loads(self.rfile.read(int(self.headers["Content-Length"]))); time.sleep(.8); assert q["tools"] == [{"google_search": {}}]
        text = json.dumps({"parts": [{"part": 1, "foods": [{**FOOD, "name": "Laphet thoke" if "laphet" in json.dumps(q["contents"]) else "Mohinga"}]}]})
        b = json.dumps({"candidates": [{"finishReason": "STOP", "content": {"parts": [{"text": text}]}, "groundingMetadata": {"webSearchQueries": ["mohinga calories"], "searchEntryPoint": {"renderedContent": self.chip}, "groundingChunks": [{"web": {"uri": "https://example.org/mohinga", "title": "example.org"}}]}}]}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)

    def log_message(self, *a): pass


google = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Google); threading.Thread(target=google.serve_forever, daemon=True).start()


class Labels(http.server.BaseHTTPRequestHandler):
    """Open Food Facts, as far as this test needs it. The real one is not bothered."""
    asked = []

    def do_GET(self):
        q = urllib.parse.parse_qs(urllib.parse.urlparse(self.path).query)["q"][0]; self.asked.append(q); time.sleep(.6)
        one = lambda code, name, kcal, p, c, f, **more: {"code": code, "product_name": name, "brands": ["xx:" + name.split()[0]], "nutriments": {"energy-kcal_100g": kcal, "proteins_100g": p, "carbohydrates_100g": c, "fat_100g": f}, **more}
        hits = [one("8906001", "Epigamia Greek Yogurt Strawberry", 110, 6.2, 17, 2, product_quantity=85), one("8906002", "Epigamia Greek Yogurt Blueberry", 68, 6.8, 5.9, 1.9, product_quantity=85)] if "epigamia" in q else [one("8906003", "Too Yumm! Chips", 540, 9, 54, 32)] if "yumm" in q else []
        b = json.dumps({"hits": hits}).encode(); self.send_response(200); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)

    def log_message(self, *a): pass


shelf = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Labels); threading.Thread(target=shelf.serve_forever, daemon=True).start()
home = tempfile.mkdtemp(prefix="thali-ui-")


def start(key="", gem=""):
    p = subprocess.Popen([EXE, "try"], env={**os.environ, "THALI_HOME": home, "THALI_AT": AT, "THALI_CLAUDE": f"http://127.0.0.1:{ai.server_port}", "THALI_CLAUDE_KEY": key, "THALI_GEMINI": f"http://127.0.0.1:{google.server_port}", "THALI_GEMINI_KEY": gem, "THALI_LABELS": f"http://127.0.0.1:{shelf.server_port}"}, stdout=subprocess.DEVNULL)
    for _ in range(80):
        try: urllib.request.urlopen(U + "healthz", timeout=1); return p
        except Exception: time.sleep(0.1)
    raise SystemExit("it did not start")


bad, done = [], []
srv = start()
PHONE = dict(viewport={"width": 393, "height": 780}, has_touch=True, is_mobile=True, device_scale_factor=2, locale="en-IN")
step = lambda what: (done.append(what), print("ok   ", what))
try:
    with sync_playwright() as p:
        b = p.chromium.launch(channel="chrome")
        c = b.new_context(**PHONE); g = c.new_page(); quiet = [False]
        def heard(m):
            if m.type in ("error", "warning") and not quiet[0]: bad.append(m.text)
        g.on("pageerror", lambda e: bad.append("page: " + str(e))); g.on("console", heard)
        box, meal = g.get_by_label("What did you eat?"), lambda m: g.locator(f"#meal-{m}")
        g.goto(U); expect(g.locator(".none")).to_have_count(4); expect(g.locator(".hello")).to_be_visible(); step("an empty day invites to write")

        meal("lunch").get_by_role("button").click(); expect(box).to_be_focused(); expect(g.get_by_role("group", name="Meal").get_by_role("button", name="Lunch")).to_have_attribute("aria-pressed", "true")
        box.fill("2 roti, dal and aloo gobi"); expect(g.locator(".preview .item")).to_have_count(3); expect(g.locator(".preview .total")).to_contain_text("496 kcal"); box.press("Enter")
        expect(meal("lunch").locator(".item")).to_have_count(3); expect(meal("lunch").locator("header")).to_contain_text("496 kcal, 17 g protein"); expect(box).to_have_value(""); expect(g.locator(".flying")).to_have_count(0, timeout=4000); step("lunch is written into lunch, with its sum")
        assert all(float(x) == 1 for x in g.locator("#meal-lunch .item").evaluate_all("l => l.map(n => getComputedStyle(n.closest('.entry')).opacity)")), "the card stayed hidden"
        g.get_by_role("button", name="Undo").click(); expect(meal("lunch").locator(".item")).to_have_count(0); step("undo takes it away")

        box.click(); box.fill("for lunch 3 roti and bhindi"); box.press("Enter"); expect(meal("lunch").locator(".item")).to_have_count(2)
        meal("lunch").locator(".item", has_text="Roti").click(); d = g.get_by_role("dialog"); expect(d).to_contain_text("306 kcal"); d.get_by_role("button", name="Less").click(); d.get_by_role("button", name="Less").click(); expect(d.get_by_label("Amount")).to_have_value("2"); expect(d.locator(".title")).to_contain_text("204 kcal")
        d.get_by_label("1 piece weighs, in g").fill("30"); d.get_by_label("1 piece weighs, in g").press("Enter"); d.get_by_label("Amount").click(); expect(d.locator(".title")).to_contain_text("153 kcal"); g.wait_for_timeout(500)
        d.get_by_text("Where these numbers come from").click(); expect(d).to_contain_text("30 g atta for 40 g"); g.go_back(); expect(d).to_have_count(0); expect(g).to_have_url(re.compile("#/$|/$")); expect(meal("lunch").locator(".item", has_text="Roti")).to_contain_text("2 pieces, 60 g"); step("the amount and the weight of a roti can be put right, and back closes the sheet")
        box.click(); box.fill("1 roti"); expect(g.locator(".preview .item small").first).to_have_text("1 piece, 30 g"); box.fill(""); step("it remembers how heavy a roti is here")

        meal("lunch").locator(".item", has_text="Bhindi").click(); d.get_by_role("button", name="It was something else").click(); d.get_by_label("Search foods").fill("palak pan"); d.locator(".found button", has_text="Palak paneer").first.click(); expect(meal("lunch")).to_contain_text("Palak paneer"); step("a food can be changed for another")
        meal("lunch").locator(".item", has_text="Palak").click(); g.get_by_role("group", name="Meal").last.get_by_role("button", name="Dinner").click(); expect(meal("dinner").locator(".item")).to_have_count(2); g.keyboard.press("Escape"); expect(d).to_have_count(0); step("a message can move to another meal")

        box.click(); box.fill("khow suey for snacks"); expect(g.locator(".preview")).to_contain_text("Not in the table"); box.press("Enter"); ask = meal("snacks").locator(".item", has_text="Which one is it?"); ask.click(); d.get_by_role("button", name="Enter its numbers").click()
        for k, v in dict(grams="350", kcal="520", p="18", c="55", f="25").items(): d.locator(f"[name={k}]").fill(v)
        d.get_by_role("button", name="Save this food").click(); expect(meal("snacks")).to_contain_text("520"); step("without AI it asks, and takes the numbers of the menu")

        # the laptop, open at the same time
        c2 = b.new_context(viewport={"width": 1366, "height": 768}, locale="en-IN"); l = c2.new_page(); l.on("pageerror", lambda e: bad.append("laptop: " + str(e))); l.goto(U); expect(l.locator("#meal-dinner .item")).to_have_count(2)
        box.click(); box.fill("chai"); box.press("Enter"); expect(l.locator(".meals")).to_contain_text("Chai", timeout=5000); step("the laptop shows at once what the phone writes")

        # yesterday, by finger and by the week
        cdp = c.new_cdp_session(g); today = g.locator("#top h1").inner_text().strip()
        def swipe(dx, y=640):
            x = 200 - dx / 2; cdp.send("Input.dispatchTouchEvent", {"type": "touchStart", "touchPoints": [{"x": x, "y": y}]})
            for k in range(1, 11): cdp.send("Input.dispatchTouchEvent", {"type": "touchMove", "touchPoints": [{"x": x + dx * k / 10, "y": y}]}); g.wait_for_timeout(12)
            cdp.send("Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []})
        g.evaluate("scrollTo(0, 500)"); g.wait_for_timeout(300); swipe(220); expect(g.locator("#top h1")).to_contain_text("Yesterday"); expect(g.locator("#meal-dinner .item")).to_have_count(0); expect(g.locator(".kcal strong").first).to_have_text("0"); swipe(-220); expect(g.locator("#top h1")).to_contain_text("Today"); swipe(-220); g.wait_for_timeout(500); expect(g.locator("#top h1")).to_contain_text("Today"); step("swiping goes to yesterday and back, and not into tomorrow")
        box.click(); box.fill("yesterday dinner pizza 2 slices"); box.press("Enter"); expect(g.locator("#top h1")).to_contain_text("Yesterday"); expect(meal("dinner")).to_contain_text("Pizza"); g.evaluate("location.hash='#/'"); expect(g.locator("#top h1")).to_contain_text("Today"); step("what was eaten yesterday is written into yesterday")

        g.get_by_role("button", name="Over time").click(); expect(g.locator(".chart")).to_have_count(2); g.get_by_role("button", name="30 days").click(); expect(g.locator(".chart").first.locator(".col")).to_have_count(30); g.go_back(); expect(meal("lunch")).to_be_visible(); step("the page over time opens, and back leads to the day")
        g.get_by_role("button", name="Settings").click(); expect(g.get_by_text("Add a key")).to_be_visible(); expect(g.locator("nav.links a")).to_have_count(1); expect(g.locator("nav.links")).not_to_contain_text("null"); step("settings offer to add a key, and link to no other apps when there are none"); g.get_by_role("button", name="Man", exact=True).click()
        for k, v in dict(age="25", cm="175", kg="70").items(): g.locator(f"[name={k}]").fill(v)
        g.get_by_role("button", name="Work out my targets").click(); g.wait_for_timeout(900); k = int(g.locator("[name=kcal]").input_value()); assert 2200 < k < 2700, k; g.get_by_role("button", name="Save targets").click(); expect(g.locator(".kcal")).to_contain_text(f"of {k:,} kcal"); expect(g.locator(".hello")).to_be_hidden(); step(f"targets can be worked out ({k} kcal for 25 years, 175 cm, 70 kg, training)")

        # without a connection
        g.evaluate("navigator.serviceWorker.ready.then(() => 1)"); g.wait_for_timeout(600); quiet[0] = True; srv.kill(); srv.wait(); g.reload(); expect(g.locator(".meals")).to_contain_text("Chai"); box.click(); box.fill("banana"); box.press("Enter"); expect(g.locator(".waits")).to_contain_text("1 message waits"); g.reload(); expect(g.locator(".waits")).to_be_visible(); step("without the server it opens, shows the day, and keeps what is written")
        srv = start("sk-ant-test"); expect(g.locator(".waits")).to_be_hidden(timeout=20000); expect(g.locator(".meals")).to_contain_text("Banana"); assert g.locator(".item", has_text="Banana").count() == 1; quiet[0] = False; step("it is sent once when the server is back")

        # with AI
        box.click(); box.fill("2 roti and burmese parcel"); expect(g.locator(".preview")).to_contain_text("It will be looked up"); box.press("Enter"); expect(g.locator(".looking")).to_have_count(1); expect(g.locator(".looking")).to_have_count(0, timeout=9000); expect(g.locator(".item", has_text="525")).to_contain_text("Khow suey"); expect(g.locator(".item", has_text="525")).to_contain_text("An AI estimate. Is it right?"); step("with AI an unknown food fills itself in, and it asks whether that is right")
        g.get_by_role("button", name="Yes, right: Khow suey").click(); expect(g.locator(".check")).to_have_count(0); expect(g.locator(".item", has_text="525")).to_contain_text("1 bowl"); step("yes settles it")
        box.click(); box.fill("1 packet too yumm chips"); expect(g.locator(".preview")).to_contain_text("It will be checked"); box.press("Enter"); chips = g.locator(".item", has_text="Too Yumm! Chips"); expect(chips).to_contain_text("162", timeout=6000); chips.click(); expect(d).to_contain_text("not known"); d.get_by_text("Where these numbers come from").click(); expect(d).to_contain_text("8906003, from Open Food Facts"); g.keyboard.press("Escape"); expect(d).to_have_count(0); step("a packaged food gets the numbers of its label")
        box.click(); box.fill("epigamia yogurt"); box.press("Enter"); near = g.locator(".item", has_text="Closest match. Is it right?"); expect(near).to_contain_text("Epigamia", timeout=6000); near.click(); d.get_by_role("button", name="It was something else").click(); d.locator(".found button", has_text="Blueberry").click(); expect(near).to_have_count(0); expect(g.locator(".item", has_text="Blueberry")).to_contain_text("58")
        assert not any(w in " ".join(Labels.asked) for w in ("roti", "bhindi", "chai", "banana")), Labels.asked; step("the flavour nobody said is asked for, and home food is never looked up")

        # an answer that was on its way before a change must not undo it on the page
        late = []; g.route("**/api/day?*", lambda r: late.append((r, r.fetch())) if not late else r.continue_()); g.evaluate("import('/api.js').then(() => dispatchEvent(new Event('popstate')))"); next(k for k in range(40) if g.wait_for_timeout(50) or late)
        g.locator(".meals .item", has_text="Blueberry").click(); d.get_by_role("button", name="Remove").click(); expect(g.locator(".meals .item", has_text="Blueberry")).to_have_count(0); late[0][0].fulfill(response=late[0][1]); g.wait_for_timeout(500); expect(g.locator(".meals .item", has_text="Blueberry")).to_have_count(0); g.unroute("**/api/day?*"); step("an older answer that comes late changes nothing")

        # with a search of the web, and with what the owner knows
        quiet[0] = True; srv.kill(); srv.wait(); srv = start(gem="gem-test"); g.reload(); expect(g.locator(".meals")).to_contain_text("Khow suey"); g.wait_for_timeout(500); quiet[0] = False
        box.click(); box.fill("yoga bar 20g protein"); expect(g.locator(".preview .item")).to_have_count(1); expect(g.locator(".preview .item")).to_contain_text("20 g protein"); box.press("Enter"); expect(g.locator(".item", has_text="Protein bar")).to_contain_text("20 g protein"); expect(g.locator(".item", has_text="Whey")).to_have_count(0); step("20g protein is what the bar holds, not a scoop of whey")
        box.click(); box.fill("mohinga"); box.press("Enter"); web = g.locator(".meals .item", has_text="Mohinga"); expect(web).to_contain_text("Found on the web. Is it right?", timeout=6000); expect(g.locator(".check a")).to_have_attribute("href", "https://example.org/mohinga"); expect(g.frame_locator(".check iframe").get_by_text("mohinga calories")).to_be_visible(); step("what is not in the table is found on the web, with the page and the search beside it")
        g.get_by_role("button", name="No, it is not Mohinga").click(); expect(d).to_contain_text("Instead of Mohinga"); g.keyboard.press("Escape"); expect(d).to_have_count(0); web.click(); expect(d).to_contain_text("525 kcal"); d.get_by_role("button", name="More").click(); expect(d.locator(".title")).to_contain_text("788 kcal"); g.wait_for_timeout(700); d.get_by_text("Where these numbers come from").click(); expect(d).to_contain_text("Found with a Google search"); g.keyboard.press("Escape"); expect(d).to_have_count(0); expect(web).to_contain_text("788"); step("no leads to the other foods, and the amount can be changed before it is settled")
        g.get_by_role("button", name="Yes, right: Mohinga").click(); expect(g.locator(".check")).to_have_count(0); box.click(); box.fill("2 bowl mohinga"); expect(g.locator(".preview")).to_contain_text("1,050"); box.fill(""); step("after a yes it is known")
        box.click(); box.fill("laphet thoke"); box.press("Enter"); expect(g.locator(".check iframe")).to_have_count(1, timeout=6000)  # left open, for the look at everything

        # what the AI was asked, and how much is left
        g.evaluate("location.hash='#/'"); gem = g.locator("#top .gu-btn"); expect(gem).to_contain_text("used"); gem.click(); expect(g.get_by_role("heading", name="Gemini usage")).to_be_visible(); expect(g.locator(".gu-big")).to_contain_text("used today"); f = g.locator("form.gu-card"); f.get_by_label("Helium").fill("250"); f.get_by_role("button", name="Save the limits").click(); expect(g.locator(".gu-big")).to_contain_text("of 250 requests left today"); expect(g.locator(".gu-table")).to_contain_text("Thali"); g.get_by_role("button", name="Back to the day").click(); expect(gem).to_contain_text("left"); step("the button says how much of the Gemini key is left, and leads to what used it")

        # everything can be reached and read
        axe = pathlib.Path(os.environ.get("AXE") or R / "node_modules/axe-core/axe.min.js")
        if not axe.is_file(): print("left   axe, which finds what is hard to reach or read: npm install axe-core, or say in AXE where axe.min.js is")
        else:
            src = axe.read_text(encoding="utf-8")
            for mode in ("light", "dark"):
                g.emulate_media(color_scheme=mode); g.wait_for_timeout(500)
                for where, go in (("the day", lambda: g.evaluate("location.hash='#/'")), ("over time", lambda: g.evaluate("location.hash='#/trends'")), ("settings", lambda: g.evaluate("location.hash='#/settings'")), ("Gemini usage", lambda: g.evaluate("location.hash='#/usage'"))):
                    go(); g.wait_for_timeout(1500); cdp.send("Runtime.evaluate", {"expression": src}); r = cdp.send("Runtime.evaluate", {"expression": "axe.run().then(r => JSON.stringify(r.violations.map(v => v.id + ': ' + v.nodes.slice(0,3).map(n => n.target + ' ' + (n.any[0]?.message || '')).join(' | '))))", "awaitPromise": True, "returnByValue": True})
                    v = json.loads(r["result"]["value"]); bad.extend(f"axe, {where}, {mode}: {x}" for x in v)
            step("axe looked at every page, light and dark")
        g.evaluate("location.hash='#/'"); wide = g.evaluate("document.documentElement.scrollWidth - innerWidth"); assert wide <= 0, f"{wide}px too wide"
        for w in (320, 360): g.set_viewport_size({"width": w, "height": 700}); g.wait_for_timeout(200); assert g.evaluate("document.documentElement.scrollWidth") <= w, f"too wide at {w}"
        step("nothing is wider than the phone, down to 320 px"); g.set_viewport_size({"width": 393, "height": 780})

        # how smooth: the time between frames while a card flies and the page scrolls, on a processor made slower
        cdp.send("Emulation.setCPUThrottlingRate", {"rate": 4}); g.evaluate("scrollTo(0,0)"); g.wait_for_timeout(600); box.click(); box.fill("3 roti, rajma, rice, salad and dahi for lunch"); expect(g.locator(".preview .item")).to_have_count(5); g.wait_for_timeout(500)
        g.evaluate("() => { window.f = []; let l = performance.now(); const s = (t) => { f.push(t - l); l = t; if (f.length < 110) requestAnimationFrame(s); }; requestAnimationFrame(s); }"); box.press("Enter"); next(k for k in range(60) if g.wait_for_timeout(250) or g.evaluate("window.f.length") >= 110); f = sorted(g.evaluate("f.slice(1)"))
        print(f"      4 times slower processor: median {f[len(f)//2]:.0f} ms between frames, 95 of 100 within {f[int(len(f)*.95)]:.0f} ms, longest {f[-1]:.0f} ms")
        assert f[len(f)//2] < 20 and f[int(len(f)*.95)] < 40, "not smooth"; step("the landing is smooth")
        b.close()
finally:
    srv.kill(); srv.wait(); ai.shutdown(); shutil.rmtree(home, ignore_errors=True)
print("\n".join(dict.fromkeys(bad)) or f"all {len(done)} fine, and no errors in the browser"); sys.exit(bool(bad))
