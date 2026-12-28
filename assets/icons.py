"""Draws the key icons from the glyphs. Needs rsvg-convert. Run with make icons."""

import re
import subprocess
from pathlib import Path

ASSETS = Path(__file__).resolve().parent
SIZE = 288

# Top and bottom color of the key, and color of the glyph.
STYLES = {
    "on": ("#ffc24d", "#ee7411", "#ffffff"),
    "off": ("#343a46", "#1b1e25", "#a9b2c1"),
    "unavailable": ("#1f2228", "#131519", "#59606d"),
    "ready": ("#8a5cf6", "#e0468f", "#ffffff"),
    "done": ("#3ccf83", "#118a55", "#ffffff"),
}


def glyph(name: str, color: str, center: tuple[float, float], size: float) -> str:
    path = re.search(r'<path d="([^"]+)"', (ASSETS / "glyphs" / f"{name}.svg").read_text())[1]
    scale = size / 960
    x, y = center[0] - size / 2, center[1] + size / 2
    return f'<path transform="translate({x} {y}) scale({scale})" fill="{color}" d="{path}"/>'


def icon(name: str, style: str) -> str:
    top, bottom, color = STYLES[style]
    # Above the middle, because the key label goes at the bottom.
    center = (SIZE / 2, SIZE * 0.44)
    parts = [f'<rect width="{SIZE}" height="{SIZE}" fill="url(#key)"/>']
    if style == "on":
        parts.append(f'<circle cx="{center[0]}" cy="{center[1]}" r="{SIZE * 0.48}" fill="url(#glow)"/>')
    parts.append(glyph(name, color, center, SIZE * 0.68))
    if style == "unavailable":
        badge = (SIZE * 0.85, SIZE * 0.15)
        parts.append(f'<circle cx="{badge[0]}" cy="{badge[1]}" r="{SIZE * 0.11}" fill="#e5484d"/>')
        parts.append(glyph("offline", "#ffffff", badge, SIZE * 0.15))
    return f"""<svg xmlns="http://www.w3.org/2000/svg" width="{SIZE}" height="{SIZE}">
<defs>
<linearGradient id="key" x1="0" y1="0" x2="0.35" y2="1">
<stop stop-color="{top}"/><stop offset="1" stop-color="{bottom}"/>
</linearGradient>
<radialGradient id="glow">
<stop stop-color="#fff" stop-opacity=".55"/><stop offset="1" stop-color="#fff" stop-opacity="0"/>
</radialGradient>
</defs>
{chr(10).join(parts)}
</svg>"""


def mask(name: str) -> str:
    """Draws only the glyph, for the keys that huedeck/tint.py colors."""
    shape = glyph(name, "#ffffff", (SIZE / 2, SIZE * 0.44), SIZE * 0.68)
    return f'<svg xmlns="http://www.w3.org/2000/svg" width="{SIZE}" height="{SIZE}">{shape}</svg>'


def render(svg: str, path: Path, size: int = SIZE) -> None:
    subprocess.run(["rsvg-convert", "-w", str(size), "-o", path], input=svg.encode(), check=True)


def main() -> None:
    for kind in ("light", "plug", "group"):
        render(icon(f"{kind}-fill", "on"), ASSETS / f"{kind}-on.png")
        render(icon(kind, "off"), ASSETS / f"{kind}-off.png")
        render(mask(f"{kind}-fill"), ASSETS / f"{kind}-glyph.png")
        render(icon(kind, "unavailable"), ASSETS / f"{kind}-unavailable.png")
    render(icon("scene-fill", "ready"), ASSETS / "scene.png")
    render(icon("done", "done"), ASSETS / "scene-done.png")
    render(icon("scene-fill", "unavailable"), ASSETS / "scene-unavailable.png")
    render(icon("light-fill", "on"), ASSETS.parent / "store" / "Thumbnail.png", 512)


if __name__ == "__main__":
    main()
