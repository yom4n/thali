"""Makes the PNG icons out of icon.svg with the installed Chrome."""
import pathlib
from playwright.sync_api import sync_playwright

D = pathlib.Path(__file__).parent.parent / "internal/web/static/icons"
svg = (D / "icon.svg").read_text()
body = svg.split('fill="#1b2128"/>', 1)[1].rsplit("</svg>", 1)[0]
mask = f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512"><rect width="512" height="512" fill="#1b2128"/><g transform="translate(51 51) scale(.8)">{body}</g></svg>'
with sync_playwright() as p:
    b = p.chromium.launch(channel="chrome")
    for name, s, n in (("icon-192", svg, 192), ("icon-512", svg, 512), ("mask-512", mask, 512)):
        g = b.new_page(viewport={"width": n, "height": n})
        g.set_content(f"<style>body{{margin:0}}svg{{display:block;width:{n}px;height:{n}px}}</style>{s}")
        g.screenshot(path=str(D / f"{name}.png"), omit_background=True)
    b.close()
