import base64
import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
TREE = HERE.parents[2]
RAW = TREE / "build/github-shots/raw"
WORK = TREE / "build/github-shots/compose"
GH = TREE / ".github"
FONTS = TREE / "client/ClubmateDocument/Sources/ClubmateDocument/Web"
BG = "#161B17"
EDGE = "#404742"
CHROME = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"

ROWS = json.loads((HERE / "crops.json").read_text())
MASKS = {
    "mac-gate-row.png": [495, 288, 1100, 66],
    "mac-gate.png": [990, 290, 1300, 34],
    "mac-gate-reviewing.png": [990, 290, 1300, 34],
}


def magick(*args):
    subprocess.run(["magick", "-quiet", *map(str, args)], check=True)


def frame(src, out, radius=24, edge=2):
    w, h = size(src)
    mask = WORK / "mask.png"
    magick("-size", f"{w}x{h}", "xc:none", "-fill", "white", "-draw", f"roundrectangle 0,0 {w - 1},{h - 1} {radius},{radius}", mask)
    line = WORK / "line.png"
    half = edge / 2
    magick("-size", f"{w}x{h}", "xc:none", "-fill", "none", "-stroke", EDGE, "-strokewidth", edge,
           "-draw", f"roundrectangle {half},{half} {w - 1 - half},{h - 1 - half} {radius - half},{radius - half}", line)
    magick(src, "-alpha", "set", mask, "-compose", "DstIn", "-composite", line, "-compose", "Over", "-composite", "-strip", f"PNG32:{out}")


def hide_paths():
    for name, (x, y, w, h) in MASKS.items():
        src = RAW / name
        if not src.exists():
            continue
        bg = subprocess.run(["magick", "-quiet", str(src), "-format", f"%[pixel:p{{{x + w - 2},{y + 2}}}]", "info:"],
                            capture_output=True, text=True, check=True).stdout
        magick(src, "-fill", bg, "-draw", f"rectangle {x},{y} {x + w - 1},{y + h - 1}", src)


def size(path):
    out = subprocess.run(["magick", "identify", "-quiet", "-format", "%w %h", str(path)], capture_output=True, text=True, check=True).stdout
    w, h = out.split()
    return int(w), int(h)


def crop(name, spec):
    src = RAW / spec["from"]
    x, y, w, h = (v * 2 for v in spec["box"])
    tmp = WORK / f"{name}-crop.png"
    magick(src, "-crop", f"{w}x{h}+{x}+{y}", "+repage", "-background", BG, "-gravity", "west", "-extent", f"{w}x{h}", tmp)
    if spec.get("cut"):
        cy, ch = (v * 2 for v in spec["cut"])
        magick(tmp, "-gravity", "north", "-chop", f"0x{ch}+0+{cy - y}", "+repage", tmp)
        h -= ch
    if spec.get("fade"):
        fade = spec["fade"] * 2
        grad = WORK / "grad.png"
        magick("-size", f"{h}x{fade}", "gradient:white-black", "-rotate", "90", grad)
        cover = WORK / "cover.png"
        magick("-size", f"{fade}x{h}", f"xc:{BG}", grad, "-alpha", "off", "-compose", "CopyOpacity", "-composite", cover)
        magick(tmp, cover, "-gravity", "east", "-compose", "Over", "-composite", tmp)
    frame(tmp, GH / "shots" / f"{name}.png")


def phone_row():
    tmp = WORK / "phone-row.png"
    parts = []
    for i, shot in enumerate(["phone-agents", "phone-ask"]):
        p = WORK / f"{shot}-r.png"
        magick(RAW / f"{shot}.png", "-resize", "482x", "-alpha", "set", "(", "+clone", "-alpha", "transparent", "-fill", "white",
               "-draw", "roundrectangle 0,0 481,1047 56,56", ")", "-compose", "DstIn", "-composite", p)
        parts.append(p)
    magick("-size", "1012x1100", f"xc:{BG}", parts[0], "-geometry", "+16+26", "-composite", parts[1], "-geometry", "+514+26", "-composite", tmp)
    frame(tmp, GH / "shots" / "phone.png")


def chrome(html, out, w, h):
    shot = WORK / (Path(out).stem + "-chrome.png")
    subprocess.run([CHROME, "--headless=new", f"--user-data-dir={WORK / 'chrome'}", "--disable-gpu", "--hide-scrollbars", "--allow-file-access-from-files",
                    "--force-device-scale-factor=2", f"--window-size={w},{h}", "--virtual-time-budget=3000",
                    f"--screenshot={shot}", f"file://{html}"], check=True, capture_output=True)
    return shot


