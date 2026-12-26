#!/usr/bin/env python3
"""Shoot the design screens: *-dark.png and *-light.png next to each *.html.

    python3 docs/design-system/screens/render.py                 # every screen in index.json
    python3 docs/design-system/screens/render.py org-members …   # only these

Needs Playwright for Python with Chromium (pip install playwright && playwright install chromium).
Re-run it after a change to bundle.css, tokens.css or a screen and commit the PNGs with it.
Desktop screens are shot at 1x, phone screens (390 px) at 2x, full height; `fill` screens are one
viewport high. The variant "list" is the phone's monitor list, without the drawer. The sans font
is the system's, so shoot on macOS to keep the set alike.
"""
import json
import pathlib
import sys

from playwright.sync_api import sync_playwright

HERE = pathlib.Path(__file__).resolve().parent


def main() -> None:
    only = set(sys.argv[1:])
    with sync_playwright() as p:
        browser = p.chromium.launch()
        for scheme in ("dark", "light"):
            for s in json.loads((HERE / "index.json").read_text()):
                name, phone = s["file"], s["width"] < 640
                if only and name not in only:
                    continue
                height = 844 if phone else 800 if s["fill"] else 720
                page = browser.new_page(viewport={"width": s["width"], "height": height}, device_scale_factor=2 if phone else 1,
                                        color_scheme=scheme, reduced_motion="reduce")
                page.goto((HERE / f"{name}.html").as_uri())
                if s.get("variant") == "list":
                    page.evaluate("document.querySelector('.vk-drawer').remove(); document.querySelector('.vk-page').classList.add('vk-page--full')")
                page.evaluate("document.fonts.ready")
                # as tall as the page, so that a sticky footer sits at its end
                full = page.evaluate("document.documentElement.scrollHeight")
                page.set_viewport_size({"width": s["width"], "height": max(height, full)})
                out = "-".join(x for x in (name, s.get("variant"), "phone" if phone else None, scheme) if x)
                page.screenshot(path=str(HERE / f"{out}.png"), full_page=True)
                page.close()
                print(f"{out}.png")
        browser.close()


if __name__ == "__main__":
    main()
