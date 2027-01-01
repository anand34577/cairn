#!/usr/bin/env bash
# Draws every picture of the README and the wiki again. Needs Chrome and: pip install playwright
set -e
cd "$(dirname "$0")"
python - <<'P'
from pathlib import Path
from playwright.sync_api import sync_playwright
here = Path.cwd(); out = here.parent
frame = (here / "frame.html").read_text("utf8")
with sync_playwright() as pw:
    b = pw.chromium.launch(channel="chrome")
    def draw(page_file, to, w, h, scale):
        p = b.new_page(viewport={"width": w, "height": h}, device_scale_factor=scale)
        p.goto(page_file.as_uri()); p.evaluate("document.fonts.ready"); p.wait_for_timeout(300)
        p.screenshot(path=out / to); p.close()
    draw(here / "banner.html", "banner.png", 1600, 400, 2)
    draw(here / "banner-dark.html", "banner-dark.png", 1600, 400, 2)
    draw(here / "social-preview.html", "social-preview.png", 1280, 640, 1)
    for name in ("chat", "approval", "story", "history", "skills", "abilities"):
        f = here / "framed.html"
        f.write_text(frame.replace("NAME", name), "utf8")
        draw(f, f"screenshot-{name}.png", 1440, 920, 1.5)
        f.unlink()
    b.close()
P
mkdir -p ../../docs/wiki/images
cp ../screenshot-*.png ../../docs/wiki/images/
