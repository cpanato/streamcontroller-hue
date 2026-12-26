import pytest

from huedeck import tint


def test_white_gets_cooler():
    warm, neutral, cool = (tint.parse(tint.white(k)) for k in (2000, 4000, 6500))
    assert warm[2] < neutral[2] < cool[2]
    assert min(cool) > 245


@pytest.mark.parametrize("kelvin", [0, 1000, 1900, 2203, 6600, 9000])
def test_white_is_always_a_color(kelvin):
    assert all(0 <= channel <= 255 for channel in tint.parse(tint.white(kelvin)))


def test_glyph_stands_out():
    assert tint.glyph_color(tint.parse("#ffffff"), on=True) == tint.DARK_GLYPH
    assert tint.glyph_color(tint.parse("#ffff00"), on=True) == tint.DARK_GLYPH
    assert tint.glyph_color(tint.parse("#0000ff"), on=True) == tint.WHITE_GLYPH
    assert tint.glyph_color(tint.parse("#ff0000"), on=True) == tint.WHITE_GLYPH


def test_dark_colors_are_visible_while_off():
    assert tint.glyph_color(tint.parse("#ff8800"), on=False) == (255, 136, 0)
    for color in ("#000000", "#0000ff"):
        assert tint.lightness(tint.glyph_color(tint.parse(color), on=False)) > 80


def test_gradient_stays_in_range():
    for color in ("#000000", "#ffffff", "#ff8800"):
        assert all(0 <= c <= 255 for end in tint.gradient(tint.parse(color)) for c in end)
