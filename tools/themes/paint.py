import pathlib
import shutil
import struct
import sys

import numpy as np
from PIL import Image, ImageDraw

ROOT = pathlib.Path(__file__).resolve().parents[2]
CLASSIC = ROOT / "data" / "sprites"
THEMES = {
    "arcade": dict(
        ink="14161c", floor="3b3f47", wall="9aa0aa", brick="c2503f", mortar="6b3a34", crack="2a1c1c",
        water=["1f74cc", "3ba4ee", "b5e6ff"], shore="59616f", leaves=["256b33", "3f9a40", "6cc552", "a4e276"],
        track="1f2228", crate="c8842e", under="c3cad4", rim="4b4034", dust="6b5a40", rock="8d95a3"),
    "military": dict(
        ink="16150f", floor="5a5344", wall="938b7a", brick="8c5340", mortar="5f5648", crack="241c16",
        water=["2f4c4c", "44706b", "88aba0"], shore="4d4431", leaves=["333f22", "4a5a2c", "66753a", "8a9450"],
        track="2b261b", crate="94703c", under="7d4a2a", rim="33251a", dust="574a33", rock="7f7a6c"),
    "comic": dict(
        ink="120e14", floor="c9b78f", wall="d8643a", brick="b8402f", mortar="120e14", crack="120e14",
        water=["1c7fd0", "3fb2f4", "ffffff"], shore="120e14", leaves=["1f7a34", "2fa646", "57d45c", "b6f07a"],
        track="6a5838", crate="e39a35", under="f3ead6", rim="120e14", dust="4a4038", rock="a9b2c0"),
    "paper": dict(
        ink="4a3826", floor="a9855a", wall="efe6d4", brick="c47a62", mortar="e9dcc4", crack="6a4a34",
        water=["6a9cc0", "8abbd8", "dcecf2"], shore="f1e8d6", leaves=["5d8a55", "78a868", "94c07e", "b4d79a"],
        track="75583a", crate="cfa670", under="f4ecdc", rim="a88a62", dust="96774f", rock="b9b4a8"),
    "toys": dict(
        ink="3a2416", floor="b07b46", wall="e6c690", brick="d8382c", mortar="a82820", crack="4a1812",
        water=["2673d8", "469af2", "c8e6ff"], shore="8a5a30", leaves=["217a3c", "2fa04c", "4cc766", "9aef98"],
        track="6b431f", crate="d99a4e", under="dcb27a", rim="6a4424", dust="9a7a54", rock="aab0ba"),
}


def rgb(code):
    return np.array([int(code[i:i + 2], 16) for i in (0, 2, 4)], float)


def shrink(mask):
    p = np.pad(mask, 1)
    return mask & p[:-2, 1:-1] & p[2:, 1:-1] & p[1:-1, :-2] & p[1:-1, 2:]


def grow(mask):
    p = np.pad(mask, 1)
    return mask | p[:-2, 1:-1] | p[2:, 1:-1] | p[1:-1, :-2] | p[1:-1, 2:]


def torn_edge(mask):
    p = np.pad(mask, 1, mode="edge")
    return mask & ~(p[:-2, 1:-1] & p[2:, 1:-1] & p[1:-1, :-2] & p[1:-1, 2:])


def lum(pixels):
    return pixels[..., :3] @ [0.3, 0.59, 0.11]


def ramp(value, codes, steps=0):
    value = np.clip(value, 0, 1)
    if steps:
        value = np.minimum(np.floor(value * steps), steps - 1) / (steps - 1)
    colors = np.array([rgb(c) for c in codes])
    at = np.linspace(0, 1, len(colors))
    return np.stack([np.interp(value, at, colors[:, i]) for i in range(3)], -1)


