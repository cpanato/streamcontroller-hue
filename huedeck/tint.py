"""Draws keys in the color of a light."""

import colorsys
import math
import os
from functools import lru_cache

OFF = ((52, 58, 70), (27, 30, 37))
DARK_GLYPH = (27, 30, 37)
WHITE_GLYPH = (255, 255, 255)

Color = tuple[int, int, int]


def parse(color: str) -> Color:
    """Converts a color such as "#ff8800"."""
    return tuple(int(color[i : i + 2], 16) for i in (1, 3, 5))


def white(kelvin: float) -> str:
    """Approximates how a white tone looks, with the formula of Tanner Helland."""
    t = min(max(kelvin, 1000), 6600) / 100
    green = 99.47 * math.log(t) - 161.12
    blue = 0 if t <= 19 else 138.52 * math.log(t - 10) - 305.04
    return "#ff" + "".join(f"{round(min(max(v, 0), 255)):02x}" for v in (green, blue))


def gradient(color: Color) -> tuple[Color, Color]:
    """Returns the top and bottom colors of a key."""
    h, s, v = colorsys.rgb_to_hsv(*(c / 255 for c in color))
    return tuple(
        tuple(round(c * 255) for c in colorsys.hsv_to_rgb(h, saturation, value))
        for saturation, value in ((s * 0.85, min(v * 1.05, 1)), (s, v * 0.8))
    )


def lightness(color: Color) -> float:
    r, g, b = color
    return 0.299 * r + 0.587 * g + 0.114 * b


def glyph_color(color: Color, on: bool) -> Color:
    """Returns the glyph color that stands out on a key."""
    if on:
        return DARK_GLYPH if lightness(color) > 165 else WHITE_GLYPH
    # Dark colors would vanish on the key of a light that is off.
    missing = max(0, 90 - lightness(color)) / 255
    return tuple(round(c + (255 - c) * missing) for c in color)


@lru_cache(maxsize=64)
def draw(assets: str, kind: str, color: str, on: bool):
    """Returns the image of a key. While off, only the glyph has the color."""
    from PIL import Image  # Only the app has it.

    with Image.open(os.path.join(assets, f"{kind}-glyph.png")) as image:
        mask = image.convert("RGBA").getchannel("A")
    rgb = parse(color)
    top, bottom = gradient(rgb) if on else OFF
    shade = Image.linear_gradient("L").resize(mask.size)
    key = Image.composite(Image.new("RGB", mask.size, bottom), Image.new("RGB", mask.size, top), shade)
    key.paste(glyph_color(rgb, on), (0, 0), mask)
    return key