def hero():
    page = (HERE / "hero.html").read_text()
    page = page.replace("__MAC__", f"file://{RAW / 'mac-hero.png'}").replace("__PHONE__", f"file://{RAW / 'phone-ask.png'}")
    page = page.replace("__ASSETS__", f"file://{TREE / 'design/language/html/assets'}").replace("__FONTS__", f"file://{FONTS}")
    html = WORK / "hero.html"
    html.write_text(page)
    shot = chrome(html, GH / "social-preview.png", 1280, 640)
    magick(shot, "-alpha", "off", "-strip", f"PNG24:{GH / 'social-preview.png'}")
    readme = WORK / "hero-readme.png"
    magick(shot, "-resize", "1760x880", readme)
    frame(readme, GH / "hero.png", radius=24, edge=2)


def demo_frames():
    page = (HERE / "demo.html").read_text()
    page = page.replace("__RAW__", f"file://{RAW}").replace("__ASSETS__", f"file://{TREE / 'design/language/html/assets'}").replace("__FONTS__", f"file://{FONTS}")
    frames = []
    for i in range(1, 5):
        html = WORK / f"demo-{i}.html"
        html.write_text(page.replace("__SCENE__", str(i)))
        shot = chrome(html, WORK / f"demo-{i}.png", 880, 495)
        jpg = WORK / f"demo-{i}.jpg"
        magick(shot, "-resize", "1760x990", "-quality", "82", "-sampling-factor", "4:2:0", "-strip", jpg)
        frames.append(jpg)
    return frames


def demo_svg(frames):
    hold, cross = 4.0, 0.6
    n = len(frames)
    total = n * hold
    images, styles = [], []
    pct = lambda t: f"{t / total * 100:.3f}%"
    for i, f in enumerate(frames):
        data = base64.b64encode(f.read_bytes()).decode()
        images.append(f'<image id="f{i}" width="1760" height="990" href="data:image/jpeg;base64,{data}"/>')
        if i == 0:
            continue
        start = i * hold
        if i == n - 1:
            keys = f"0%{{opacity:0}}{pct(start)}{{opacity:0}}{pct(start + cross)}{{opacity:1}}{pct(total - cross)}{{opacity:1}}100%{{opacity:0}}"
        else:
            keys = f"0%{{opacity:0}}{pct(start)}{{opacity:0}}{pct(start + cross)}{{opacity:1}}{pct(start + hold + cross)}{{opacity:1}}{pct(start + hold + cross + 0.01)}{{opacity:0}}100%{{opacity:0}}"
        styles.append(f"@keyframes f{i}{{{keys}}}#f{i}{{opacity:0;animation:f{i} {total}s linear infinite}}")
    bar = (f'<rect x="0" y="986" width="1760" height="4" fill="#A6D65C" opacity=".85">'
           f'<animate attributeName="width" from="0" to="1760" dur="{total}s" repeatCount="indefinite"/></rect>')
    svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1760 990" width="1760" height="990">'
           f'<title>Clubmate: an agent asks, you answer on the phone, a land gate reviews and lands the change</title>'
           f'<style>{"".join(styles)}</style><rect width="1760" height="990" rx="24" fill="{BG}"/>'
           f'<clipPath id="c"><rect width="1760" height="990" rx="24"/></clipPath><g clip-path="url(#c)">{"".join(images)}{bar}</g>'
           f'<rect x="1" y="1" width="1758" height="988" rx="23" fill="none" stroke="{EDGE}" stroke-width="2"/></svg>')
    (GH / "demo.svg").write_text(svg)


def main():
    shutil.rmtree(WORK, ignore_errors=True)
    WORK.mkdir(parents=True)
    (GH / "shots").mkdir(exist_ok=True)
    what = sys.argv[1:] or ["rows", "hero", "demo"]
    hide_paths()
    if "rows" in what:
        for name, spec in ROWS.items():
            crop(name, spec)
        phone_row()
    if "hero" in what:
        hero()
    if "demo" in what:
        demo_svg(demo_frames())
    for f in sorted((GH / "shots").glob("*.png")) + [GH / "hero.png", GH / "social-preview.png", GH / "demo.svg"]:
        if f.exists():
            print(f"{f.relative_to(TREE)} {os.path.getsize(f) // 1024} KB")


main()