class Painter:
    def __init__(self, name):
        self.name, self.look = name, THEMES[name]
        self.out = ROOT / "data" / "themes" / name
        self.random = np.random.default_rng(7)

    def color(self, code):
        c = rgb(self.look.get(code, code))
        if self.name == "military" and code not in self.look:
            gray = lum(c)
            c = (gray + (c - gray) * 0.55) * 0.86 + np.array([6, 5, -4])
        return np.clip(c, 0, 255)

    def noise(self, h, w, cell, smooth=True):
        z = self.random.random((max(1, h // cell), max(1, w // cell)))
        z = np.pad(z, 1, mode="wrap")
        big = Image.fromarray((z * 255).astype(np.uint8)).resize(
            (z.shape[1] * cell, z.shape[0] * cell), Image.BICUBIC if smooth else Image.NEAREST)
        return np.asarray(big)[cell:cell + h, cell:cell + w] / 255.0

    def write(self, name, color, alpha):
        h, w = alpha.shape
        a = np.clip(alpha.astype(float), 0, 1)
        pixels = np.zeros((h, w, 4), np.uint8)
        pixels[..., :3] = (np.clip(color, 0, 255) * a[..., None]).round()[..., ::-1]
        pixels[..., 3] = (a * 255).round()
        file = self.out / f"{name}.tga"
        file.parent.mkdir(parents=True, exist_ok=True)
        head = struct.pack("<BBBHHBHHHHBB", 0, 0, 2, 0, 0, 0, 0, 0, w, h, 32, 8)
        file.write_bytes(head + pixels[::-1].tobytes())


class Art:
    def __init__(self, painter, w, h):
        self.p, self.w, self.h = painter, w, h
        self.c, self.a = np.zeros((h, w, 3)), np.zeros((h, w), bool)

    def poly(self, points, mirror=True):
        k = 8
        im = Image.new("L", (self.w * k, self.h * k))
        ImageDraw.Draw(im).polygon([((self.w / 2 + x) * k, (self.h / 2 + y) * k) for x, y in points], fill=255)
        mask = np.asarray(im).reshape(self.h, k, self.w, k).mean((1, 3)) > 127
        return mask | mask[::-1] if mirror else mask

    def box(self, x0, y0, x1, y1, mirror=True):
        return self.poly([(x0, y0), (x1 - .01, y0), (x1 - .01, y1 - .01), (x0, y1 - .01)], mirror)

    def disc(self, x, y, r, mirror=True):
        yy, xx = np.mgrid[0:self.h, 0:self.w]
        mask = (xx + .5 - self.w / 2 - x) ** 2 + (yy + .5 - self.h / 2 - y) ** 2 <= r * r
        return mask | mask[::-1] if mirror else mask

    def fill(self, mask, color):
        self.c[mask] = self.p.color(color) if isinstance(color, str) else color
        self.a |= mask

    def solid(self, mask, code, lo=.5, hi=1.3, bevel=2):
        base = self.p.color(code)
        inner = shrink(mask)
        core = shrink(inner)
        yy, xx = np.mgrid[0:self.h, 0:self.w]
        below = yy + .5 - self.h / 2
        self.fill(mask, base)
        getattr(self, "solid_" + self.p.name)(mask, inner, core, base, xx, yy, below, lo, hi, bevel)

    def solid_arcade(self, mask, inner, core, base, xx, yy, below, lo, hi, bevel):
        if bevel > 1:
            self.fill(inner & ~core, np.clip(base * hi + 14, 0, 255))
        self.fill(mask & ~inner, base * lo)

    def solid_military(self, mask, inner, core, base, xx, yy, below, lo, hi, bevel):
        if bevel < 2:
            return self.solid_arcade(mask, inner, core, base, xx, yy, below, lo, hi, bevel)
        self.c[mask & (self.p.noise(self.h, self.w, 4) > .58)] = base * .76
        self.c[mask & (self.p.random.random(mask.shape) > .93)] = base * 1.18
        band = inner & ~core
        self.c[band] = np.clip(self.c[band] * 1.22, 0, 255)
        self.c[mask & ~inner] = base * .45

    def solid_comic(self, mask, inner, core, base, xx, yy, below, lo, hi, bevel):
        gray = base.mean()
        vivid = np.clip(gray + (base - gray) * 1.25, 0, 255)
        self.fill(mask, vivid)
        self.fill(mask & (below > 1) & ((xx + yy) % 2 == 0), vivid * .62)
        self.fill(inner & ~core & (below < -1), np.clip(vivid + 70, 0, 255))
        self.fill(mask & ~inner, "ink")

    def solid_paper(self, mask, inner, core, base, xx, yy, below, lo, hi, bevel):
        gray = base.mean()
        pale = (gray + (base - gray) * .8) * .84 + 36
        self.fill(mask, pale)
        self.c[mask] += self.p.random.normal(0, 5, (int(mask.sum()), 1))
        self.fill(mask & ~inner & (below < 0), np.clip(pale + 38, 0, 255))
        self.fill(mask & ~inner & (below >= 0), pale * .55)

    def solid_toys(self, mask, inner, core, base, xx, yy, below, lo, hi, bevel):
        self.fill(mask & ~inner, base * .6)
        self.fill(inner & (below > 0) & ~core, base * .8)
        if bevel > 1 and core.any():
            y, x = np.nonzero(core)
            cy, cx = np.percentile(y, 18), np.percentile(x, 40)
            self.fill(core & (((xx - cx) / 5) ** 2 + ((yy - cy) / 1.6) ** 2 < 1), np.clip(base * .35 + 175, 0, 255))

    def tube(self, x0, x1, y0, y1, code, mirror=False):
        base, n = self.p.color(code), y1 - y0
        for k in range(n):
            t = abs((k + .5) / n - .42) * 2
            self.fill(self.box(x0, y0 + k, x1, y0 + k + 1, mirror), np.clip(base * (1.35 - .85 * t), 0, 255))

    def outline(self):
        for _ in range(2 if self.p.name == "comic" and min(self.w, self.h) > 20 else 1):
            edge = grow(self.a) & ~self.a
            self.fill(edge, "ink")

    def save(self, name):
        self.outline()
        self.p.write(name, self.c, self.a)


STEEL, DARK, WHITE = "a9b2c0", "565d6b", "e9edf3"


def track(t, x0, x1, y0, y1, step=3):
    t.fill(t.box(x0, y0, x1, y1), "4a4e58")
    for x in range(x0, x1, step):
        t.fill(t.box(x, y0, x + 1, y1), "262932")
    t.fill(t.box(x0, y0, x1, y0 + 1), "777d8a")


def ring(t):
    t.solid(t.disc(-1, 0, 7), "8d95a3")
    t.fill(t.disc(-1, 0, 3), "5b626f")


def tanks(p):
    t = Art(p, 64, 64)
    track(t, -18, -3, -18, -11)
    track(t, 1, 14, -17, -10)
    t.solid(t.poly([(-18, -18), (-9, -18), (-12, -11), (-18, -11)]), "2f7df0")
    t.solid(t.poly([(4, -17), (11, -17), (15, -10), (4, -10)]), "2f7df0")
    t.solid(t.poly([(-17, 0), (-17, -9), (-12, -13), (3, -12), (19, -3), (19, 0)]), "2f7df0")
    t.solid(t.poly([(5, 0), (5, -7), (15, -2), (15, 0)]), "9fd0ff", bevel=1, lo=.75)
    t.fill(t.box(-15, -8, -10, -6), "14366e")
    t.fill(t.box(-15, -4, -10, -2), "14366e")
    t.fill(t.box(-8, -11, 2, -10), "d8ecff")
    ring(t)
    t.save("skin/blue")

    t = Art(p, 64, 64)
    track(t, -18, 18, -18, -11)
    t.solid(t.poly([(-18, 0), (-18, -12), (12, -12), (12, -6), (18, -6), (18, 0)]), "e0392f")
    t.solid(t.box(-16, -18, -3, -10), "e0392f")
    t.solid(t.box(2, -18, 15, -10), "e0392f")
    t.fill(t.box(-16, -5, -10, 0), "5e1210")
    t.fill(t.box(-15, -3, -11, -2), "ff9d3c")
    t.fill(t.poly([(8, 0), (8, -5), (10, -5), (13, 0)]), "ffd9cf")
    t.fill(t.box(16, -4, 18, -2), "fff2b0")
    ring(t)
    t.save("skin/red")

    t = Art(p, 64, 64)
    track(t, -18, 18, -18, -9, step=4)
    t.fill(t.box(-18, -14, 18, -13), "777d8a")
    t.solid(t.poly([(-15, 0), (-15, -5), (-11, -10), (9, -10), (15, -5), (15, 0)]), "f5b81f")
    for x in (-13, -9):
        t.fill(t.poly([(x, -2), (x + 2, -2), (x + 5, -8), (x + 3, -8)]), "2a2417")
    t.fill(t.poly([(9, 0), (9, -4), (10, -4), (13, -1), (13, 0)]), "5a3d05")
    t.solid(t.poly([(-18, -18), (-7, -18), (-9, -9), (-18, -9)]), "f5b81f")
    t.solid(t.poly([(6, -18), (18, -18), (18, -9), (8, -9)]), "f5b81f")
    ring(t)
    t.save("skin/yellow")

    t = Art(p, 64, 64)
    track(t, -16, 16, -18, -11)
    t.solid(t.disc(-10, -13, 5) | t.disc(10, -13, 5) | t.box(-10, -18, 10, -9), "6cc24a")
    t.solid(t.disc(0, 0, 14) | t.box(-18, -7, -2, 7), "6cc24a")
    t.fill(t.box(-17, -5, -12, -4), "24501a")
    t.fill(t.box(-17, -2, -12, 0), "24501a")
    t.fill(t.disc(0, 0, 11) & t.box(7, -9, 14, 9), "e8f7d8")
    ring(t)
    for x in (-10, 9):
        t.fill(t.box(x, -14, x + 1, -13), "f4f6fa")
    t.save("skin/neutral")

    t = Art(p, 64, 64)
    for x in (-17, -5, 7):
        t.solid(t.box(x, -18, x + 10, -11), "5a5f6b", bevel=1)
        t.fill(t.box(x + 1, -17, x + 9, -15), "eef1f6")
    t.solid(t.poly([(-18, 0), (-18, -12), (10, -12), (18, -8), (18, 0)]), "3a3f4c", hi=1.9)
    t.solid(t.box(-8, -13, 5, -8), "eef1f6", lo=.6, bevel=1)
    t.solid(t.poly([(10, 0), (10, -9), (16, -6), (16, 0)]), "eef1f6", lo=.6, bevel=1)
    t.fill(t.box(-16, -9, -12, 0), "eef1f6")
    ring(t)
    t.fill(t.box(7, -7, 9, 0, False), "ff3a3a")
    t.fill(t.box(7, 0, 9, 7, False), "3aa0ff")
    t.save("skin/FBI Tank")


def weapons(p):
    t = Art(p, 44, 40)
    t.tube(-6, 15, -10, -6, STEEL, True)
    t.fill(t.box(12, -11, 15, -5), DARK)
    t.solid(t.box(-4, -6, 5, 6), DARK)
    t.solid(t.poly([(-9, -14), (3, -14), (5, -12), (5, -4), (-9, -4)]), STEEL)
    t.fill(t.box(-7, -12, -5, -6), "ffc52e")
    t.fill(t.box(-3, -12, -1, -6), "ffc52e")
    t.solid(t.disc(0, 0, 3), "ffc52e", bevel=1)
    t.save("weap_ac")

    t = Art(p, 32, 32)
    t.solid(t.box(-14, -12, -7, 12), DARK)
    for y in (-11, -6, -1, 4, 8):
        t.tube(-8, 8, y, y + 3, WHITE)
        t.fill(t.box(8, y, 11, y + 3, False), "e8412f")
        t.fill(t.box(11, y + 1, 13, y + 2, False), "ff9a7a")
    t.solid(t.box(-4, -12, -1, 12), "e8412f", bevel=1)
    t.save("weap_ak47")

    t = Art(p, 48, 32)
    t.solid(t.box(-3, -13, 2, 13) | t.box(4, -13, 9, 13), "7a63c9")
    t.solid(t.poly([(-22, 0), (-22, -5), (-12, -7), (8, -8), (17, -6), (17, 0)]), STEEL)
    t.solid(t.box(-14, -4, 8, 4), "2b2f52", bevel=1)
    t.fill(t.box(-12, -2, 6, 2), "46e4ff")
    t.fill(t.box(-12, -1, 6, 1), "d8fbff")
    t.solid(t.box(12, -9, 19, 9), "7a63c9")
    t.fill(t.box(17, -5, 19, 5), "46e4ff")
    t.save("weap_bfg")

    t = Art(p, 48, 32)
    t.tube(4, 21, -2, 2, STEEL)
    t.solid(t.box(18, -3, 22, 3), DARK, bevel=1)
    t.solid(t.poly([(-15, 0), (-15, -6), (-9, -10), (1, -10), (7, -4), (7, 0)]), WHITE, lo=.55, hi=1)
    t.solid(t.box(4, -4, 9, 4), DARK)
    t.solid(t.disc(-5, -4, 4, False), STEEL)
    t.fill(t.box(-13, 3, -3, 5, False), "ff8a2a")
    t.save("weap_cannon")

    t = Art(p, 48, 32)
    t.tube(-12, 22, -8, -4, STEEL)
    for x in (-10, -4, 2, 8, 14):
        t.solid(t.box(x, -11, x + 4, -1, False), "d9803a")
    t.solid(t.poly([(-14, 2), (-10, 0), (5, 0), (9, 3), (9, 9), (5, 12), (-10, 12), (-14, 9)], False), STEEL)
    t.solid(t.box(-9, 3, 4, 9, False), "12472a", bevel=1)
    t.fill(t.box(-7, 5, 2, 7, False), "4dff8a")
    t.fill(t.box(-13, -3, -10, 2, False), "4dff8a")
    t.save("weap_gauss")

    for name, barrels in (("weap_mg1", (-3, 0)), ("weap_mg2", (-4, -1, 2))):
        t = Art(p, 32, 16)
        for y in barrels:
            t.tube(0, 14, y, y + 2, STEEL)
        t.fill(t.box(9, -4, 11, 4), DARK)
        t.solid(t.poly([(-14, 0), (-14, -3), (-11, -5), (1, -5), (3, -3), (3, 0)]), WHITE, lo=.5, hi=1)
        t.fill(t.box(-8, -3, -6, 3), "ffc52e")
        t.save(name)

    t = Art(p, 48, 24)
    t.solid(t.poly([(8, -8), (22, -5), (22, -2), (8, -4)]), DARK, bevel=1)
    t.solid(t.poly([(-21, 0), (-21, -4), (-15, -7), (2, -7), (8, -5), (14, -4), (14, 0)]), WHITE, lo=.55, hi=1)
    t.solid(t.box(-2, -4, 16, 4), "0f4f78", bevel=1)
    t.fill(t.box(0, -2, 14, 2), "29c8ff")
    t.fill(t.box(0, -1, 14, 1), "c9f5ff")
    t.solid(t.disc(-10, 0, 3), "29c8ff", bevel=1)
    t.save("weap_plazma")

    t = Art(p, 56, 40)
    t.solid(t.poly([(-20, -17), (-14, -19), (0, -18), (5, -15), (-4, -12), (-18, -13)]), "e77a2b")
    t.solid(t.poly([(-14, -13), (-9, -13), (-3, -5), (-9, -5)]), DARK, bevel=1)
    t.solid(t.poly([(-25, 0), (-25, -3), (-16, -7), (18, -7), (26, -5), (18, -3), (8, -2), (8, 0)]), STEEL)
    t.solid(t.box(5, -8, 9, 8), DARK)
    t.fill(t.box(-20, -2, -8, 2), "ffd257")
    t.solid(t.disc(17, 0, 3), WHITE, bevel=1)
    t.save("weap_ram")

    t = Art(p, 40, 24)
    t.solid(t.disc(-6, 0, 10) & t.box(-20, -12, -3, 12) | t.box(-5, -10, 2, 10), "e39a22")
    t.fill(t.box(-10, -6, 12, 6), "2a2e38")
    for x in range(1, 13, 4):
        t.fill(t.box(x, -8, x + 2, 8), DARK)
    t.tube(-4, 13, -10, -7, STEEL, True)
    t.tube(-4, 13, -1, 1, WHITE)
    t.solid(t.disc(-6, 0, 3), WHITE, bevel=1)
    t.save("weap_ripper")

    t = Art(p, 48, 32)
    t.solid(t.poly([(4, 0), (4, -7), (12, -3), (18, -3), (18, 0)]), "d7a53a")
    t.solid(t.box(15, -5, 19, 5), DARK)
    t.fill(t.box(18, -3, 20, 3), "ff8a2a")
    tank = [(-21, -3), (-18, -1), (4, -1), (7, -4), (7, -8), (4, -11), (-18, -11), (-21, -9)]
    t.solid(t.poly(tank), "e0352b")
    t.fill(t.box(-16, -9, 1, -8), "ff9c8c")
    t.solid(t.box(-13, -12, -10, 12) | t.box(-3, -12, 0, 12), "d7a53a", bevel=1)
    t.save("weap_zippo")


def turrets(p):
    t = Art(p, 64, 64)
    t.solid(t.box(-31, -31, 31, 31), "rock")
    t.solid(t.box(-21, -21, 21, 21), DARK)
    for x in (-27, 25):
        t.solid(t.box(x - 1, -28, x + 3, -24), STEEL, bevel=1)
    t.save("turret_platform")

    t = Art(p, 64, 64)
    t.tube(4, 30, -2, 2, STEEL)
    t.solid(t.box(25, -4, 30, 4), DARK, bevel=1)
    t.solid(t.poly([(-15, 0), (-15, -6), (-8, -11), (4, -10), (9, -5), (9, 0)]), "b8443a")
    t.solid(t.disc(-4, 0, 5), STEEL)
    t.save("turret_cannon")

    t = Art(p, 64, 64)
    t.solid(t.box(-13, -11, 9, 11), "b8443a")
    for y in (-10, 4):
        t.tube(-17, 20, y, y + 6, WHITE)
        t.fill(t.box(20, y, 24, y + 6, False), "ff9a2e")
        t.fill(t.box(24, y + 2, 26, y + 4, False), "ffe0a0")
    t.solid(t.disc(-3, 0, 4), DARK, bevel=1)
    t.save("turret_rocket")

    t = Art(p, 64, 64)
    for y in (-4, 2):
        t.tube(4, 22, y, y + 2, STEEL)
    t.fill(t.box(16, -5, 18, 5), DARK)
    t.solid(t.disc(-2, 0, 11), "b8443a")
    t.solid(t.box(-10, -3, 4, 3), STEEL, bevel=1)
    t.save("turret_mg")

    t = Art(p, 64, 64)
    t.tube(-8, 21, -9, -5, STEEL, True)
    for x in (-6, 0, 6, 12):
        t.solid(t.box(x, -11, x + 4, -3), "d9803a", bevel=1)
    t.solid(t.box(-12, -5, 9, 5), "b8443a")
    t.fill(t.box(-8, -1, 5, 1), "4dff8a")
    t.save("turret_gauss")

    for name, cols, rows, square in (("turret_mg_wake", 4, 6, False), ("turret_gauss_wake", 4, 4, True)):
        color, alpha = np.zeros((rows * 64, cols * 64, 3)), np.zeros((rows * 64, cols * 64), bool)
        count = cols * rows
        for i in range(count):
            stage = i / (count - 1)
            opened, risen = min(1, stage / .55), max(0, (stage - .5) / .5)
            t = Art(p, 64, 64)
            hole = t.box(-13, -12, 13, 12) if square else t.disc(0, 0, 13)
            t.solid(t.box(-29, -18, 29, 18) if square else t.disc(0, 0, 21), "rock")
            t.fill(t.box(22, -2, 25, 2) if square else t.box(16, -1, 19, 1), "ff3a3a")
            t.fill(grow(hole), "ink")
            t.fill(hole, "1b1d24")
            if risen:
                t.solid(t.disc(0, 0, 3 + 8 * risen) & hole, "b8443a")
            shift = int(round(13 * opened))
            left = np.zeros_like(hole)
            left[:, :32 - shift] = hole[:, shift:32]
            doors = (left | left[:, ::-1]) & hole
            if doors.any():
                t.solid(doors, STEEL)
            t.outline()
            y, x = i // cols * 64, i % cols * 64
            color[y:y + 64, x:x + 64], alpha[y:y + 64, x:x + 64] = t.c, t.a
        p.write(name, color, alpha)


def sheet(p, name, cols, rows, size, draw):
    color, alpha = np.zeros((rows * size, cols * size, 3)), np.zeros((rows * size, cols * size), bool)
    count = cols * rows
    for i in range(count):
        t = Art(p, size, size)
        draw(t, i / count)
        t.outline()
        y, x = i // cols * size, i % cols * size
        color[y:y + size, x:x + size], alpha[y:y + size, x:x + size] = t.c, t.a
    p.write(name, color, alpha)


def glint(t, mask, phase):
    yy, xx = np.mgrid[0:t.h, 0:t.w]
    line = np.abs(xx + yy - (phase * 2.4 - .2) * t.w) < 2
    t.c[mask & line] = np.clip(t.c[mask & line] * .4 + 160, 0, 255)


def wrench(t, size):
    def turned(points):
        return t.poly([((x + y) * .71 * size, (y - x) * .71 * size) for x, y in points], False)

    handle = turned([(-4, -1.4), (4, -1.4), (4, 1.4), (-4, 1.4)])
    ends = t.disc(4.2 * size, -4.2 * size, 3.7 * size, False) | t.disc(-4.2 * size, 4.2 * size, 3.7 * size, False)
    gaps = turned([(5.6, -1.4), (12, -1.4), (12, 1.4), (5.6, 1.4)]) | turned(
        [(-5.6, -1.4), (-12, -1.4), (-12, 1.4), (-5.6, 1.4)])
    return (handle | ends) & ~gaps


def items(p):
    def health(t, phase):
        body = t.box(-9, -8, 9, 8)
        t.solid(body, "35b45a", lo=.7, hi=1)
        t.fill(wrench(t, .82), "ffffff")
        glint(t, body, phase)

    def shield(t, phase):
        body = t.disc(0, 0, 10)
        t.solid(body, "3a56e8")
        t.solid(t.poly([(-5, -5), (0, -7), (5, -5), (5, 1), (0, 7), (-5, 1)], False), "dfe8ff", bevel=1, lo=.8)
        glint(t, body, phase)

    def shock(t, phase):
        bolt = t.poly([(1, -7), (-5, 1), (-1, 1), (-2, 7), (5, -2), (1, -2), (4, -7)], False)
        t.fill(bolt, "fff6b0" if int(phase * 16) % 3 == 0 else "ffd52e")

    def booster(t, phase):
        t.solid(t.disc(0, 0, 13), "2c303a")
        for i in range(3):
            y = 8 - i * 5
            lit = int(phase * 12) % 3 == i
            t.fill(t.poly([(-7, y), (0, y - 6), (7, y), (7, y + 3), (0, y - 3), (-7, y + 3)], False),
                   "fff0a8" if lit else "ff8a1e")

    slow = "yframes = 4\nrate = 24\npause = 3\n"
    (p.out / "pu_health.lua").write_text(f"xframes = 4\n{slow}magfilter = true\npulse = 0.12\n", newline="\n")
    (p.out / "pu_inv.lua").write_text(f"xframes = 6\n{slow}", newline="\n")
    sheet(p, "pu_health", 4, 4, 24, health)
    sheet(p, "pu_inv", 6, 4, 24, shield)
    sheet(p, "pu_shock", 8, 4, 16, shock)
    sheet(p, "pu_booster", 4, 4, 32, booster)

    t = Art(p, 32, 32)
    for i in range(8):
        a = i * np.pi / 4
        x, y = np.cos(a), np.sin(a)
        t.fill(t.poly([(x * 5 - y * 3, y * 5 + x * 3), (x * 12, y * 12), (x * 5 + y * 3, y * 5 - x * 3)], False), STEEL)
    t.solid(t.disc(0, 0, 8), "4a505e", hi=1.6)
    t.solid(t.disc(0, 0, 3), "ff3a3a", bevel=1)
    t.save("item_mine")

    t = Art(p, 16, 16)
    for i in range(6):
        a = i * np.pi / 3
        x, y = np.cos(a), np.sin(a)
        t.fill(t.poly([(x * 3 - y * 3, y * 3 + x * 3), (x * 7 - y * 2, y * 7 + x * 2), (x * 4 + y * 2, y * 4 - x * 2)], False), WHITE)
    t.fill(t.disc(0, 0, 4), STEEL)
    t.fill(t.disc(0, 0, 1.6), "e8412f")
    t.save("projectile_disk")

    t = Art(p, 32, 8)
    t.fill(t.box(-13, -3, -9, 3), "e8412f")
    t.tube(-12, 8, -2, 2, WHITE)
    t.fill(t.poly([(8, -2), (13, 0), (8, 1.9)], False), "e8412f")
    t.save("projectile_rocket")

    t = Art(p, 9, 5)
    t.fill(t.box(-3.5, -1.5, 2.5, 1.5), "ffd257")
    t.fill(t.box(1.5, -.5, 3.5, .5), "fff6d0")
    t.save("projectile_cannon")


def near_edges(corner):
    y, x = np.mgrid[0:32, 0:32]
    far = np.full((32, 32), 99.0)
    diagonal = {"wall": far, "lt": (31 - x - y) * .71, "rb": (x + y - 31) * .71,
                "rt": (x - y) * .71, "lb": (y - x) * .71}[corner]
    sides = np.stack([
        x if corner in ("wall", "lt", "lb") else far, y if corner in ("wall", "lt", "rt") else far,
        31 - x if corner in ("wall", "rt", "rb") else far, 31 - y if corner in ("wall", "rb", "lb") else far, diagonal])
    light = [1.25, 1.32, .68, .55, {"lt": .6, "rb": 1.28, "rt": .9, "lb": .9, "wall": 1}[corner]]
    return sides.min(0), np.array(light)[sides.argmin(0)], diagonal >= 0


def concrete(p):
    y, x = np.mgrid[0:32, 0:32]
    base, ink = p.color("wall"), p.color("ink")
    for corner in ("wall", "lt", "rt", "rb", "lb"):
        near, light, mask = near_edges(corner)
        c = np.broadcast_to(base, (32, 32, 3)).copy()
        rim, thin = near < 5, near < 1
        if p.name in ("arcade", "military"):
            c[rim] = base * light[rim][:, None]
            if p.name == "military":
                c += p.random.normal(0, 7, (32, 32, 1))
                c[p.noise(32, 32, 8) > .62] *= .9
            c[thin] = base * .32
        elif p.name == "comic":
            c[(x + y > 34) & ((x + y) % 2 == 0)] = base * .6
            c[(near < 4) & (light > 1)] = base * 1.1 + 55
            c[near < 2] = ink
        elif p.name == "paper":
            c += p.random.normal(0, 4, (32, 32, 1))
            c[(near < 1.5) & (light > 1)] = [255, 252, 244]
            c[(near < 3) & (light < 1)] = base * .6
            c[(near >= 9) & (near < 10)] = base * .88
        else:
            c[y % 5 == 0] = base * .94
            c[near < 4] = base * (1 + (light[near < 4][:, None] - 1) * .45)
            c[(near >= 7) & (near < 9)] = [198, 76, 58]
            c[thin] = [92, 60, 32]
        p.write("concrete_" + corner, c, mask)


def brick_tile(p):
    y, x = np.mgrid[0:32, 0:32]
    base, mortar = p.color("brick"), p.color("mortar")
    c = np.zeros((32, 32, 3))
    if p.name == "toys":
        c[:] = base
        for cy in (8, 24):
            for cx in (8, 24):
                d = np.hypot(x + .5 - cx, y + .5 - cy)
                c[np.hypot(x + .5 - cx - 1.5, y + .5 - cy - 1.5) < 5.6] = base * .72
                c[d < 5.4] = base * 1.12
                c[(d < 5.4) & (d > 4) & (x + y < cx + cy)] = base * .6 + 105
        c[(x % 16 == 15) | (y % 16 == 15)] = mortar
        c[(x % 16 == 0) | (y % 16 == 0)] = base * .75 + 60
        return c
    row = y // 8
    moved = (x + (row % 2) * 8) % 32
    shade = p.random.uniform(.86, 1.14, (4, 2))
    c[:] = base * shade[row, moved // 16][..., None]
    c[(y % 8 == 0)] *= 1.22
    c[(y % 8 == 6)] *= .8
    if p.name in ("military", "paper"):
        c += p.random.normal(0, 6, (32, 32, 1))
    c[(y % 8 == 7) | (moved % 16 == 15)] = mortar
    return c


def classic(name):
    return np.asarray(Image.open(CLASSIC / f"{name}.tga").convert("RGBA")).astype(float)


def bricks(p):
    tile = brick_tile(p)
    for name in ("brick_wall", "brick_lt", "brick_rt", "brick_rb", "brick_lb"):
        old = classic(name)
        h, w = old.shape[:2]
        c = np.tile(tile, (h // 32, w // 32, 1))
        mask = old[..., 3] > 128
        c[mask & (lum(old) < 56)] = p.color("crack")
        for y in range(0, h, 32):
            for x in range(0, w, 32):
                part = np.s_[y:y + 32, x:x + 32]
                c[part][torn_edge(mask[part])] = p.color("crack")
        p.write(name, c, mask)
    old = classic("particle_brick")
    p.write("particle_brick", p.color("brick") * (lum(old) / 95)[..., None], old[..., 3] > 128)


def crates(p):
    for name, iron in (("crate01", False), ("crate02", True)):
        t = Art(p, 32, 32)
        wood, frame = p.color("crate"), p.color(STEEL if iron else "crate")
        t.a[:] = True
        t.c[:] = wood
        for y in range(0, 32, 6):
            t.c[y] = wood * .62
            t.c[y + 1 if y < 31 else y] = np.clip(wood * 1.15, 0, 255)
        beam = t.poly([(-12, -15), (-8, -15), (15, 11), (15, 15), (11, 15), (-15, -11), (-15, -15)], False)
        t.c[grow(grow(beam))] = wood * .4
        t.c[beam] = frame * (1 if iron else 1.12)
        rim = ~t.box(-12, -12, 12, 12)
        t.c[grow(rim)] = wood * .4
        t.c[rim] = frame * (1 if iron else 1.12)
        y, x = np.mgrid[0:32, 0:32]
        t.c[(x == 1) | (y == 1)] = np.clip(frame * 1.3 + 12, 0, 255)
        if iron:
            for by in (2, 28):
                for bx in (2, 28):
                    t.c[by:by + 2, bx:bx + 2] = np.clip(frame * .5, 0, 255)
        t.c[(x == 0) | (y == 0) | (x == 31) | (y == 31)] = p.color("ink")
        if p.name in ("military", "paper"):
            t.c += p.random.normal(0, 5, (32, 32, 1))
        p.write(name, t.c, t.a)


def nature(p):
    old = classic("water")
    mask = old[..., 3] > 128
    wet = old[..., 2] - old[..., 0] > 30
    light = lum(old)
    low, high = np.percentile(light[mask & wet], [4, 99])
    c = ramp((light - low) / (high - low), p.look["water"], 3 if p.name in ("comic", "paper") else 0)
    dry = mask & ~wet
    c[dry] = p.color("shore") * np.clip(light[dry] / 70, .55, 1.15)[:, None]
    p.write("water", c, mask)

    old = classic("wood")
    mask = old[..., 3] > 128
    light = lum(old) * mask
    total, weight = np.zeros_like(light), np.zeros_like(light)
    for dy in (-1, 0, 1):
        for dx in (-1, 0, 1):
            total += np.roll(light, (dy, dx), (0, 1))
            weight += np.roll(mask, (dy, dx), (0, 1))
    soft = light if p.name == "military" else total / np.maximum(weight, 1)
    low, high = np.percentile(soft[mask], [3, 97])
    c = ramp((soft - low) / (high - low), p.look["leaves"], 0 if p.name == "military" else 4)
    c[mask & ~shrink(mask)] = p.color("ink") if p.name == "comic" else rgb(p.look["leaves"][0]) * .55
    p.write("wood", c, mask)

    old = classic("cat_track")
    p.write("cat_track", np.broadcast_to(p.color("track"), old[..., :3].shape), old[..., 3] / 255 * .9)


def floor(p):
    size = 256
    y, x = np.mgrid[0:size, 0:size]
    c = np.broadcast_to(p.color("floor"), (size, size, 3)).copy()
    grain = {"arcade": 2, "military": 4.5, "comic": 0, "paper": 4, "toys": 1.5}[p.name]
    c += p.random.normal(0, 1, (size, size, 1)) * grain
    if p.name == "arcade":
        c[(x % 64 == 0) | (y % 64 == 0)] -= 7
        c[(x % 64 == 5) & (y % 64 == 5)] += 22
    elif p.name == "military":
        c += sum(p.noise(size, size, cell) - .5 for cell in (32, 16, 8))[..., None] * 14
    elif p.name == "comic":
        dots = (((x % 8) - 3.5) ** 2 + ((y % 8) - 3.5) ** 2 < 3) | (
            (((x + 4) % 8) - 3.5) ** 2 + (((y + 4) % 8) - 3.5) ** 2 < 3)
        c[dots] *= .88
    elif p.name == "paper":
        c += (p.noise(size, size, 16) - .5)[..., None] * 14
        for _ in range(260):
            row, start, length = p.random.integers(0, size), p.random.integers(0, size), p.random.integers(4, 14)
            c[row, (start + np.arange(length)) % size] += p.random.choice([-16, 18])
    else:
        for row, offset in enumerate((0, 96, 40, 150, 20, 120, 70, 170)):
            top = row * 32
            for plank in range(2):
                columns = (offset + plank * 128 + np.arange(128)) % size
                c[top:top + 32, columns] += p.random.uniform(-13, 13)
                c[top:top + 32, columns[0]] *= .7
            c[top] *= .7
            for _ in range(9):
                line, start = top + p.random.integers(3, 30), p.random.integers(0, size)
                c[line, (start + np.arange(p.random.integers(20, 70))) % size] -= 9
    p.write("background", c, np.ones((size, size)))


HEAT = {
    "arcade": dict(fire=["d8321e", "ff8a1c", "ffd93a", "fffbe0"], smoke="b4bccb", trail="c8d4e6", soot="14161c"),
    "military": dict(fire=["7a2c10", "e8661a", "ffb634", "fff0c0"], smoke="8d8678", trail="c8bfa0", soot="1b150e"),
    "comic": dict(fire=["d8321e", "ff8a1c", "ffd93a", "fffbe0"], smoke="ffffff", trail="ffffff", soot="120e14"),
    "paper": dict(fire=["b8543c", "dd8c50", "efc673", "f8efd8"], smoke="f4ecdc", trail="ffffff", soot="4a3420"),
    "toys": dict(fire=["d8301c", "ff7a1c", "ffc72e", "fff6d0"], smoke="f2f6ff", trail="ffffff", soot="3a2416"),
}
GREEN = ["0f7a2a", "22c544", "8cf77a", "f2ffe8"]
BLUE = ["2a49d8", "3f9cf5", "9fe2ff", "ffffff"]
YELLOW = ["b87a10", "f0b820", "ffe95a", "fffce0"]


def grid(h, w):
    y, x = np.mgrid[0:h, 0:w]
    return x + .5 - w / 2, y + .5 - h / 2


def tones(p, codes):
    colors = np.array([rgb(c) for c in codes])
    gray = lum(colors)[:, None]
    if p.name == "military":
        return (gray + (colors - gray) * .8) * .95
    if p.name == "paper":
        return (gray + (colors - gray) * .95) * .9 + 18
    return colors


def shade(value, colors, steps=0):
    value = np.clip(value, 0, 1)
    if steps:
        value = np.minimum(np.floor(value * steps), steps - 1) / (steps - 1)
    at = np.linspace(0, 1, len(colors))
    return np.stack([np.interp(value, at, colors[:, i]) for i in range(3)], -1)


def blaze(p, field, codes, edge=True):
    colors = tones(p, codes)
    mask = field > 0
    h, w = field.shape
    if p.name == "military":
        rough = field * (.7 + .6 * p.noise(h, w, 4)) if min(h, w) > 16 else field
        return shade(rough * 1.2, colors), np.clip(field * 3, 0, 1)
    c = shade(field * 1.25, colors, 3 if p.name in ("paper", "toys") else 4)
    if not edge:
        return c, mask.astype(float)
    rim = mask & ~shrink(mask)
    x, y = grid(h, w)
    if p.name == "arcade":
        c[rim] = colors[0] * .5
    elif p.name == "comic":
        c[grow(mask) & ~shrink(shrink(mask) if min(h, w) > 48 else mask)] = p.color("ink")
        mask = grow(mask)
    elif p.name == "paper":
        c[rim & (y < 0)] = np.clip(colors[-1] + 10, 0, 255)
        c[rim & (y >= 0)] = colors[0] * .62
    else:
        c[rim] = colors[0] * .7
        if mask.any():
            r = np.sqrt(mask.sum() / np.pi)
            gloss = ((x + r * .38) / (r * .3 + .1)) ** 2 + ((y + r * .5) / (r * .16 + .1)) ** 2 < 1
            c[gloss & mask] = 255
    return c, mask.astype(float)


def cells(p, name, cols, rows, w, h, draw):
    color, alpha = np.zeros((rows * h, cols * w, 3)), np.zeros((rows * h, cols * w))
    for i in range(cols * rows):
        c, a = draw(i, i / max(1, cols * rows - 1))
        part = np.s_[i // cols * h:(i // cols + 1) * h, i % cols * w:(i % cols + 1) * w]
        color[part], alpha[part] = c, a
    p.write(name, color, alpha)


def burst(p, size, reach, t, waves, spikes=0.):
    x, y = grid(size, size)
    r, angle = np.hypot(x, y), np.arctan2(y, x)
    wide = reach * (.4 + .6 * min(1, t / .35) ** .5) * (1 - .25 * max(0, t - .35))
    wobble = 1 + sum(depth * np.cos(angle * n + turn) for n, depth, turn in waves)
    if spikes:
        wobble *= 1 - spikes + 2 * spikes * np.abs(np.mod(angle * 11 / (2 * np.pi), 1) - .5) * 2
    field = 1 - r / (wide * wobble)
    late = max(0, (t - .35) / .65)
    holes = p.noise(size, size, 8 if size > 48 else 4)
    return field * (1 - .45 * late) - late * (.75 * holes + .3 * late) * (1.1 - r / wide * .5)


def waves(p, rough=.1):
    return [(n, p.random.uniform(.3, 1) * rough * 2 / n ** .5, p.random.uniform(0, 6.28)) for n in (2, 3, 5, 7)]


def explosions(p):
    heat = HEAT[p.name]
    star = .22 if p.name == "comic" else .1 if p.name == "paper" else 0
    rough = .05 if p.name == "toys" else .11
    for name, cols, rows, size, reach, codes, sharp in (
            ("explosion_big", 6, 3, 128, 45 if star > .2 else 52, heat["fire"], star),
            ("explosion_o", 8, 1, 64, 23 if star > .2 else 27, heat["fire"], star),
            ("explosion_e", 8, 1, 64, 21, YELLOW, max(.18, star)),
            ("explosion_g", 2, 4, 64, 23 if star > .2 else 27, GREEN, star),
            ("explosion_plazma", 5, 2, 48, 18, GREEN, star),
            ("explosion_s", 2, 4, 64, 16, heat["fire"], max(.15, star)),
            ("minigun_fire", 2, 2, 64, 24, heat["fire"], max(.2, star))):
        shape = waves(p, rough)
        state = p.random.bit_generator.state

        def draw(i, t):
            p.random.bit_generator.state = state
            return blaze(p, burst(p, size, reach, t * .95, shape, sharp), codes)

        cells(p, name, cols, rows, size, size, draw)


def smoke(p):
    heat = HEAT[p.name]
    base = tones(p, [heat["smoke"]])[0]
    shape = waves(p, .06)
    strength = {"arcade": .15, "military": .26, "comic": .2, "paper": .19, "toys": .18}[p.name]

    def draw(i, t):
        x, y = grid(32, 32)
        angle = np.arctan2(y, x)
        wide = (4.5 + 9 * t ** .6) * (1 + sum(d * np.cos(angle * n + a) for n, d, a in shape))
        field = 1 - np.hypot(x, y) / wide
        power = strength * (1 - t ** 1.5) * min(1, .4 + t * 3)
        c = np.broadcast_to(base, (32, 32, 3)).copy()
        if p.name == "military":
            return c, np.clip(field * 1.6, 0, 1) * power
        mask = field > 0
        c[mask & (x + y > wide * .55)] = base * .78
        a = mask * power
        rim = mask & ~shrink(mask)
        if p.name == "comic":
            c[rim], a[rim] = p.color("ink"), min(1, power * 1.6)
        elif p.name != "arcade":
            c[rim] = base * .7
        return c, a

    cells(p, "particle_smoke", 4, 4, 32, 32, draw)


def scorch(p):
    soot = rgb(HEAT[p.name]["soot"])
    for name, size in (("bigblast", 128), ("smallblast", 64)):
        x, y = grid(size, size)
        r, angle = np.hypot(x, y) / (size / 2), np.arctan2(y, x)
        rays = np.zeros((size, size))
        for _ in range(5):
            n = p.random.integers(5, 23)
            rays += p.random.uniform(.05, .13) * np.cos(angle * n + p.random.uniform(0, 6.28))
        field = 1 - r / np.clip(.66 + rays * (.45 if p.name == "toys" else 1), .2, .97)
        c = np.broadcast_to(soot, (size, size, 3)).copy()
        if p.name == "military":
            a = np.clip(field * 2.2, 0, 1) * (.45 + .45 * p.noise(size, size, 8))
        elif p.name == "comic":
            a = np.where(field > .45, .72, np.where((field > 0) & ((x.astype(int) + y.astype(int)) % 2 == 0), .62, 0))
        elif p.name == "paper":
            a = np.where(field > .5, .7, np.where(field > .12, .42, (field > 0) * .7))
        else:
            a = np.where(field > .5, .66, np.where(field > .2, .44, (field > 0) * .22))
        p.write(name, c, a)
        (p.out / f"{name}.lua").write_text("magfilter = true\n", newline="\n")


def sparks(p):
    heat = HEAT[p.name]
    fire = heat["fire"]

    def dot(size, codes, most, least, fading=False):
        colors = tones(p, codes)

        def draw(i, t):
            x, y = grid(size, size)
            r = most + (least - most) * t
            if p.name in ("arcade", "comic", "paper"):
                far = np.maximum(np.abs(x), np.abs(y)) if p.name != "comic" else np.abs(x) + np.abs(y) * 1.01
            else:
                far = np.hypot(x, y)
            mask = far < max(r, .8)
            c = np.broadcast_to(shade(np.array(1 - t), colors), (size, size, 3)).copy()
            a = mask.astype(float)
            if size >= 8 and r > 2:
                rim = grow(mask) & ~mask if p.name == "comic" else mask & ~shrink(mask)
                c[rim] = p.color("ink") if p.name == "comic" else colors[0] * .8
                a[rim] = 1
            return c, a * (1 - t * .85 if fading else 1)
        return draw

    cells(p, "particle_1", 10, 1, 16, 16, dot(16, fire, 2.4, .9))
    cells(p, "particle_2", 5, 1, 16, 16, dot(16, fire, 4.6, 1.2))
    cells(p, "particle_3", 10, 1, 8, 8, dot(8, BLUE, 3, .9))
    cells(p, "particle_fire", 16, 2, 4, 4, dot(4, fire, 2, .9, True))
    cells(p, "particle_fire2", 16, 2, 8, 8, dot(8, fire, 3.4, 1.2, True))
    cells(p, "particle_green", 16, 2, 4, 4, dot(4, GREEN, 2, .9, True))
    cells(p, "particle_yellow", 1, 32, 1, 1, dot(1, fire, 1, 1, True))

    def streak(codes, power):
        colors = tones(p, codes)

        def draw(i, t):
            x, y = grid(5, 20)
            tail = 9 - 13 * (1 - t * .45)
            along = np.clip((x - tail) / (9 - tail), 0, 1)
            mask = (x > tail) & (x < 9) & (np.abs(y) < .4 + 1.2 * along * (1 - t * .5))
            fades = along if p.name in ("military", "toys") else np.where(along > .4, 1, .6)
            return shade(along, colors), mask * fades * power * (1 - t * .5)
        return draw

    cells(p, "particle_trace", 1, 4, 20, 5, streak(fire[1:], 1))
    cells(p, "particle_trace2", 1, 4, 20, 5, streak([heat["trail"]] * 2, .4))


def comet(h, w, head, y0, tail, radius):
    x, y = np.mgrid[0:h, 0:w][::-1]
    x, y = x + .5 - head, y + .5 - y0
    along = np.clip(-x / tail, 0, 1)
    back = 1 - np.hypot(np.maximum(x, 0), y) / np.maximum(radius * (1 - along) ** .8, .01)
    return np.where(x > -tail, back, -1) * (1 - .5 * along)


def flashes(p):
    fire = HEAT[p.name]["fire"]

    def muzzle(h, lengths, radius):
        def draw(i, t):
            field = comet(h, 64, 10, h / 2, 9, radius[i])
            x, y = np.mgrid[0:h, 0:64][::-1]
            along = np.clip((x + .5 - 8) / lengths[i], 0, 1)
            jet = np.where(x > 7, 1 - np.abs(y + .5 - h / 2) / np.maximum(radius[i] * (1 - along) ** .7, .01), -1)
            return blaze(p, np.maximum(field, jet * (1 - .55 * along)), fire)
        return draw

    cells(p, "particle_fire3", 1, 4, 64, 16, muzzle(16, (18, 34, 38, 14), (5.5, 6, 5, 3)))
    cells(p, "particle_fire4", 2, 2, 64, 32, muzzle(32, (26, 48, 52, 20), (7, 8.5, 7, 4)))

    field = np.maximum(comet(32, 64, 40, 9, 12, 4), comet(32, 64, 40, 23, 12, 4))
    x, y = np.mgrid[0:32, 0:64][::-1]
    along = np.clip((x + .5 - 36) / 26, 0, 1)
    jet = np.where(x > 35, 1 - np.abs(y + .5 - 16) / np.maximum(9 * (1 - along) ** .8, .01), -1)
    p.write("particle_gaussfire", *blaze(p, np.maximum(field, jet), BLUE))

    x, y = grid(48, 48)
    field = np.maximum(burst(p, 48, 7.5, .35, waves(p, .08)), -1)
    field = np.roll(field, 15, 1)
    p.write("particle_plazma_fire", *blaze(p, field, GREEN))
    p.write("particle_gausshit", *blaze(p, 1 - np.hypot(*np.array(grid(8, 12)) / np.array([5.4, 3.4])[:, None, None]), BLUE))

    for name, codes in (("particle_gauss1", BLUE), ("particle_gauss2", fire)):
        colors = tones(p, codes)
        c, a = np.zeros((7, 16, 3)), np.zeros((7, 16))
        c[2:5], a[2:5] = colors[1], 1
        c[3] = colors[3]
        for row in (1, 5):
            c[row], a[row] = (p.color("ink"), 1) if p.name == "comic" else (colors[0], .45)
        p.write(name, c, a)


def shots(p):
    fire = HEAT[p.name]["fire"]
    c, a = blaze(p, comet(16, 64, 52, 8, 34, 5.6), GREEN)
    p.write("projectile_plazma", c, a)

    base = waves(p, .05)

    def orb(i, t):
        x, y = grid(128, 128)
        r, angle = np.hypot(x, y), np.arctan2(y, x)
        turned = [(n, d, turn + i * np.pi / 2) for n, d, turn in base]
        wide = 19 * (1 + sum(d * np.cos(angle * n + turn) for n, d, turn in turned))
        c, a = blaze(p, 1 - r / wide, GREEN)
        rays = 34 + 12 * np.cos(angle * 9 + i * np.pi / 2)
        halo = (r < rays) & (a == 0) if p.name != "military" else a < 1
        power = np.clip(1 - r / rays, 0, 1) if p.name in ("military", "toys") else np.where(r < rays * .75, .4, .22)
        c[halo], a[halo] = tones(p, GREEN)[1], np.maximum(a, power * (.7 if p.name in ("military", "toys") else 1))[halo]
        return c, a

    cells(p, "projectile_bfg", 2, 2, 128, 128, orb)

    def flame(i, t):
        return blaze(p, burst(p, 64, 28, .3 + .1 * i, waves(p, .12), .1), fire)

    cells(p, "projectile_fire", 2, 2, 64, 64, flame)
    c, a = np.zeros((4, 4, 3)), np.zeros((4, 4))
    a[:, 1:3] = a[1:3, :] = 1
    c[:] = tones(p, YELLOW)[1]
    c[1:3, 1:3] = 255
    p.write("projectile_ac", c, a)


def fields(p):
    colors = tones(p, BLUE)

    def shield(i, t):
        x, y = grid(56, 56)
        far = (np.abs(x) ** 5 + np.abs(y) ** 5) ** .2
        turn = np.mod(np.arctan2(y, x) / (2 * np.pi) * 2 - i / 16, 1)
        lit = np.clip(1 - np.abs(turn - .5) * 4, 0, 1)
        line = np.abs(far - 23) < 1.2
        c = np.broadcast_to(colors[1], (56, 56, 3)).copy()
        a = np.where(far < 23, .1, 0.)
        near = np.abs(far - 23) < 2.4
        if p.name == "military":
            a = np.maximum(a, np.clip(1 - np.abs(far - 23) / 4, 0, 1) * .75)
        else:
            a[near] = .45
            if p.name == "comic":
                c[near], a[near] = p.color("ink"), .9
        c[line], a[line] = shade(.35 + lit * .65, colors, 0 if p.name in ("military", "toys") else 3)[line], 1
        if p.name == "toys":
            gloss = ((x + 9) / 7) ** 2 + ((y + 15) / 2.6) ** 2 < 1
            c[gloss], a[gloss] = 255, .5
        return c, a

    cells(p, "shield", 4, 4, 56, 56, shield)

    x, y = grid(64, 64)
    r = np.hypot(x, y)
    fire = tones(p, HEAT[p.name]["fire"])
    c = np.broadcast_to(fire[1], (64, 64, 3)).copy()
    a = np.where(r < 27, .12, 0.)
    for ring, power in ((14, .4), (20, .34), (26, .42)):
        near = np.abs(r - ring) < 1.1
        if p.name == "military":
            a = np.maximum(a, np.clip(1 - np.abs(r - ring) / 3, 0, 1) * power)
        else:
            a[near], c[near] = power + .08, fire[2]
    p.write("booster", c, a)

    height = np.zeros(256)
    if p.name in ("arcade", "comic", "paper"):
        at = np.linspace(0, 256, 17)
        points = np.where(np.arange(17) % 2, 1, -1) * p.random.uniform(2, 8, 17)
        points[-1] = points[0]
        height = np.interp(np.arange(256) + .5, at, points)
    else:
        for n, depth in ((3, 3), (7, 2.5), (13, 1.6), (23, .9)):
            height += depth * np.sin(np.arange(256) / 256 * 2 * np.pi * n + p.random.uniform(0, 6.28))
    y = np.mgrid[0:32, 0:256][0] + .5 - 16
    slope = np.abs(np.roll(height, -1) - height)
    far = np.maximum(np.abs(y - height) - slope / 2, 0)
    c = np.where((far < 1)[..., None], colors[3], colors[1])
    a = np.clip(1.5 - far / 3.2, 0, 1) * .9 if p.name in ("military", "toys") else np.where(far < 2.2, 1., 0.)
    if p.name == "comic":
        edge = (far >= 2.2) & (far < 3.6)
        c[edge], a[edge] = p.color("ink"), 1
    p.write("lightning", c, a)

    t = Art(p, 16, 16)
    t.solid(t.box(-6, -4, 3, 4), DARK, bevel=1)
    t.solid(t.poly([(3, -4), (6, -5), (6, 4.9), (3, 4)], False), STEEL, bevel=1)
    t.fill(t.box(5, -3, 7, 3), "ffe98a")
    t.save("spotlight")


def signs(p):
    ink = p.color("ink")
    for name, codes in (("indicator_health", ["e5281e", "f0b820", "46c83c"]), ("indicator_fuel", ["e5281e", "f0b820", "f0b820"]),
                        ("indicator_ammo", ["2f8fe0", "2f8fe0"])):
        old = classic(name)
        h, w = old.shape[:2]
        steps = 0 if p.name in ("military", "toys") else 12
        line = shade(np.arange(w) / (w - 1), tones(p, codes), steps)
        c = np.broadcast_to(line, (h, w, 3)).copy()
        c[1] = np.clip(c[1] * 1.15 + 30, 0, 255)
        c[h - 2] *= .75
        a = np.ones((h, w))
        c[0], c[h - 1] = ink, ink
        a[0] = a[h - 1] = .85
        p.write(name, c, a)

    accents = {"arcade": "ffd93a", "military": "d8c88a", "comic": "ffe23a", "paper": "fff6e2", "toys": "ffd23a"}
    for name, cols, rows, code in (("font_digits_green", 5, 4, "46d83c"), ("font_digits_red", 5, 4, "f0382c"),
                                   ("font_default", 20, 12, accents[p.name])):
        old = classic(name)
        mask = old[..., 3] > 100
        light = lum(old)
        h, w = mask.shape
        body = mask & (light > 45)
        y = np.mgrid[0:h, 0:w][0] % (h // rows) / (h // rows)
        top, bottom = np.clip(tones(p, [code])[0] * 1.1 + 25, 0, 255), tones(p, [code])[0] * .78
        c = np.broadcast_to(ink, (h, w, 3)).copy()
        if p.name in ("comic", "arcade"):
            full = np.where((y < .5)[..., None], top, bottom)
        else:
            full = top + (bottom - top) * y[..., None]
        c[body] = full[body]
        p.write(name, c, np.where(body, 1, old[..., 3] / 255))


def wear(p):
    size, looks = 16, 4
    color, alpha = np.zeros((3 * size, looks * size, 3)), np.zeros((3 * size, looks * size))
    y, x = np.mgrid[0:size, 0:size]
    under, rim = p.color("under"), p.color("rim")
    for i in range(looks):
        c, a = np.zeros((size, size, 3)), np.zeros((size, size))
        length, row = 7 + 2 * i, 7
        for k in range(length):
            row += int(p.random.integers(-1, 2)) if k % 3 == 2 else 0
            col = (size - length) // 2 + k
            c[row, col], a[row, col] = rim if p.name == "comic" else under, 1
            c[row + 1, col], a[row + 1, col] = rim, .75
        color[:size, i * size:(i + 1) * size], alpha[:size, i * size:(i + 1) * size] = c, a

        angle = np.arctan2(y - 7.5, x - 7.5)
        radius = 3.2 + i * .5 + sum(p.random.uniform(.3, .9) * np.cos(angle * n + p.random.uniform(0, 6)) for n in (2, 3, 5))
        spot = np.hypot(x - 7.5, y - 7.5) < radius
        c = np.where((spot & shrink(spot))[..., None], under, rim)
        part = np.s_[size:2 * size, i * size:(i + 1) * size]
        color[part], alpha[part] = c, grow(spot) * .95

        burnt = np.clip(1 - np.hypot(x - 7.5, y - 7.5) / (5.2 + i * .8), 0, 1)
        if p.name == "comic":
            burnt = ((x + y) % 2 == 0) * (burnt > .12) * .9 + (burnt > .55) * .3
        else:
            burnt = burnt * .95 * (.75 + .5 * p.random.random((size, size)))
        part = np.s_[2 * size:, i * size:(i + 1) * size]
        color[part], alpha[part] = p.color("ink"), burnt
    p.write("wear", color, alpha)
    (p.out / "wear.lua").write_text("xframes = 4\nyframes = 3\n", newline="\n")

    y, x = np.mgrid[0:64, 0:64]
    side = np.maximum(abs(x - 31.5), abs(y - 31.5)) / 18
    cloud = p.noise(64, 64, 8) * .6 + p.noise(64, 64, 4) * .4
    p.write("wear_dust", np.broadcast_to(p.color("dust"), (64, 64, 3)), np.clip(cloud * 1.1 + side * .5 - .5, .12, .62))


def fonts(p):
    shutil.copyfile(CLASSIC / "font_small.tga", p.out / "font_small.tga")
    meta = (CLASSIC / "font_small.lua").read_text().rstrip()
    (p.out / "font_small.lua").write_text(f"{meta}\nshadow = true\n", newline="\n")


def main():
    for name in sys.argv[1:] or THEMES:
        p = Painter(name)
        for draw in (tanks, weapons, turrets, items, concrete, bricks, crates, nature, floor, explosions, smoke, scorch, sparks, flashes, shots,
                     fields, signs, wear, fonts):
            draw(p)


main()
