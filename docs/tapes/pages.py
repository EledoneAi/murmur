# Takes docs/assets/admin-*.png, the hub's admin panel in docs/self-hosting.md, from the
# pages' demo mode, in the dark and the light scheme. With pnpm demo running in web/, from the repository root:
#
#   uv run --with playwright python3 docs/tapes/pages.py
#
# It drives the Chrome you have installed; Playwright's own browsers aren't needed.
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.launch(channel="chrome")
    for scheme in ("dark", "light"):
        page = browser.new_page(viewport={"width": 1280, "height": 860}, device_scale_factor=2, color_scheme=scheme)
        page.goto("http://localhost:4321/admin", wait_until="networkidle")
        page.screenshot(path=f"docs/assets/admin-{scheme}.png")
        page.close()
    browser.close()
