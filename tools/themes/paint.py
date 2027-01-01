import pathlib
import shutil
import struct
import subprocess
from concurrent.futures import ProcessPoolExecutor

import numpy as np
from PIL import Image, ImageDraw, ImageFont

ROOT = pathlib.Path(__file__).resolve().parents[2]
CLASSIC = ROOT / "data" / "sprites"
FOLDER = ROOT / "data" / "themes" / "military"
FINE = 6
DENSE = 2
LIGHT = np.array([-.46, -.62, .64]) / np.linalg.norm([-.46, -.62, .64])

PALETTE = dict(
    ink="0f0d0a", wall="8d887c", brick="694539", mortar="5b5247", crack="19130f", crate="7d5e38", rock="7b776b",
    under="8b8a84", rust="7a4524", dust="54452f", track="17130d")
STEEL, DARK, WHITE = "a3aab4", "4a4f59", "c6c5ba"
FIRE = ["7a2c10", "e8661a", "ffb634", "fff0c0"]
GREEN = ["0f7a2a", "22c544", "8cf77a", "f2ffe8"]
BLUE = ["2a49d8", "3f9cf5", "9fe2ff", "ffffff"]
YELLOW = ["b87a10", "f0b820", "ffe95a", "fffce0"]

GAUSS_CELLS = (-8, -5, -2, 1)
GAUSS_COILS = (-10, -4, 2, 8, 14)

random = np.random.default_rng(7)


def rgb(code):
    return np.array([int(code[i:i + 2], 16) for i in (0, 2, 4)], float)


def lum(pixels):
    return pixels[..., :3] @ [.3, .59, .11]


def paint(code):
    if code in PALETTE:
        return rgb(PALETTE[code])
    c = rgb(code)
    gray = lum(c)
    return np.clip((gray + (c - gray) * .78) * .92 + np.array([4, 2, -4]), 0, 255)


def shrink(mask):
    q = np.pad(mask, 1)
    return mask & q[:-2, 1:-1] & q[2:, 1:-1] & q[1:-1, :-2] & q[1:-1, 2:]


def grow(mask):
    q = np.pad(mask, 1)
    return mask | q[:-2, 1:-1] | q[2:, 1:-1] | q[1:-1, :-2] | q[1:-1, 2:]


def torn_edge(mask):
    q = np.pad(mask, 1, mode="edge")
    return mask & ~(q[:-2, 1:-1] & q[2:, 1:-1] & q[1:-1, :-2] & q[1:-1, 2:])


def blur(field, radius, wrap=False):
    size = max(1, int(round(radius)))
    for axis in (0, 1):
        for _ in range(3):
            pad = [(0, 0)] * field.ndim
            pad[axis] = (size + 1, size)
            total = np.cumsum(np.pad(field, pad, mode="wrap" if wrap else "edge"), axis)
            width = 2 * size + 1
            low = [slice(None)] * field.ndim
            high = list(low)
            high[axis], low[axis] = slice(width, None), slice(None, -width)
            field = (total[tuple(high)] - total[tuple(low)]) / width
    return field


def noise(h, w, cell):
    z = random.random((max(1, h // cell), max(1, w // cell)))
    z = np.pad(z, 2, mode="wrap")
    big = Image.fromarray((z * 255).astype(np.uint8)).resize((z.shape[1] * cell, z.shape[0] * cell), Image.BICUBIC)
    return np.asarray(big)[2 * cell:2 * cell + h, 2 * cell:2 * cell + w] / 255


def cloudy(h, w, cell, layers=4):
    total, power = np.zeros((h, w)), 0
    for i in range(layers):
        if cell >> i < 1:
            break
        total += noise(h, w, cell >> i) * .55 ** i
        power += .55 ** i
    return total / power


def smooth(value, lo, hi):
    t = np.clip((value - lo) / (hi - lo), 0, 1)
    return t * t * (3 - 2 * t)


def lit(height, scale=1., wrap=False):
    if wrap:
        dx = (np.roll(height, -1, 1) - np.roll(height, 1, 1)) * scale / 2
        dy = (np.roll(height, -1, 0) - np.roll(height, 1, 0)) * scale / 2
    else:
        dy, dx = np.gradient(height * scale)
    size = np.sqrt(dx * dx + dy * dy + 1)
    toward = (-dx * LIGHT[0] - dy * LIGHT[1] + LIGHT[2]) / size
    half = LIGHT + np.array([0, 0, 1])
    half /= np.linalg.norm(half)
    shine = np.clip((-dx * half[0] - dy * half[1] + half[2]) / size, 0, 1) ** 40
    return np.clip(toward / LIGHT[2], 0, 2), shine


def shade(value, codes):
    colors = np.array([rgb(c) if isinstance(c, str) else c for c in codes])
    at = np.linspace(0, 1, len(colors))
    return np.stack([np.interp(np.clip(value, 0, 1), at, colors[:, i]) for i in range(3)], -1)


described, dense_ones = {}, set()


def crisp(color, alpha, amount=.75):
    def near(field):
        field = np.pad(field, [(1, 1), (1, 1)] + [(0, 0)] * (field.ndim - 2), mode="edge")
        field = field[:-2] + 2 * field[1:-1] + field[2:]
        return field[:, :-2] + 2 * field[:, 1:-1] + field[:, 2:]

    around = near(np.clip(color, 0, 255) * alpha[..., None]) / np.maximum(near(alpha), .01)[..., None]
    return np.clip(color, 0, 255) + (np.clip(color, 0, 255) - around) * amount


def write(name, color, alpha, emission=0., folder=FOLDER, dense=False):
    if dense:
        dense_ones.add((folder, name))
        color = crisp(color, alpha.astype(float))
    h, w = alpha.shape
    a = np.clip(alpha.astype(float), 0, 1)
    pixels = np.zeros((h, w, 4), np.uint8)
    pixels[..., :3] = (np.clip(color, 0, 255) * a[..., None]).round()[..., ::-1]
    pixels[..., 3] = (a * (1 - np.clip(emission, 0, 1)) * 255).round()
    file = folder / f"{name}.tga"
    file.parent.mkdir(parents=True, exist_ok=True)
    header = struct.pack("<BBBHHBHHHHBB", 0, 0, 2, 0, 0, 0, 0, 0, w, h, 32, 8)
    file.write_bytes(header + pixels[::-1].tobytes())


def relief(name, height, alpha, small=None, **meta):
    down, right = np.gradient(height)
    size = np.sqrt(down * down + right * right + 1)
    color = np.stack([.5 - right / size / 2, .5 - down / size / 2, np.ones(size.shape)], -1) * 255
    a = alpha.astype(float)
    if small:
        solid = reduced(a, small)
        color = reduced(color * a[..., None], small) / np.maximum(solid, 1e-4)[..., None]
        a = solid
    write("relief/" + name, color, a)
    describe("relief/" + name, **{"xscale": 1 / DENSE, "yscale": 1 / DENSE, **meta})


def describe(name, folder=FOLDER, **meta):
    described[folder, name] = meta


def classic_meta(name):
    file = CLASSIC / f"{name}.lua"
    lines = file.read_text().splitlines() if file.exists() else []
    return dict([part.strip() for part in line.split("=", 1)] for line in lines if "=" in line)


def save_descriptions():
    for folder, name in described.keys() | dense_ones:
        meta = dict(described.get((folder, name)) or classic_meta(name))
        if (folder, name) in dense_ones:
            for axis in "xy":
                meta[f"{axis}scale"] = float(meta.get(f"{axis}scale", 1)) / DENSE
                if f"{axis}pivot" in meta:
                    meta[f"{axis}pivot"] = float(meta[f"{axis}pivot"]) * DENSE
        text = "".join(f"{key} = {str(value).lower() if isinstance(value, bool) else value}\n" for key, value in meta.items())
        (folder / f"{name}.lua").write_text(text, newline="\n")


def classic(name):
    return np.asarray(Image.open(CLASSIC / f"{name}.tga").convert("RGBA")).astype(float)


def grid(h, w):
    y, x = np.mgrid[0:h, 0:w]
    return x + .5 - w / 2, y + .5 - h / 2


def reduced(field, k=FINE // DENSE):
    h, w = field.shape[0] // k, field.shape[1] // k
    return field.reshape(h, k, w, k, *field.shape[2:]).mean((1, 3))


class Art:
    def __init__(self, p, w, h):
        self.w, self.h = w, h
        size = (h * FINE, w * FINE)
        self.c, self.a = np.zeros((*size, 3)), np.zeros(size, bool)
        self.up, self.light = np.zeros(size), np.zeros(size, bool)

    def poly(self, points, mirror=True):
        im = Image.new("L", (self.w * FINE, self.h * FINE))
        ImageDraw.Draw(im).polygon(
            [((self.w / 2 + x) * FINE - .5, (self.h / 2 + y) * FINE - .5) for x, y in points], fill=255)
        mask = np.asarray(im) > 127
        return mask | mask[::-1] if mirror else mask

    def box(self, x0, y0, x1, y1, mirror=True):
        mask = np.zeros_like(self.a)
        left, right = (int(round((self.w / 2 + x) * FINE)) for x in (x0, x1))
        top, bottom = (int(round((self.h / 2 + y) * FINE)) for y in (y0, y1))
        mask[max(0, top):max(0, bottom), max(0, left):max(0, right)] = True
        return mask | mask[::-1] if mirror else mask

    def disc(self, x, y, r, mirror=True):
        xx, yy = grid(*self.a.shape)
        mask = (xx / FINE - x) ** 2 + (yy / FINE - y) ** 2 <= r * r
        return mask | mask[::-1] if mirror else mask

    def fill(self, mask, color):
        c = paint(color) if isinstance(color, str) else color
        self.c[mask] = c
        self.a |= mask
        code = rgb(color) if isinstance(color, str) and color not in PALETTE else np.zeros(3)
        self.light[mask] = code.max() > 215 and code.max() - code.min() > 90

    def solid(self, mask, code, lo=.5, hi=1.3, bevel=2):
        if not mask.any():
            return
        self.fill(mask, code)
        self.light[mask] = False
        rounds = int(bevel * FINE * .75)
        depth, inner = np.zeros_like(self.up), mask
        for _ in range(rounds):
            depth += inner
            inner = shrink(inner)
        t = depth / rounds
        base = np.percentile(self.up[mask], 80)
        self.up[mask] = (base + (.9 + .75 * bevel) * np.sqrt(np.clip(t * (2 - t), 0, 1)))[mask]

    def groove(self, mask, depth=.7):
        self.up[mask] -= depth
        self.c[mask] *= .62

    def line(self, x0, y0, x1, y1, width=.45, mirror=True):
        dx, dy = x1 - x0, y1 - y0
        size = max(np.hypot(dx, dy), .01)
        nx, ny = -dy / size * width / 2, dx / size * width / 2
        self.groove(self.poly([(x0 + nx, y0 + ny), (x1 + nx, y1 + ny), (x1 - nx, y1 - ny), (x0 - nx, y0 - ny)], mirror) & self.a)

    def rivets(self, spots, r=.55):
        for x, y in spots:
            self.solid(self.disc(x, y, r) & self.a, STEEL, bevel=.4)

    def tube(self, x0, x1, y0, y1, code, mirror=False):
        mask = self.box(x0, y0, x1, y1, mirror)
        self.fill(mask, code)
        self.light[mask] = False
        _, yy = grid(*self.a.shape)
        yy = yy / FINE
        mid, half = (y0 + y1) / 2, (y1 - y0) / 2
        away = np.abs(yy - mid)
        if mirror:
            away = np.minimum(away, np.abs(yy + mid))
        self.up[mask] = (3 + half * np.sqrt(np.clip(1 - (away / half) ** 2, 0, 1)))[mask]

    def render(self, wear=1., field=0):
        h, w = self.a.shape
        up = blur(self.up, 1.4)
        bright, shine = lit(up, FINE * .42)
        low = np.clip((blur(self.up, FINE * 1.1) - up) * .42, 0, .6)
        ridge = np.clip(up - blur(self.up, FINE * .6), 0, 1)
        patches, grain = cloudy(h, w, 48), noise(h, w, 2)
        tone = self.c * (.86 + .28 * patches)[..., None] * (.95 + .1 * grain)[..., None]
        chipped = smooth(ridge * 2.1 + (patches - .5) * 1.5 + (grain - .5) * .5, .62, .8) * .75 * wear
        tone += (paint("under") - tone) * chipped[..., None]
        dirt = np.clip(low * 1.3 + smooth(cloudy(h, w, 24), .56, .8) * .3, 0, .72) * wear
        tone += (paint("dust") * .8 - tone) * dirt[..., None]
        if field:
            tone = self.battered(tone, field)
        c = tone * (.36 + .7 * bright)[..., None] * (1 - low)[..., None] + (shine * 80)[..., None]
        glowing = self.light
        c[glowing] = self.c[glowing] * 1.02
        halo = blur(glowing.astype(float), FINE * .8)
        c += halo[..., None] * blur(self.c * glowing[..., None], FINE * .8) * .4
        solid = self.a.astype(float)
        rim = np.clip(blur(solid, FINE * .3) * 2.6, 0, 1) * (1 - solid)
        alpha = np.maximum(solid, rim * .82)
        color = c * solid[..., None] + paint("ink") * (1 - solid)[..., None]
        a = reduced(alpha)
        return np.clip(reduced(color * alpha[..., None]) / np.maximum(a, 1e-4)[..., None], 0, 255), a

    def battered(self, tone, field):
        h, w = self.a.shape
        tone = tone + (lum(tone)[..., None] - tone) * .1 * field
        im = Image.new("L", (w, h))
        draw = ImageDraw.Draw(im)
        for _ in range(int(h * w / 2600 * field)):
            x, y, turn, long = random.uniform(0, w), random.uniform(0, h), random.normal(0, .5), random.uniform(4, 22)
            draw.line([(x, y), (x + np.cos(turn) * long, y + np.sin(turn) * long)], fill=int(random.uniform(90, 200)), width=int(random.integers(1, 3)))
        tone = tone + (paint("under") * 1.15 - tone) * (np.asarray(im) / 255 * .8)[..., None]
        rust = smooth(cloudy(h, w, 30), .62, .78) * .5 * field
        tone = tone + (paint("rust") - tone) * rust[..., None]
        outer = 1 - blur(self.a.astype(float), FINE * 3.4)
        dust = np.clip(smooth(cloudy(h, w, 42), .45, .75) * .42 + smooth(outer, .1, .6) * .42, 0, .6) * field
        return tone + (np.array([112, 95, 68.]) - tone) * dust[..., None]

    def save(self, name, wear=1.):
        field = 1 if name.startswith("skin/") else .35 if name.startswith(("weap_", "launcher", "turret_")) else 0
        write(name, *self.render(wear, field), dense=True)
        if name.startswith(("skin/", "weap_", "turret_", "crate", "launcher")):
            relief(name, blur(self.up, 1.4) * FINE * .42, self.a, FINE // DENSE)


def cells(name, cols, rows, w, h, draw):
    frames = [draw(i, i / max(1, cols * rows - 1)) for i in range(cols * rows)]
    dense = frames[0][1].shape[0] == h * DENSE
    if dense:
        w, h = w * DENSE, h * DENSE
    color, alpha, glow = np.zeros((rows * h, cols * w, 3)), np.zeros((rows * h, cols * w)), np.zeros((rows * h, cols * w))
    for i, (c, a, *e) in enumerate(frames):
        part = np.s_[i // cols * h:(i // cols + 1) * h, i % cols * w:(i % cols + 1) * w]
        color[part], alpha[part], glow[part] = c, a, e[0] if e else 0
    write(name, color, alpha, glow, dense=dense)


def track(t, x0, x1, y0, y1, step=2.4):
    t.solid(t.box(x0, y0, x1, y1), "2b2c2c", bevel=1)
    x = x0 + .4
    while x < x1 - .8:
        t.solid(t.box(x, y0 + .3, min(x + step * .66, x1 - .2), y1 - .3), "54534e", bevel=.7)
        t.groove(t.box(x, (y0 + y1) / 2 - .5, min(x + step * .66, x1 - .2), (y0 + y1) / 2 + .5), .4)
        x += step


def ring(t):
    t.solid(t.disc(-1, 0, 7.4), "777c80", bevel=1.2)
    t.rivets([(-1 + 6.1 * np.cos(a), 6.1 * np.sin(a)) for a in np.linspace(.3, 2.84, 5)], .5)
    t.solid(t.disc(-1, 0, 4.6), "565b60", bevel=1)
    t.fill(t.disc(-1, 0, 2.8), "24272b")


def lamps(t, x, y):
    t.solid(t.disc(x, y, 1.5), DARK, bevel=.5)
    t.fill(t.disc(x + .3, y, .95), "ffe9a0")


def grille(t, x0, x1, y0, y1, step=1.6):
    t.solid(t.box(x0, y0, x1, y1, False), "24272a", bevel=.5)
    x = x0 + .5
    while x < x1 - .5:
        t.solid(t.box(x, y0 + .4, x + .7, y1 - .4, False), "666a6c", bevel=.35)
        x += step


def exhaust(t, x, y):
    t.tube(x - 3.4, x, y - 1.1, y + 1.1, "5a5147", True)
    t.fill(t.disc(x - 3.2, y, .7), "120f0d")


def tanks(p):
    hull = "2f74d8"
    t = Art(p, 64, 64)
    track(t, -18, -3, -18, -11)
    track(t, 1, 14, -17, -10)
    t.solid(t.poly([(-18, -18.4), (-9, -18.4), (-12, -11), (-18, -11)]), hull)
    t.solid(t.poly([(4, -17.4), (11, -17.4), (15, -10), (4, -10)]), hull)
    t.solid(t.poly([(-17, 0), (-17, -9), (-12, -13), (3, -12), (19, -3), (19, 0)]), hull, bevel=2.6)
    t.solid(t.poly([(6, 0), (6, -7), (16, -2), (16, 0)]), "8fc4f4", bevel=1.2)
    t.line(-6, -12, -6, -6)
    t.line(6, -10, 6, -7)
    t.fill(t.box(-5, -10.8, 2, -9.9), "d8ecff")
    grille(t, -15.6, -9.6, -5.5, 5.5)
    exhaust(t, -15, -7.8)
    t.rivets([(-10, -10.8), (-3.5, -8.6), (1.5, -8.6), (4, -4.8)])
    lamps(t, 13.4, -4.4)
    ring(t)
    t.save("skin/blue")

    hull = "cf3a2c"
    t = Art(p, 64, 64)
    track(t, -18, 18, -18, -11)
    t.solid(t.poly([(-18, 0), (-18, -12), (12, -12), (12, -6), (18, -6), (18, 0)]), hull, bevel=2.4)
    t.solid(t.box(-16, -18.4, -3, -10), hull)
    t.solid(t.box(2, -18.4, 15, -10), hull)
    t.line(-9.5, -18, -9.5, -11)
    t.line(8.5, -18, 8.5, -11)
    t.rivets([(-14.4, -16.6), (-4.6, -16.6), (3.6, -16.6), (13.4, -16.6), (-14.4, -11.8), (13.4, -11.8)])
    grille(t, -16.6, -10.6, -5, 5)
    exhaust(t, -14, -8)
    t.solid(t.poly([(8.4, 0), (8.4, -5), (11, -5), (14.4, 0)]), "e9d2c6", bevel=1)
    t.line(8, -11, 8, -6)
    lamps(t, 16, -4)
    ring(t)
    t.save("skin/red")

    hull = "dba21c"
    t = Art(p, 64, 64)
    track(t, -18, 18, -18, -9, step=3)
    t.solid(t.poly([(-15, 0), (-15, -5), (-11, -10.4), (9, -10.4), (15, -5), (15, 0)]), hull, bevel=2.6)
    t.solid(t.poly([(-18, -18.4), (-7, -18.4), (-9, -9), (-18, -9)]), hull)
    t.solid(t.poly([(6, -18.4), (18, -18.4), (18, -9), (8, -9)]), hull)
    for x in (-13.6, -10.2):
        t.fill(t.poly([(x, -2), (x + 1.8, -2), (x + 4.6, -8), (x + 2.8, -8)]) & t.a, "24201a")
    grille(t, -14, -9.4, -1.8, 1.8)
    t.line(-12.5, -18, -12.5, -10)
    t.line(12.5, -18, 12.5, -10)
    t.rivets([(-16.4, -16.6), (-9.4, -16.6), (8.4, -16.6), (16.2, -16.6), (4, -8.6), (-4, -8.6)])
    t.solid(t.poly([(9, 0), (9, -4), (10.4, -4), (13.4, -1), (13.4, 0)]), "3b342a", bevel=.8)
    lamps(t, 15.8, -11.4)
    ring(t)
    t.save("skin/yellow")

    hull = "62a244"
    t = Art(p, 64, 64)
    track(t, -16, 16, -18, -11)
    t.solid(t.disc(-10, -13, 5.2) | t.disc(10, -13, 5.2) | t.box(-10, -18.2, 10, -9), hull)
    t.solid(t.disc(0, 0, 14.2) | t.box(-18, -7, -2, 7), hull, bevel=3)
    t.solid(t.disc(0, 0, 11.4) & t.box(7.4, -8.6, 14, 8.6), "dbe6cb", bevel=1)
    grille(t, -17, -11.4, -4.6, 4.6)
    t.line(-10, -17.8, -10, -11)
    t.line(10, -17.8, 10, -11)
    t.rivets([(-5, -16.4), (0, -16.4), (5, -16.4), (-5, -10.6), (0, -11.6), (5, -10.6)])
    exhaust(t, -13.5, -8.4)
    lamps(t, 13, -12.4)
    ring(t)
    t.save("skin/neutral")

    t = Art(p, 64, 64)
    track(t, -18, 18, -18, -11)
    for x in (-17, -5, 7):
        t.solid(t.box(x, -18.4, x + 10, -11), "e4e6e6", bevel=1.4)
        t.rivets([(x + 1.6, -16.8), (x + 8.4, -16.8)], .5)
    t.solid(t.poly([(-18, 0), (-18, -12), (10, -12), (18, -8), (18, 0)]), "343a48", bevel=2.8)
    t.solid(t.box(-8, -13, 5, -8.4), "e4e6e6", bevel=1)
    t.solid(t.poly([(10, 0), (10, -9), (16, -6), (16, 0)]), "e4e6e6", bevel=1)
    grille(t, -16.4, -11, -7, 7)
    ring(t)
    t.solid(t.box(6.8, -7.4, 9.4, 7.4, False), DARK, bevel=.6)
    t.fill(t.box(7.2, -7, 9, -.3, False), "ff3a3a")
    t.fill(t.box(7.2, .3, 9, 7, False), "3aa0ff")
    lamps(t, 16.6, -5)
    t.save("skin/FBI Tank")


def weapons(p):
    t = Art(p, 44, 40)
    t.tube(-6, 15, -11, -7, STEEL, True)
    t.fill(t.box(12, -12, 15, -6), DARK)
    t.solid(t.box(-4, -6, 5, 6), DARK)
    t.solid(t.poly([(-9, -14), (3, -14), (5, -12), (5, -4), (-9, -4)]), STEEL)
    t.fill(t.box(-7, -12, -5, -6), "ffc52e")
    t.fill(t.box(-3, -12, -1, -6), "ffc52e")
    t.solid(t.disc(0, 0, 3), "ffc52e", bevel=1)
    t.save("weap_ac")
    describe("weap_ac", barrels=27)

    def launcher():
        t = Art(p, 32, 32)
        t.solid(t.box(-1, -12.6, 2, 12.6), DARK, bevel=1)
        for y in range(-10, 11, 4):
            t.solid(t.box(-10, y - .9, 5, y + .9, False), "3a3f38", bevel=.5)
        t.solid(t.box(-14, -13, -9, 13), STEEL, bevel=1.4)
        t.rivets([(-11.5, 4), (-11.5, 11)], .8)
        t.solid(t.box(-13, -1.6, -10, 1.6), "d8432c", bevel=.6)
        return t

    launcher().save("launcher")
    describe("launcher", seated=.72)
    classic_launcher()
    t = launcher()
    for y in range(-10, 11, 4):
        t.fill(t.box(-10, y - 2, -7, y + 2, False), "e8412f")
        t.tube(-9, 5, y - 1.4, y + 1.4, WHITE)
        t.fill(t.poly([(5, y - 1.4), (9, y), (5, y + 1.4)], False), "e8412f")
    t.save("weap_ak47")

    t = Art(p, 56, 32)
    for side in (1, -1):
        bfg_claw(t, side)
    bfg_body(t)
    t.save("weap_bfg")

    t = Art(p, 48, 32)
    t.tube(4, 21, -2, 2, STEEL)
    t.solid(t.box(18, -3, 22, 3), DARK, bevel=1)
    t.solid(t.poly([(-15, 0), (-15, -6), (-9, -10), (1, -10), (7, -4), (7, 0)]), WHITE, lo=.55, hi=1)
    t.solid(t.box(4, -4, 9, 4), DARK)
    t.solid(t.disc(-5, -4, 4, False), STEEL)
    t.fill(t.box(-13, 3, -3, 5, False), "ff8a2a")
    t.save("weap_cannon")
    describe("weap_cannon", barrels=33)

    t = Art(p, 48, 32)
    t.tube(-12, 22, -7.8, -4.2, "d2d3ca")
    for x in GAUSS_COILS:
        t.solid(t.box(x + .4, -9.8, x + 3.6, -2.2, False), STEEL, bevel=.8)
        t.fill(t.box(x + 1.2, -8, x + 2.8, -4, False), "3fb4f0")
    t.solid(t.poly([(-13, 1), (-10, -1.2), (2, -1.2), (6, 1.4), (6, 7), (3, 9.4), (-10, 9.4), (-13, 7)], False), WHITE, bevel=1.5)
    t.solid(t.box(-9, 2.2, 4, 6.8, False), DARK, bevel=.6)
    for left in GAUSS_CELLS:
        t.fill(t.box(left, 3.2, left + 2, 5.8, False), "3fb4f0")
    t.save("weap_gauss")
    gauss_glow()

    for name, barrels in (("weap_mg1", (-3, 0)), ("weap_mg2", (-4, -1, 2))):
        t = Art(p, 32, 16)
        for y in barrels:
            t.tube(0, 14, y, y + 2, STEEL)
        t.fill(t.box(9, -4, 11, 4), DARK)
        t.solid(t.poly([(-14, 0), (-14, -3), (-11, -5), (1, -5), (3, -3), (3, 0)]), WHITE, lo=.5, hi=1)
        t.fill(t.box(-8, -3, -6, 3), "ffc52e")
        t.save(name)
    describe("weap_mg2", barrels=19)
    minigun_spin()

    t = Art(p, 48, 24)
    for side in (1, -1):
        plasma_prong(t, side)
    plasma_body(t)
    t.save("weap_plazma")

    t = Art(p, 56, 40)
    for side in (1, -1):
        t.solid(t.poly([(-14, side * 3), (-9.6, side * 3), (-12, side * 15), (-15.6, side * 15)], False), DARK, bevel=1)
    t.tube(-17, -6, -18.6, -14, "d9722c", True)
    t.solid(t.poly([(-6, -18.6), (-2.4, -16.3), (-6, -14)]), STEEL, bevel=.8)
    t.solid(t.box(-18.6, -19, -16, -13.6), DARK, bevel=.6)
    t.solid(t.poly([(-19, 0), (-19, -3.6), (-14, -5), (4, -5), (10, -3), (10, 0)]), WHITE)
    t.solid(t.box(-21, -4.6, -18, 4.6), DARK, bevel=.8)
    for x in (-12.4, -9.4, -6.4):
        t.groove(t.box(x, -3.4, x + 1.2, 3.4), .8)
    t.solid(t.box(1, -5.6, 4, 5.6), DARK, bevel=.8)
    t.solid(t.poly([(9, 0), (9, -3.2), (26, -.5), (26, 0)]), "d2d3ca", bevel=1.4)
    t.save("weap_ram")
    describe("weap_ram", barrels=37)

    t = Art(p, 40, 24)
    t.solid((t.disc(-7, 0, 9.4) | t.box(-7, -9, 2, 9)) & t.box(-20, -12, 2, 12), "d9941f")
    t.fill(t.disc(-7, 0, 6.6) | t.box(-7, -5.6, 2, 5.6), "2a2e38")
    t.solid(t.box(-1, -9, 14, -5.8), WHITE, bevel=1)
    t.solid(t.box(10.6, -9.6, 14.4, -5.2), DARK, bevel=.6)
    t.solid(t.disc(-8, 0, 2.2), WHITE, bevel=1)
    t.save("weap_ripper")

    t = Art(p, 52, 32)
    t.solid(t.box(-17, -4, 4, 4), DARK, bevel=.8)
    t.solid(t.poly([(-1, -9), (4, -8), (8, -3.4), (8, 0), (4, 0), (-1, -4)]), DARK, bevel=1)
    t.tube(-18, -1, -12.2, -2.2, WHITE, True)
    t.solid(t.disc(-17.4, -7.2, 4.9), WHITE, bevel=2.2)
    t.solid(t.disc(-1.6, -7.2, 4.9), WHITE, bevel=2.2)
    t.tube(-13.6, -6.4, -12.2, -2.2, "c23a28", True)
    for x in (-15.4, -5.6):
        t.solid(t.box(x, -12.7, x + 1.5, -1.7), DARK, bevel=.5)
    t.solid(t.box(-23.4, -8.6, -21, -5.8), STEEL, bevel=.6)
    t.solid(t.box(1.6, -8.4, 4.4, -6), STEEL, bevel=.6)
    t.tube(5, 16, -2.3, 2.3, STEEL)
    t.solid(t.box(3, -4, 8, 4), WHITE, bevel=1)
    t.solid(t.poly([(13, 0), (13, -3), (18, -5), (18, 0)]), WHITE, bevel=1)
    t.solid(t.box(17, -5.4, 19.6, 5.4), DARK, bevel=.6)
    t.fill(t.box(19.2, -3.4, 21.4, 3.4), "ff8a2a")
    t.save("weap_zippo")
    describe("weap_zippo", nozzle=21)
    plasma_parts()
    bfg_parts()
    bfg_glow()


def sheet(name, folder, frames, dense):
    h, w = frames[0][1].shape
    rows = (len(frames) + 2) // 3
    color, alpha = np.zeros((h * rows, w * 3, 3)), np.zeros((h * rows, w * 3))
    for i, (c, a) in enumerate(frames):
        part = np.s_[i // 3 * h:(i // 3 + 1) * h, i % 3 * w:(i % 3 + 1) * w]
        color[part], alpha[part] = c, a
    write(name, color, alpha, folder=folder, dense=dense)
    describe(name, folder, xframes=3, yframes=rows)


def minigun_spin(barrels=6, steps=8):
    def bundle(y, turn, wide, thick):
        top, tone, bolt = np.full(y.shape, -np.inf), np.zeros(y.shape), np.zeros(y.shape)
        for i in range(barrels):
            angle = (i + turn) * 2 * np.pi / barrels
            side, deep = wide * np.sin(angle), wide * np.cos(angle)
            off = (y - side) / thick
            up = deep + thick * np.sqrt(np.clip(1 - off * off, 0, 1))
            seen = (np.abs(off) < 1) & (up > top)
            top[seen] = up[seen]
            tone[seen] = ((.34 + .33 * (deep / wide + 1)) * (1 - .3 * off - .5 * off * off))[seen]
            if deep > 0:
                bolt = np.maximum(bolt, (np.abs(y - side) < thick * .45) * deep / wide)
        return tone, top > -np.inf, bolt

    x, y = (v / FINE for v in grid(16 * FINE, 32 * FINE))
    frames = []
    for step in range(steps):
        tone, seen, bolt = bundle(y, step / steps, 2.85, 1.02)
        seen = seen & (x > 1) & (x < 14)
        c = paint(STEEL) * 1.25 * tone[..., None]
        c[x > 13.2] *= .45
        band = (x > 8.8) & (x < 11.2) & (np.abs(y) < 4.2)
        ring = .5 + .6 * np.sqrt(np.clip(1 - (y / 4.4) ** 2, 0, 1)) - .05 * y
        c = np.where(band[..., None], paint(DARK) * ring[..., None] * (1 - .35 * (np.abs(x - 10) > .9))[..., None], c)
        c = np.where((band & (np.abs(x - 10) < .6))[..., None], c + 95 * bolt[..., None], c)
        solid = (seen | band).astype(float)
        a = np.maximum(solid, np.clip(blur(solid, FINE * .3) * 2.6, 0, 1) * .82)
        c = np.where(solid[..., None] > 0, c, paint("ink"))
        small = reduced(a)
        frames.append((reduced(c * a[..., None]) / np.maximum(small, 1e-4)[..., None], small))
    hot = ((np.abs(y) < 3.9) & (x > 1) & (x < 14)) * (1 - .45 * (np.abs(y) / 3.9) ** 2)
    along = smooth(x, 2, 12) * (1 - .55 * ((x > 8.8) & (x < 11.2)))
    halo = np.clip(blur(((np.abs(y) < 3.9) & (x > 6) & (x < 14)).astype(float), FINE * 1.2), 0, 1) * .35
    frames.append((255, reduced(np.maximum(hot * along, halo * (x > 4)))))
    sheet("minigun_spin", FOLDER, frames, True)

    frames = []
    row, column = (np.arange(6 * 8) + .5) / 8 - 3, np.arange(32)
    for step in range(steps):
        tone, seen, _ = bundle(row, step / steps, 2.15, .85)
        tone = (tone * seen).reshape(6, 8).mean(1)
        c, a = np.zeros((16, 32, 3)), np.zeros((16, 32))
        for i, light in enumerate(tone):
            level = np.array([47, 47, 47.]) + (np.array([122, 124, 120.]) - 47) * np.clip(light * 1.5 - .25, 0, 1)
            c[5 + i, 18:31], a[5 + i, 18:30 + (light > .5)] = level, 1
            c[5 + i, 18] = level * .65
            c[5 + i, 26:28] = np.array([87, 106, 30]) * (.7 + .45 * light)
        frames.append((c, a))
    hot = np.zeros((16, 32))
    hot[5:11, 18:31] = smooth(column[18:31].astype(float), 18, 29) * np.array([.6, .85, 1, 1, .85, .6])[:, None]
    frames.append((255, hot))
    sheet("minigun_spin", CLASSIC, frames, False)


def plasma_body(t):
    t.solid(t.box(-4, -2.8, 9, 2.8), DARK, bevel=.8)
    t.fill(t.box(-1, -1.3, 7.6, 1.3), "4fd63e")
    t.fill(t.box(-1, -.5, 7.6, .5), "d8ffc0")
    t.solid(t.poly([(-16, 0), (-16, -4), (-12, -6.6), (-3, -6.6), (0, -4), (0, 0)]), WHITE, bevel=1.8)
    t.solid(t.disc(-8, 0, 3), DARK, bevel=.7)
    t.fill(t.disc(-8, 0, 1.8), "4fd63e")


def plasma_prong(t, side):
    points = ((-4, -9), (4, -11), (14, -10.4), (22, -6), (22, -4), (14, -6.8), (5, -6.8), (-1, -4.4))
    t.solid(t.poly([(x, y * side) for x, y in points], False), STEEL, bevel=1.2)
    top, bottom = sorted((-11 * side, -6.4 * side))
    t.solid(t.box(5, top, 7.4, bottom, False), DARK, bevel=.5)


def plasma_parts():
    def ball(h, w, k, x0, size):
        x, y = (v / k for v in grid(h * k, w * k))
        r = np.hypot((x - x0) * .8, y) / size
        return 255, np.clip(np.exp(-(r * 1.5) ** 2) + .35 * np.exp(-(r * .75) ** 2), 0, 1)

    body = Art(None, 48, 24)
    plasma_body(body)
    frames = [body.render(field=.35)]
    for side in (1, -1):
        prong = Art(None, 48, 24)
        plasma_prong(prong, side)
        frames.append(prong.render(field=.35))
    x, y = (v / FINE for v in grid(24 * FINE, 48 * FINE))
    frames.append((paint("12472a") * .5, reduced(((x > -1) & (x < 7.6) & (np.abs(y) < 1.3)).astype(float))))
    frames.append(ball(24, 48, DENSE, 18.5, 4))
    frames.append((0, np.zeros((24 * DENSE, 48 * DENSE))))
    sheet("plasma_parts", FOLDER, frames, True)

    old = classic("weap_plazma")
    x, y = np.arange(48), np.arange(24)[:, None]
    solid = old[..., 3] / 255
    y = np.broadcast_to(y, solid.shape)
    upper, lower = ((d <= 5) | (d == 6) & ((x >= 24) & (x <= 29) | (x >= 44)) | (d == 7) & (x >= 43) for d in (y, np.where(y > 11, 24 - y, 9)))
    upper = upper & (y < 12)
    frames = [(old[..., :3], solid * ~(upper | lower)), (old[..., :3], solid * upper), (old[..., :3], solid * lower)]
    window = (old[..., 2] > old[..., 0] + 20) & (x >= 24) & (x <= 34) & (y >= 10) & (y <= 14)
    frames += [(old[..., :3] * .25, window.astype(float)), ball(24, 48, 1, 21.5, 3), (0, np.zeros((24, 48)))]
    sheet("plasma_parts", CLASSIC, frames, False)


def bfg_body(t):
    t.solid(t.box(-4, -4, 6, 4), DARK, bevel=.8)
    t.solid(t.poly([(-20, 0), (-20, -4.4), (-15, -7.4), (-4, -7.4), (1, -4.8), (1, 0)]), WHITE)
    t.solid(t.box(-15, -3.4, -2, 3.4), DARK, bevel=.8)
    t.fill(t.box(-13.4, -1.9, -3.6, 1.9), "4fd63e")
    t.fill(t.box(-13.4, -.8, -3.6, .8), "d8ffc0")


def bfg_claw(t, side):
    points = [(-4, 7), (4, 11.6), (14, 12.6), (22, 9), (25, 4.6), (20, 6.2), (13, 8.4), (6, 7), (1, 4.6)]
    t.solid(t.poly([(x, y * side) for x, y in points], False), STEEL, bevel=1.4)
    top, bottom = sorted((12.6 * side, 6.4 * side))
    t.solid(t.box(5, top, 8, bottom, False), DARK, bevel=.6)
    t.solid(t.disc(-.5, 6.6 * side, 2.2, False), DARK, bevel=.8)


def bfg_parts():
    frames = []
    for draw in (bfg_body, lambda t: bfg_claw(t, -1), lambda t: bfg_claw(t, 1)):
        part = Art(None, 56, 32)
        draw(part)
        frames.append(part.render(field=.35))
    sheet("bfg_parts", FOLDER, frames, True)


def bfg_glow():
    x, y = (v / FINE for v in grid(32 * FINE, 56 * FINE))

    def box(x0, y0, x1, y1):
        return (x > x0) & (x < x1) & (np.abs(y) > y0) & (np.abs(y) < y1)

    def shine(mask, soft=1.2):
        mask = mask.astype(float)
        return 255, reduced(np.maximum(mask * .8, np.clip(blur(mask, FINE * soft) * 1.4, 0, 1) * .5))

    window = box(-13.4, 0, -3.6, 1.9)
    frames = [shine(box(-13, 4.4, -5, 5.8)), shine(box(5, 6.4, 8, 12.6)), shine(box(13, 5.4, 25, 10.4) & (np.abs(y) < 14.6 - x * .4)), shine(window, 2),
              (paint("12472a") * .5, reduced(window.astype(float))), (0, np.zeros((32 * DENSE, 56 * DENSE)))]
    sheet("bfg_glow", FOLDER, frames, True)

    old = classic("weap_bfg")
    x, y = np.arange(48), np.arange(32)[:, None]
    solid, light = old[..., 3] > 0, np.clip(.3 + lum(old) / 255, 0, 1)
    fins = solid & ((y < 8) | (y > 23))
    blue = old[..., 2] > old[..., 0] + 30
    frames = [(255, light * mask) for mask in (fins & (x < 26), fins & (x > 26) & (x < 32), solid & (x > 32), blue & (x < 24))]
    frames += [(old[..., :3] * .3, (blue & (x < 24)).astype(float)), (0, np.zeros((32, 48)))]
    sheet("bfg_glow", CLASSIC, frames, False)


def gauss_glow():
    frames = []
    x, y = (v / FINE for v in grid(32 * FINE, 48 * FINE))
    for left in GAUSS_COILS:
        coil = (np.abs(x - left - 2) < 1.6) & (np.abs(y + 6) < 3.8)
        core = coil * (.62 + .38 * np.exp(-((y + 6) / 2.6) ** 2))
        halo = np.clip(blur(coil.astype(float), FINE * 1.3) * 1.5, 0, 1) * .55
        frames.append((255, reduced(np.maximum(core, halo))))
    for left in GAUSS_CELLS:
        deep = np.abs(np.stack([x - left - 1, (y - 4.5) / 1.3])).max(0)
        socket = paint(DARK) * np.where(deep < .5, .3, .75)[..., None]
        frames.append((reduced(socket), reduced((deep < 1).astype(float))))
    sheet("gauss_glow", FOLDER, frames, True)

    old, frames = classic("weap_gauss"), []
    column, row = np.arange(48), np.arange(32)[:, None]
    for left, right in ((5, 11), (14, 18), (21, 25), (28, 32), (35, 41)):
        coil = (column >= left) & (column <= right) & (row < 15) & (old[..., 3] > 0)
        frames.append((255, coil * np.clip(.35 + lum(old) / 255, 0, 1)))
    green = (old[..., 1] > old[..., 0] + 40) & (old[..., 1] > old[..., 2] + 40) & (row > 16)
    for cell in range(4):
        frames.append((old[..., :3] * .25, (green & (column == 24 + cell)).astype(float)))
    sheet("gauss_glow", CLASSIC, frames, False)


def classic_launcher():
    old = np.asarray(Image.open(CLASSIC / "weap_ak47.tga").convert("RGBA")).astype(float)
    new = np.zeros((32, 32, 4))
    plate = np.s_[:, :7]
    new[3:16][plate], new[16:29][plate] = old[4:17][plate], old[14:27][plate]
    rail = old[9, 7:27]
    for y in range(3, 28, 4):
        new[y, 7:27] = rail
        if y < 27:
            new[y + 1:y + 4, 7:25] = 26, 28, 26, 255
    alpha = new[..., 3] / 255
    write("launcher", new[..., :3] / np.maximum(alpha, .01)[..., None], alpha, folder=CLASSIC)


class Solid:
    def __init__(self, units=64, camera=150.):
        self.units, self.camera = units, camera
        n = units * FINE
        self.z, self.layer = np.full((n, n), -99.), np.zeros((n, n), int)
        self.normal, self.local = np.zeros((n, n, 3)), np.zeros((n, n, 3))
        self.c, self.edge, self.light = np.zeros((n, n, 3)), np.zeros((n, n), bool), np.zeros((n, n), bool)
        self.parts = 0

    def add(self, mesh, code, place=None, layer=0, light=False, decal=None, bare=True):
        points, normals, edges = mesh
        self.parts += 1
        local = points + self.parts * 7.3
        if place is not None:
            points, normals = points @ place[:3, :3].T + place[:3, 3], normals @ place[:3, :3].T
        n, eye = self.units * FINE, np.array([0, 0, self.camera])
        scale = self.camera / (self.camera - points[..., 2])
        flat = (points[..., :2] * scale[..., None] + self.units / 2) * FINE - .5
        faces = np.cross(points[:, 1] - points[:, 0], points[:, 2] - points[:, 0])
        side = (normals.mean(1) * faces).sum(-1)
        faces = np.where(side[:, None] < 0, -faces, faces)
        seen = np.where((faces * (eye - points.mean(1))).sum(-1) < 0, -1., 1.)
        color = paint(code) if isinstance(code, str) else code
        for p, d, m, u, sign, edge in zip(flat, points[..., 2], normals, local, seen, edges):
            x0, y0 = np.maximum(np.floor(p.min(0)).astype(int), 0)
            x1, y1 = np.minimum(np.ceil(p.max(0)).astype(int) + 1, n)
            (ax, ay), (bx, by), (cx, cy) = p
            area = (bx - ax) * (cy - ay) - (cx - ax) * (by - ay)
            if x0 >= x1 or y0 >= y1 or abs(area) < 1e-6:
                continue
            x, y = np.arange(x0, x1)[None], np.arange(y0, y1)[:, None]
            v = ((x - ax) * (cy - ay) - (cx - ax) * (y - ay)) / area
            w = ((bx - ax) * (y - ay) - (x - ax) * (by - ay)) / area
            part = np.s_[y0:y1, x0:x1]
            deep = d[0] + v * (d[1] - d[0]) + w * (d[2] - d[0])
            hit = (v >= -1e-4) & (w >= -1e-4) & (v + w <= 1.0001) & (deep > self.z[part])
            if not hit.any():
                continue
            v, w = v[hit][:, None], w[hit][:, None]
            at = u[0] + v * (u[1] - u[0]) + w * (u[2] - u[0])
            tone = np.broadcast_to(color, at.shape).copy()
            if decal:
                mask, other = decal(at - self.parts * 7.3)
                tone[mask] = paint(other)
            self.z[part][hit], self.layer[part][hit] = deep[hit], layer
            self.normal[part][hit] = (m[0] + v * (m[1] - m[0]) + w * (m[2] - m[0])) * sign
            self.local[part][hit], self.c[part][hit] = at, tone
            self.edge[part][hit], self.light[part][hit] = edge and bare, light

    def render(self, layer=None, wear=1.):
        a = self.z > -98
        normal = self.normal / np.maximum(np.linalg.norm(self.normal, axis=-1), 1e-6)[..., None]
        half = (LIGHT + [0, 0, 1]) / np.linalg.norm(LIGHT + [0, 0, 1])
        bright, shine = np.clip(normal @ LIGHT / LIGHT[2], 0, 2), np.clip(normal @ half, 0, 1) ** 34
        high = np.where(a, self.z, 0)
        low = np.clip((blur(np.maximum(high, -6), FINE * .8) - high) * .16, 0, .4) + np.clip((blur(np.maximum(high, -6), FINE * 2.4) - high) * .07, 0, .4)
        shade = np.zeros_like(high)
        for far in np.arange(.5, 9, .5):
            dx, dy = (int(round(far * v * FINE / .77)) for v in LIGHT[:2])
            shade = np.maximum(shade, np.clip((np.roll(high, (-dy, -dx), (0, 1)) - high - far * .83) * 1.2, 0, 1))
        shade = blur(shade, 2) * .5
        cloud, grain = SKIN
        row = ((self.local[..., 1] + self.local[..., 2]) * FINE).astype(int) % cloud.shape[0]
        column = ((self.local[..., 0] + self.local[..., 2] * .4) * FINE).astype(int) % cloud.shape[1]
        patch, grit = cloud[row, column], grain[row, column]
        tone = self.c * (.86 + .28 * patch)[..., None] * (.94 + .12 * grit)[..., None]
        chipped = self.edge * smooth(patch + (grit - .5) * .35, .42, .58) * .8 * wear
        tone += (paint("under") * 1.1 - tone) * chipped[..., None]
        rust = smooth(patch + (grit - .5) * .2, .66, .78) * .3 * wear
        tone += (paint("rust") - tone) * rust[..., None]
        dirt = np.clip(low * 1.1 + smooth(cloud[column, row], .55, .8) * .3, 0, .6) * wear
        tone += (paint("dust") * .8 - tone) * dirt[..., None]
        c = tone * (.3 + .74 * bright)[..., None] * ((1 - np.clip(low, 0, .7)) * (1 - shade))[..., None] + (shine * 62 * (1 - shade))[..., None]
        c *= (.1 + .9 * np.exp(np.minimum(high - 1, 0) / 17))[..., None]
        glowing = self.light & a
        c[glowing] = self.c[glowing] * 1.05
        halo = blur((glowing[..., None] * self.c).astype(float), FINE * .8)
        c += halo * .45
        solid = (a if layer is None else a & (self.layer == layer)).astype(float)
        rim = np.clip(blur(solid, FINE * .3) * 2.6, 0, 1) * (1 - solid) * (1 if layer is None else ~a | (high < .5))
        alpha = np.maximum(solid, rim * .82)
        color = c * solid[..., None] + paint("ink") * (1 - solid)[..., None]
        small = reduced(alpha)
        return np.clip(reduced(color * alpha[..., None]) / np.maximum(small, 1e-4)[..., None], 0, 255), small


SKIN = None


def skin_of_solids():
    global SKIN
    SKIN = cloudy(512, 512, 64, 5), noise(512, 512, 2)


def inset(loop, size):
    loop = np.asarray(loop, float)
    ahead, behind = np.roll(loop, -1, 0) - loop, loop - np.roll(loop, 1, 0)
    turn = np.sign(np.sum(loop[:, 0] * np.roll(loop[:, 1], -1) - np.roll(loop[:, 0], -1) * loop[:, 1]))
    inner = [np.stack([-v[:, 1], v[:, 0]], -1) / np.linalg.norm(v, axis=1)[:, None] * turn for v in (ahead, behind)]
    middle = inner[0] + inner[1]
    return loop + middle * size / np.maximum((middle * inner[0]).sum(1), .2)[:, None]


def skinned(loops, caps=(True, True), edges=(), round_=False):
    points, normals, rims = [], [], []
    for i, (low, high) in enumerate(zip(loops, loops[1:])):
        count = len(low)
        for j in range(count):
            k = (j + 1) % count
            quad = np.array([low[j], low[k], high[k], high[j]])
            flat = np.cross(quad[1] - quad[0], quad[3] - quad[0]) + np.cross(quad[2] - quad[1], quad[0] - quad[1])
            if np.linalg.norm(flat) < 1e-9:
                flat = np.cross(quad[2] - quad[0], quad[3] - quad[1])
            flat = flat / max(np.linalg.norm(flat), 1e-9)
            bent = [flat] * 4
            if round_:
                mid = [loops[i + n // 2].mean(0) for n in (0, 0, 2, 2)]
                along = flat @ np.array([1, 0, 0])
                away = [q - m for q, m in zip(quad, mid)]
                bent = [v / max(np.linalg.norm(v), 1e-9) * np.sqrt(max(0, 1 - along * along)) for v in away]
                outward = 1 if flat @ (quad.mean(0) - (mid[0] + mid[2]) / 2) >= 0 else -1
                bent = [v + [along * outward, 0, 0] if np.linalg.norm(v) else flat for v in bent]
            for tri in ((0, 1, 2), (0, 2, 3)):
                points.append(quad[list(tri)])
                normals.append(np.array([bent[n] for n in tri]))
                rims.append(i in edges)
    for cap, loop, way in zip(caps, (loops[0], loops[-1]), (loops[0].mean(0) - loops[1].mean(0), loops[-1].mean(0) - loops[-2].mean(0))):
        if cap:
            middle = loop.mean(0)
            flat = np.cross(loop - middle, np.roll(loop, -1, 0) - middle).sum(0)
            way = flat / max(np.linalg.norm(flat), 1e-9) * (1 if flat @ way >= 0 else -1)
            for j in range(len(loop)):
                points.append(np.array([middle, loop[j], loop[(j + 1) % len(loop)]]))
                normals.append(np.array([way] * 3))
                rims.append(False)
    return np.array(points), np.array(normals), rims


def prism(loop, z0, z1, bevel=.6, both=False):
    loop = np.asarray(loop, float)
    at = lambda ring, z: np.column_stack([ring, np.full(len(ring), z)])
    layers = [at(loop, z0), at(loop, z1 - bevel), at(inset(loop, bevel), z1)]
    if both:
        layers = [at(inset(loop, bevel), z0), at(loop, z0 + bevel)] + layers[1:]
    return skinned(layers, edges=(len(layers) - 2,) + ((0,) if both else ()))


def block(x0, y0, z0, x1, y1, z1, bevel=.5):
    return prism([(x0, y0), (x1, y0), (x1, y1), (x0, y1)], z0, z1, bevel)


def circle(r, count=32, x=0, y=0):
    turn = np.arange(count) * 2 * np.pi / count + np.pi / count
    return np.stack([x + r * np.cos(turn), y + r * np.sin(turn)], -1)


def lathe(profile, y=0., z=0., count=18):
    turn = np.arange(count) * 2 * np.pi / count
    loops = [np.stack([np.full(count, float(x)), y + r * np.cos(turn), z + r * np.sin(turn)], -1) for x, r in profile]
    return skinned(loops, round_=True)


def frame(outer, inner, z0, z1, bevel=.8, deep=None):
    at = lambda ring, z: np.column_stack([ring, np.full(len(ring), z)])
    layers = [at(np.asarray(outer, float), z0), at(np.asarray(outer, float), z1 - bevel), at(inset(outer, bevel), z1), at(np.asarray(inner, float), z1)]
    if deep is not None:
        layers.append(at(np.asarray(inner, float), deep))
    return skinned(layers, caps=(False, False), edges=(1,))


def moved(x=0., y=0., z=0.):
    place = np.eye(4)
    place[:3, 3] = x, y, z
    return place


def tilted(angle, x=0., z=0.):
    c, s = np.cos(angle), np.sin(angle)
    return moved(x, 0, z) @ np.array([[c, 0, -s, 0], [0, 1, 0, 0], [s, 0, c, 0], [0, 0, 0, 1]]) @ moved(-x, 0, -z)


TURRET, TURRET_DARK, BARREL, CONCRETE = "8a8f70", "4b5042", "aeb2b2", "7b776c"


def hazard(wide, middle=0.):
    def decal(at):
        near = np.abs(at[:, 0] - middle) < wide
        return near & ((at[:, 0] + at[:, 1]) % 4.4 < 2.2), "c79a2c"
    return decal


def machine_gun(s, place, layer, turn=0., barrels=None):
    barrels = layer if barrels is None else barrels
    s.add(prism(circle(8.8), 0, 1.4), "5c6061", place[0], layer)
    for side in (-1, 1):
        s.add(prism([(-7, side * 5.4), (2, side * 5.4), (2, side * 7.2), (-7, side * 7.2)][::side], 1, 9, .6), TURRET_DARK, place[0], layer)
    gun = place[1]
    s.add(prism([(-12, -3.6), (-9.5, -5), (1, -5), (3.5, -3.9), (3.5, 3.9), (1, 5), (-9.5, 5), (-12, 3.6)], 3.4, 11, 1.2), TURRET, gun, layer)
    s.add(block(-8.5, -2.2, 10.6, -1.5, 2.2, 12, .5), TURRET_DARK, gun, layer)
    for x in (-7.4, -5.2, -3):
        s.add(block(x, -1.6, 11.8, x + 1, 1.6, 12.4, .2), BARREL, gun, layer)
    s.add(block(-8, 4.8, 3, -.5, 10, 8.6, .7), "6f6a4a", gun, layer)
    s.add(lathe([(3, 0), (3, 4.3), (5.4, 4.3), (6, 3.7), (7.6, 3.7), (7.6, 0)], 0, 7.2, 24), TURRET_DARK, gun, layer)
    s.add(lathe([(7.4, 1), (26.6, 1)], 0, 7.2, 8), "2c3138", gun, barrels)
    for i in range(6):
        angle = (i + turn) * np.pi / 3
        y, z = 2.75 * np.cos(angle), 7.2 + 2.75 * np.sin(angle)
        s.add(lathe([(7, 1.05), (28, 1.05), (28, .6), (27, 0)], y, z, 10), BARREL, gun, barrels)
    for x in (14.4, 24):
        s.add(lathe([(x, 0), (x, 4), (x + .4, 4.3), (x + 1.5, 4.3), (x + 1.9, 4), (x + 1.9, 0)], 0, 7.2, 24), TURRET_DARK, gun, barrels)
        for i in range(6):
            angle = (i + turn) * np.pi / 3
            s.add(lathe([(x + .4, 0), (x + .4, .7), (x + 1.5, .7), (x + 1.5, 0)], 4 * np.cos(angle), 7.2 + 4 * np.sin(angle), 8), BARREL, gun, barrels)


RAILS, RAIL_COILS = (-7, 7), (-3.6, 1.2, 6, 10.8, 15.6)


def rail_gun(s, place, layer):
    s.add(prism(circle(9), 0, 1.4), "5c6061", place[0], layer)
    for side in (-1, 1):
        s.add(prism([(-7, side * 2.6), (1, side * 2.6), (1, side * 4.2), (-7, side * 4.2)][::side], 1, 9, .5), TURRET_DARK, place[0], layer)
    gun = place[1]
    s.add(prism([(-12, -3.4), (-9, -4.8), (4, -4.8), (9, -2.6), (9, 2.6), (4, 4.8), (-9, 4.8), (-12, 3.4)], 4.5, 10.5, 1.1), TURRET, gun, layer)
    s.add(block(-7.5, -2.5, 10, 3.5, 2.5, 10.8, .3), "2c3138", gun, layer)
    for x in (-6.8, -4.7, -2.6, -.5, 1.6):
        s.add(block(x, -2.1, 10.6, x + 1.2, 2.1, 11.6, .3), TURRET_DARK, gun, layer)
    for y in RAILS:
        s.add(lathe([(-13, 0), (-13, 2), (-11, 2.9), (-7, 2.9), (-6, 1.8), (20, 1.8), (20.6, 2.5), (22.6, 2.5), (22.6, 1.4), (27, .7), (27, 0)], y, 7.4), BARREL, gun, layer)
        for x in RAIL_COILS:
            s.add(lathe([(x, 1.6), (x, 3), (x + .8, 3.3), (x + 2, 3.3), (x + 2.8, 3), (x + 2.8, 1.6)], y, 7.4), TURRET_DARK, gun, layer)
            s.add(block(x + .8, y - .9, 10.3, x + 2, y + .9, 11, .15), "3fb4f0", gun, layer, light=True)
        s.add(block(-2, min(y, np.sign(y) * 4), 6, 1, max(y, np.sign(y) * 4), 8, .3), TURRET_DARK, gun, layer)


def cannon_turret(s, place, layer):
    gun = place[1]
    s.add(prism(circle(12), 0, 1.6), "5c6061", place[0], layer)
    s.add(prism([(-15, -5.5), (-11, -10.5), (3, -11), (11, -5), (11, 5), (3, 11), (-11, 10.5), (-15, 5.5)], 1.5, 10, 3), TURRET, gun, layer)
    s.add(prism([(-18, -6), (-13.5, -6), (-13.5, 6), (-18, 6)], 2, 7.5, .8), TURRET_DARK, gun, layer)
    s.add(prism([(7, -4.4), (13.4, -3), (13.4, 3), (7, 4.4)], 3, 9.4, 1.2), TURRET_DARK, gun, layer)
    s.add(lathe([(12, 0), (12, 2.3), (17, 2.1), (17.5, 2.9), (21.5, 2.9), (22, 1.9), (27, 1.8), (27, 2.9), (31, 2.9), (31, 1.3), (29, 0)], 0, 6.4), BARREL, gun, layer)
    s.add(prism(circle(3.9, 20, -4.4, 3.2), 9.6, 11.4, .7), TURRET_DARK, gun, layer)
    s.add(prism(circle(2.2, 16, -4.4, 3.2), 11.2, 11.9, .4), BARREL, gun, layer)
    s.add(block(-1.6, -7.2, 9.4, 3.4, -4.2, 11.6, .5), TURRET_DARK, gun, layer)
    s.add(block(2.6, -6.6, 9.9, 3.9, -4.8, 11.3, .2), "e2604a", gun, layer, light=True)
    for x in (-11, -9.2, -7.4):
        s.add(block(x, -6.8, 9.6, x + 1, -2.4, 10.5, .2), "2c3138", gun, layer)


def iris(s, place, layer, r, opened):
    turn, hole = .9 * opened, r * (.04 + .94 * opened)
    for i in range(8):
        a, b = i * np.pi / 4, (i + 1) * np.pi / 4
        blade = [(k * np.cos(v), k * np.sin(v)) for k, v in ((r, a), (r, b), (hole, b + .7 + turn), (hole, a + .7 + turn))]
        s.add(prism(blade, 0, 1 + .35 * (i % 2), .12), ("dfe4e4", "b0b6b7")[i % 2], place, layer)


def rocket_turret(s, place, layer, t=1.):
    gun = place[1]
    s.add(prism(circle(12.5), 0, 1.6), "5c6061", place[0], layer)
    low = np.array([(-16, -9), (-11, -14), (10, -14), (17, -8.5), (17, 8.5), (10, 14), (-11, 14), (-16, 9)], float)
    high = np.array([(-14.5, -8.2), (-10.2, -12.6), (2, -12.6), (5.5, -8.5), (5.5, 8.5), (2, 12.6), (-10.2, 12.6), (-14.5, 8.2)], float)
    at = lambda loop, z: np.column_stack([loop, np.full(8, z)])
    s.add(skinned([at(inset(low, .6), 1.5), at(low, 2.1), at(low, 4.5), at(high, 14.6), at(inset(high, 1), 15.4)], edges=(3,)), TURRET, gun, layer)
    for side in (-1, 1):
        s.add(block(-9, min(side * 12.4, side * 15.4), 3, 1.5, max(side * 12.4, side * 15.4), 10.5, .9), TURRET_DARK, gun, layer)
        for x in (-12.2, .6):
            s.add(prism(circle(.8, 8, x, side * 7.8), 15, 16.1, .25), BARREL, gun, layer)
    s.add(block(-18, -6.5, 3, -14.5, 6.5, 10, .8), TURRET_DARK, gun, layer)
    s.add(frame(np.array([(-11, -6.4), (-4.4, -6.4), (-4.4, 6.4), (-11, 6.4)]), np.array([(-10, -5.4), (-5.4, -5.4), (-5.4, 5.4), (-10, 5.4)]), 15, 16.3, .4), TURRET_DARK, gun, layer)
    for x in (-9.7, -8.1, -6.5):
        s.add(block(x, -5.3, 15, x + .9, 5.3, 15.9, .2), "2c3138", gun, layer)
    s.add(block(-2.4, -6.4, 15, 1.4, 6.4, 16.2, .4), "2c3138", gun, layer)
    for i in range(4):
        y, ready = 4.5 - i * 3, t >= .3 + i * .22
        s.add(block(-1.5, y - 1, 16, .5, y + 1, 16.7, .2), "ffae3c" if ready else "4a2c14", gun, layer, light=ready)
    mouth = gun @ moved(11.6, 0, 9.9) @ tilted(-np.arctan2(10.1, 11.5))
    s.add(frame(circle(8), circle(6.3), -3, 2.6, .8, deep=0), TURRET_DARK, mouth, layer)
    for a in np.arange(8) * np.pi / 4 + np.pi / 8:
        s.add(prism(circle(.5, 6, 7.1 * np.cos(a), 7.1 * np.sin(a)), 2.4, 3.1, .2), BARREL, mouth, layer)
    heat = 1 - eased(t, .05, .4)
    for r, glow in ((6.3, .12), (4.6, .55), (2.9, 1)):
        s.add(prism(circle(r), 0, .5 - r * .05, .02), rgb("0b0c0d") + (rgb("ff8a30") - rgb("0b0c0d")) * heat * glow, mouth, layer, light=True)
    iris(s, mouth @ moved(z=.8), layer, 6.3, 1 - eased(t, .3, .7))


def eased(t, start, end):
    return float(smooth(np.array(t), start, end))


def round_bunker(s, t):
    hole = circle(13)
    s.add(frame(circle(22.5), circle(15.6), 0, 3, 1), CONCRETE)
    s.add(frame(circle(16), hole, 2, 4.2, .7, deep=-44), "62676a")
    for a in np.arange(8) * np.pi / 4 + np.pi / 8:
        s.add(prism(circle(.9, 8, 19.2 * np.cos(a), 19.2 * np.sin(a)), 2.8, 3.8, .3), BARREL)
    s.add(prism(circle(12.8), -46, -36 + 39 * eased(t, .16, .62), .3), "54585a", decal=lambda at: (np.abs(np.hypot(at[:, 0], at[:, 1]) - 11) < .5, "c79a2c"))
    half = np.array([(0, -12.9)] + [(12.9 * np.cos(a), 12.9 * np.sin(a)) for a in np.linspace(-np.pi / 2, np.pi / 2, 17)[1:-1]] + [(0, 12.9)])
    for side in (-1, 1):
        at = lambda k, z: np.column_stack([half * [side * k, k], np.full(len(half), z)])
        lid = skinned([at(.97, 4.2), at(1, 4.6), at(1, 5.2), at(.9, 6.6), at(.62, 7.6)], edges=(2,))
        place = tilted(-side * np.radians(172) * eased(t, 0, .42), side * 13.4, 4.8)
        s.add(lid, "8b9094", place, decal=hazard(2.6))
        for y in (-6, 6):
            s.add(block(min(side * 2, side * 11), y - .8, 3.2, max(side * 2, side * 11), y + .8, 4.3, .2), TURRET_DARK, place)
            s.add(prism([(side * 12.4, y - 1.6), (side * 15, y - 1.6), (side * 15, y + 1.6), (side * 12.4, y + 1.6)], 3, 5.4, .4), TURRET_DARK)


def square_bunker(s, t):
    def box(x, y):
        return np.array([(-x, -y), (x, -y), (x, y), (-x, y)], float)

    s.add(frame(box(29.5, 18.5), box(15.6, 14.6), 0, 3.4, 1.2), CONCRETE)
    s.add(frame(box(16, 15), box(13, 12), 2.4, 4.6, .7, deep=-44), "62676a")
    for x in (-25.5, 25.5):
        for y in (-14.5, 14.5):
            s.add(prism(circle(1.1, 8, x, y), 3.2, 4.2, .3), BARREL)
    for y in (-9, -5, 5, 9):
        for side in (-1, 1):
            s.add(block(min(side * 18, side * 24), y - .6, 3, max(side * 18, side * 24), y + .6, 3.9, .2), "3a3d3c")
    s.add(prism(box(12.8, 11.8), -46, -36 + 39 * eased(t, .16, .62), .3), "54585a",
          decal=lambda at: ((np.maximum(np.abs(at[:, 0]), np.abs(at[:, 1]) + 1) > 10.6) & (np.maximum(np.abs(at[:, 0]), np.abs(at[:, 1]) + 1) < 11.6), "c79a2c"))
    teeth = [(2.4, -12), (-2.4, -6), (2.4, 0), (-2.4, 6), (2.4, 12)]
    for side in (-1, 1):
        edge = teeth if side < 0 else teeth[::-1]
        loop = [(-13, -12)] + edge + [(-13, 12)] if side < 0 else [(13, 12)] + edge + [(13, -12)]
        bent = lambda at, side=side: (np.abs(at[:, 0] - np.interp(at[:, 1], [p[1] for p in teeth], [p[0] for p in teeth]) - side * 1.9) < 1.1, "c79a2c")
        s.add(prism(loop, .8, 2.6, .4), "8b9094", moved(side * 16 * eased(t, 0, .4)), decal=bent)


def plinth():
    s = Solid()
    box = lambda r: np.array([(-r, -r), (r, -r), (r, r), (-r, r)], float)
    at = lambda r, z: np.column_stack([box(r), np.full(4, z)])
    s.add(skinned([at(31, 0), at(30.4, 1.2), at(23.4, 5), at(22.6, 5.2)], edges=(0, 2)), CONCRETE)
    s.add(prism(inset(box(21.6), 0), 4.6, 6, .5), "5f6466")
    for x in (-18.4, 18.4):
        for y in (-18.4, 18.4):
            s.add(prism(circle(1.3, 8, x, y), 5.8, 7, .3), BARREL)
    s.add(frame(circle(16.4), circle(13.4), 5.8, 7.2, .6), "74797b")
    s.add(prism(circle(13.5), 4, 6.2, .1), "3f4345")
    for a in np.arange(12) * np.pi / 6:
        s.add(prism(circle(.6, 6, 14.9 * np.cos(a), 14.9 * np.sin(a)), 7, 7.7, .2), BARREL)
    return s


BUNKERS = dict(
    turret_mg=(round_bunker, machine_gun, 7.2, 19.3, 4, 6),
    turret_gauss=(square_bunker, rail_gun, 7.4, 26.4, 4, 4))


def take_skin(skin):
    global SKIN
    SKIN = skin


def bunker_frame(job):
    name, rising, t = job
    bunker, gun, pivot, lamp, _, _ = BUNKERS[name]
    s = Solid()
    bunker(s, t)
    if rising:
        lift = moved(z=-36 + 39 * eased(t, .16, .62))
        gun(s, (lift, lift @ tilted(np.pi / 2 * (1 - eased(t, .56, 1)), -1.5, pivot)), 1)
        return s.render(layer=1)
    dark, bright = rgb("7a1c14"), rgb("ff4a34")
    s.add(prism(circle(1.6, 12, lamp, 0), 2.6, 4.6, .4), dark + (bright - dark) * eased(t, 0, .2), light=t > .1)
    return s.render()


def gatling_frame(step):
    s = Solid()
    machine_gun(s, (moved(z=3), moved(z=3)), 0, step / 8, 1)
    return s.render()


def gatling_heat():
    s = Solid()
    machine_gun(s, (moved(z=3), moved(z=3)), 0, 0, 1)
    barrels = (s.layer == 1) & (s.z > -98)
    x, _ = grid(*barrels.shape)
    along = smooth(x / FINE, 9, 26) * barrels
    halo = np.clip(blur((barrels & (x / FINE > 16)).astype(float), FINE * 1.3), 0, 1) * .4
    return 255, reduced(np.maximum(along, halo))


def rail_glow(i, _):
    seen = 150 / (150 - 13)
    x, y = (v / FINE / seen for v in grid(64 * FINE, 64 * FINE))
    y = y - RAILS[i // 5]
    coil = (np.abs(x - RAIL_COILS[i % 5] - 1.4) < 1.5) & (np.abs(y) < 3.3)
    core = coil * (.55 + .45 * np.exp(-(y / 2.2) ** 2))
    halo = np.clip(blur(coil.astype(float), FINE * 1.4) * 1.5, 0, 1) * .55
    return 255, reduced(np.maximum(core, halo))


def rocket_frame(t):
    s = Solid()
    rocket_turret(s, (moved(z=3), moved(z=3)), 0, t)
    return s.render()


def turrets(p):
    skin_of_solids()

    def still(name, s, scale=.2):
        write(name, *s.render(), dense=True)
        relief(name, blur(np.maximum(s.z, 0), 1.4) * FINE * scale, s.z > -98, FINE // DENSE)

    still("turret_platform", plinth())
    for name, gun, barrels in (("turret_cannon", cannon_turret, 45), ("turret_rocket", rocket_turret, 0), ("turret_mg", machine_gun, 0), ("turret_gauss", rail_gun, 0)):
        s = Solid()
        gun(s, (moved(z=3), moved(z=3)), 0)
        still(name, s)
        if barrels:
            describe(name, barrels=barrels)

    sizes = {name: (cols * rows, 24) for name, (*_, cols, rows) in BUNKERS.items()}
    jobs = [(name, rising, i / (sizes[name][rising] - 1)) for name in BUNKERS for rising in (0, 1) for i in range(sizes[name][rising])]
    with ProcessPoolExecutor(initializer=take_skin, initargs=(SKIN,)) as pool:
        spins, loads = pool.map(gatling_frame, range(8)), pool.map(rocket_frame, np.linspace(0, 1, 32))
        loads = list(loads)
        frames = iter(list(pool.map(bunker_frame, jobs, chunksize=4)))
        sheet("turret_mg_spin", FOLDER, [*spins, gatling_heat()], True)
    cells("turret_gauss_glow", 5, 2, 64, 64, rail_glow)
    describe("turret_gauss_glow", xframes=5, yframes=2)
    cells("turret_rocket_load", 8, 4, 64, 64, lambda i, _: loads[i])
    describe("turret_rocket_load", xframes=8, yframes=4)
    for name, (*_, cols, rows) in BUNKERS.items():
        cells(f"{name}_wake", cols, rows, 64, 64, lambda *_: next(frames))
        cells(f"{name}_rise", 6, 4, 64, 64, lambda *_: next(frames))
        describe(f"{name}_rise", xframes=6, yframes=4)


def ground(p):
    size = 512 * DENSE
    large, small, grain = cloudy(size, size, 256, 6), cloudy(size, size, 64, 5), random.random((size, size))
    grass = smooth(cloudy(size, size, 256, 7), .57, .7)
    wet = smooth(1 - cloudy(size, size, 256, 5), .56, .7) * (1 - grass)
    height = large * 9 + small * 5 + grain * .4 + noise(size, size, 4) * .6 + grass * (noise(size, size, 4) + noise(size, size, 2) * .6) * 1.7
    height -= wet * 2.5
    x, y = grid(size, size)
    pebbles = np.zeros((size, size))
    for _ in range(170):
        cx, cy, r = random.uniform(0, size), random.uniform(0, size), random.uniform(.8, 2.6) * random.uniform(.6, 1) * DENSE
        far = np.hypot((x - cx + size / 2 + size / 2) % size - size / 2, ((y - cy) % size - size / 2) * 1.2)
        pebbles = np.maximum(pebbles, np.sqrt(np.clip(1 - (far / r) ** 2, 0, 1)) * min(r / DENSE, 1.7))
    height += pebbles * 1.5
    bright, shine = lit(blur(height, 2, True) * .45 + height * .55, .55 * 1.7, True)
    c = shade(large * .55 + small * .55 - .08, ["30291f", "40372a", "524736", "625641", "70634c"])
    c += (shade(small * .8 + noise(size, size, 2) * .3 - .05, ["2f3622", "3f472a", "515931", "64683d"]) - c) * (grass * .8)[..., None]
    c *= ((1 - wet * .3) * (.93 + .14 * noise(size, size, 2)))[..., None]
    c += (np.array([108, 101, 88]) - c) * (smooth(pebbles, .15, .5) * .5)[..., None]
    c = c * (.5 + .52 * bright)[..., None] + (shine * wet * 60)[..., None]
    write("background", c, np.ones((size, size)), dense=True)
    relief("background", (blur(height, 2, True) * .6 + height * .4) * .7, np.ones((size, size)), 2,
           xpivot=0, ypivot=0, xscale=1, yscale=1)


def near_edges(corner):
    y, x = np.mgrid[0:32 * FINE, 0:32 * FINE] / FINE + .5 / FINE
    far = np.full(x.shape, 99.)
    diagonal = {"wall": far, "lt": (32 - x - y) * .71, "rb": (x + y - 32) * .71,
                "rt": (x - y) * .71, "lb": (y - x) * .71}[corner]
    sides = np.stack([
        x if corner in ("wall", "lt", "lb") else far, y if corner in ("wall", "lt", "rt") else far,
        32 - x if corner in ("wall", "rt", "rb") else far, 32 - y if corner in ("wall", "rb", "lb") else far, diagonal])
    return sides.min(0), diagonal >= 0


def concrete(p):
    size = 32 * FINE
    for corner in ("wall", "lt", "rt", "rb", "lb"):
        near, mask = near_edges(corner)
        rough, fine, grain = cloudy(size, size, 48, 5), cloudy(size, size, 12, 3), random.random((size, size))
        chips = smooth(cloudy(size, size, 24, 4), .6, .68) * (near < 5)
        up = np.minimum(near, 4.6 + fine * .8) * 1.15 + rough * 1.6 + fine * .7 - chips * 1.6
        pores = smooth(noise(size, size, 4), .82, .9)
        up -= pores * .5
        if corner == "wall":
            for hx, hy in ((9, 9), (23, 9), (9, 23), (23, 23)):
                x, y = np.mgrid[0:size, 0:size][::-1] / FINE
                up -= .9 * smooth(1.7 - np.hypot(x - hx, y - hy), 0, .7)
        bright, _ = lit(blur(up, 1.6), FINE * .62)
        c = paint("wall") * (.56 + .36 * rough + .1 * (grain - .5))[..., None]
        stain = smooth(cloudy(size, size, 48, 4), .52, .75)[..., None]
        c += (np.array([78, 71, 52]) - c) * stain * .45
        c += (np.array([132, 126, 112]) - c) * (chips * .5)[..., None]
        c = c * (.3 + .72 * bright)[..., None]
        c *= (.5 + .5 * smooth(near, 0, 1.1))[..., None]
        alpha = mask.astype(float)
        a = reduced(alpha)
        relief("concrete_" + corner, blur(up, 1.6) * FINE * .62, mask, FINE // DENSE)
        write("concrete_" + corner, reduced(c * alpha[..., None]) / np.maximum(a, 1e-4)[..., None], a, dense=True)


def grown(field, cell=32):
    h, w = field.shape[0] * DENSE, field.shape[1] * DENSE
    out = np.zeros((h, w))
    for y in range(0, field.shape[0], cell):
        for x in range(0, field.shape[1], cell):
            part = Image.fromarray((field[y:y + cell, x:x + cell] * 255.).astype(np.uint8))
            out[y * DENSE:(y + cell) * DENSE, x * DENSE:(x + cell) * DENSE] = np.asarray(
                part.resize((cell * DENSE, cell * DENSE), Image.BICUBIC)) / 255.
    return out


def masonry():
    size = 32 * FINE
    y, x = np.mgrid[0:size, 0:size] / FINE
    row = (y // 8).astype(int)
    along = (x + (row % 2) * 8) % 32
    column = (along // 16).astype(int)
    inside = np.minimum(np.minimum(along % 16, 16 - along % 16), np.minimum(y % 8, 8 - y % 8)) - .55
    tint, tall = random.uniform(.74, 1.16, (4, 2)), random.uniform(0, .8, (4, 2))
    rough, grain = cloudy(size, size, 16, 4), random.random((size, size))
    brick = smooth(inside + (rough - .5) * .7, 0, .3)
    up = np.clip(inside, 0, 1.1) * 1.5 + brick * tall[row, column] + rough * 1.3
    bright, _ = lit(np.pad(blur(np.tile(up, (3, 3)), 1.4), 0)[size:2 * size, size:2 * size], FINE * .6)
    c = paint("mortar") * (.62 + .4 * rough)[..., None]
    face = paint("brick") * (tint[row, column] * (.78 + .44 * rough))[..., None]
    face += (np.array([52, 40, 34]) - face) * (smooth(cloudy(size, size, 32, 4), .55, .75) * .55)[..., None]
    c += (face - c) * brick[..., None]
    c = c * (.36 + .68 * bright + .06 * (grain - .5))[..., None]
    return reduced(c), reduced(blur(up, 1.4)) * DENSE * .6


def bricks(p):
    tile, tall = masonry()
    for name in ("brick_wall", "brick_lt", "brick_rt", "brick_rb", "brick_lb"):
        old = classic(name)
        h, w = old.shape[:2]
        mask = old[..., 3] > 128
        mask &= np.tile(mask[:32, :32], (h // 32, w // 32))
        hollow = grown(mask & (lum(old) < 56)) > .5
        mask = grown(mask) > .5
        hollow &= mask
        h, w, side = h * DENSE, w * DENSE, 32 * DENSE
        c = np.tile(tile, (h // side, w // side, 1))
        c[hollow] = paint("crack") * random.uniform(.7, 1.5, (int(hollow.sum()), 1))
        for y in range(0, h, side):
            for x in range(0, w, side):
                part = np.s_[y:y + side, x:x + side]
                here, deep = mask[part], hollow[part]
                under = np.roll(deep, DENSE, 0) | np.roll(deep, DENSE, 1)
                c[part][under & here & ~deep] *= 1.3
                over = np.roll(deep, -DENSE, 0) | np.roll(deep, -DENSE, 1)
                c[part][over & here & ~deep] *= .7
                c[part][torn_edge(here)] *= .45
                if h > w:
                    c[part][here & ~shrink(np.pad(here, 1, mode="edge"))[1:-1, 1:-1]] *= .8
        write(name, np.clip(c, 0, 255), mask, dense=True)
        up = np.tile(tall, (h // side, w // side)) - hollow * 2.5
        relief(name, up, mask, xframes=w // side, yframes=h // side)


def planks(t, code, rows, x0=-16, x1=16):
    grain = np.repeat(noise(t.a.shape[0], 8, 2)[:, :1], t.a.shape[1], 1)
    for i, (y0, y1) in enumerate(rows):
        t.solid(t.box(x0, y0, x1, y1, False), paint(code) * random.uniform(.8, 1.12), bevel=.6)
    streaks = np.asarray(Image.fromarray((random.random((t.a.shape[0] // 2, 9)) * 255).astype(np.uint8)).resize(
        t.a.shape[::-1], Image.BICUBIC)) / 255
    t.c *= (.78 + .36 * streaks)[..., None]
    t.up += streaks * .35 + grain * 0


def crate_art(iron):
    t = Art(None, 32, 32)
    planks(t, "crate", [(-16 + i * 5.34, -16 + (i + 1) * 5.34 - .25) for i in range(6)])
    beam = t.poly([(-13, -15.5), (-8.6, -15.5), (15.5, 9), (15.5, 13), (13, 15.5), (8.6, 15.5), (-15.5, -9), (-15.5, -13)], False)
    t.solid(beam, STEEL if iron else paint("crate") * 1.12, bevel=.9)
    for side in ((-16, -16, 16, -11.4), (-16, 11.4, 16, 16), (-16, -11.4, -11.4, 11.4), (11.4, -11.4, 16, 11.4)):
        t.solid(t.box(*side, False), STEEL if iron else paint("crate") * random.uniform(1.02, 1.16), bevel=1)
    spots = [(x, y) for x in (-13.6, 13.6) for y in (-13.6, 13.6)] + ([(0, -13.6), (0, 13.6), (-13.6, 0), (13.6, 0)] if iron else [])
    t.rivets(spots, .95 if iron else .6)
    return t


def crates(p):
    crate_art(False).save("crate01", .8)
    crate_art(True).save("crate02")

    cells("crate_wear", 3, 1, 32, 32, broken_crate())
    describe("crate_wear", xframes=3)


def crate_floor():
    t = Art(None, 32, 32)
    for i in range(5):
        t.solid(t.box(-12 + i * 4.8, -12, -12 + (i + 1) * 4.8 - .35, 12, False), paint("crate") * random.uniform(.8, 1.05), bevel=.5)
    for _ in range(9):
        x, y, turn, long = *random.uniform(-10, 10, 2), random.uniform(-.7, .7), random.uniform(1.6, 3.6)
        ux, uy = np.cos(turn) * long, np.sin(turn) * long
        t.solid(t.poly([(x - ux, y - uy), (x - uy * .25, y + .7), (x + ux, y + uy), (x + uy * .25, y - .6)], False),
                paint("crate") * random.uniform(1.25, 1.6), bevel=.4)
    bright, _ = lit(blur(t.up, 1.4), FINE * .42)
    return t.c * (.3 + .7 * bright)[..., None]


def broken_crate():
    t = Art(None, 32, 32)
    x, y = (v / FINE for v in grid(*t.a.shape))
    along, across = (x + y) / 2 ** .5, (y - x) / 2 ** .5
    beam = np.abs(across) < 4.9
    inside = t.box(-11.4, -11.4, 11.4, 11.4, False)
    floor = crate_floor()

    def torn(where, teeth=9, reach=3.4):
        at = np.linspace(-16, 16, 32 * teeth // 5)
        long = random.uniform(0, 1, len(at)) ** 1.6 * reach
        long[::2] *= .25
        return np.interp(where, at, long)

    row = 32 / 6
    planks_ends = [(torn(y), torn(y)) for _ in range(6)]
    beam_ends = torn(across, 5, 7), torn(across, 5, 7)

    def hole(gaps, snapped):
        mask = np.zeros_like(beam)
        for i, x0, x1 in gaps:
            left, right = planks_ends[i]
            mask |= (y > -16 + i * row) & (y < -16 + (i + 1) * row) & (x > x0 + left) & (x < x1 - right)
        if snapped:
            return mask & (~beam | (along > snapped[0] + beam_ends[0]) & (along < snapped[1] - beam_ends[1])) & inside
        return mask & ~beam & inside

    stages = [([(1, 4, 13), (2, 1, 13)], None),
              ([(1, -2, 13), (2, -1, 13), (4, -13, 1)], None),
              ([(1, -4, 13), (2, -9, 13), (3, -13, 9), (4, -13, 3)], (-7.5, 6.5))]
    splits = [(1.6, 4.5, 1.3), (-9, -4, 7.6), (-7.5, -2.5, 4.2), (3, 8, -8.8), (-6, 0, 9)]

    def frame(i, _):
        gone = hole(*stages[i])
        open_sky = gone.astype(float)
        step = int(FINE * 2.2)
        lit_floor = blur(np.pad(open_sky, step)[:-2 * step, :-2 * step], FINE * .5)
        depth = np.clip(blur(open_sky, FINE * .9) * 1.5 - .45, 0, 1)
        c = floor * (.26 + .5 * lit_floor + .12 * depth)[..., None]
        near = np.clip(blur(open_sky, FINE * .22) * 2.4, 0, 1) * ~gone * inside
        ends = np.clip(blur(np.abs(np.gradient(open_sky, axis=1)), FINE * .3) * FINE * 1.6, 0, 1)
        rim = near * np.maximum(ends, .25)
        c = np.where(gone[..., None], c, rgb("d2aa70"))
        a = np.maximum(open_sky, rim * .85)
        for x0, x1, y0 in splits[:1 + 2 * i]:
            part = np.clip((x - x0) / (x1 - x0), 0, 1)
            thin = .34 * np.sin(part * np.pi) ** .6
            crack = (np.abs(y - y0 - .35 * np.sin(x * 1.9 + y0)) < thin) & ~gone & ~beam & inside
            c[crack], a[crack] = (30, 21, 13), .85
        if i == 1:
            crack = (np.abs(along - 1 - 1.3 * np.sin(across * 2.3) - .5 * np.sin(across * 5.1)) < .3) & beam & inside
            c[crack], a[crack] = (30, 21, 13), .85
        small = reduced(a)
        return reduced(c * a[..., None]) / np.maximum(small, 1e-4)[..., None], small

    return frame


def water(p):
    old = classic("water")
    mask = old[..., 3] > 128
    wet = mask & (old[..., 2] - old[..., 0] > 30)
    wet, mask = grown(wet) > .5, grown(mask) > .5
    (h, w), side = mask.shape, 32 * DENSE
    waves = cloudy(side, side, 32, 4)
    c = np.tile(shade(waves, ["152424", "1c3130", "274240", "33524e"]), (h // side, w // side, 1))
    shore = blur(wet.astype(float), 3.2)
    dry = mask & ~wet
    for y in range(0, h, side):
        for x in range(0, w, side):
            part = np.s_[y:y + side, x:x + side]
            sea, land = wet[part], dry[part]
            if land.any():
                close = blur(np.pad(land.astype(float), 16, mode="edge"), 3.2)[16:-16, 16:-16]
                foam = smooth(close + (random.random((side, side)) - .5) * .16, .16, .4) * sea
                c[part] += (np.array([112, 116, 98]) - c[part]) * (foam * .55)[..., None]
                sand = close * land
                c[part][land] = (np.array([66, 56, 39]) * (.62 + .5 * sand + .22 * (random.random((side, side)) - .5))[..., None])[land]
    write("water", c, mask * np.where(dry, np.clip(.35 + shore * 2.2, 0, 1), 1), dense=True)

    damp, foam = np.zeros((h, w)), np.zeros((h, w))
    for y in range(0, h, side):
        for x in range(0, w, side):
            part = np.s_[y:y + side, x:x + side]
            sea = np.pad(wet[part].astype(float), 24, mode="edge")
            damp[part] = smooth(blur(sea, 1.5)[24:-24, 24:-24], .5, 1)
            deep = blur(sea, 5)[24:-24, 24:-24]
            foam[part] = smooth(deep, .5, .62) * (1 - smooth(deep, .66, .98)) * wet[part]
    for name, field in (("water_wet", damp), ("water_foam", foam)):
        write(name, np.full((h, w, 3), 255.), field)
        describe(name, xframes=3, yframes=7, xscale=1 / DENSE, yscale=1 / DENSE)


def leaves(p):
    size, k = 96, 4
    big = size * k
    x, y = grid(big, big)
    height, color = np.zeros((big, big)), np.zeros((big, big, 3))
    alpha = np.zeros((big, big))
    reach = 41 + 5 * sum(np.cos(np.arctan2(y, x) * n + random.uniform(0, 6.28)) / 2 for n in (5, 9, 13))
    edge = np.hypot(x, y) / k
    tints = [rgb(c) for c in ("1a2013", "232a19", "2d3620", "384227", "444d2e", "515737")]
    dabs = [(random.uniform(0, 32), random.uniform(0, 32), random.uniform(0, 6.28), i) for i in range(230)]
    for cx, cy, turn, i in dabs:
        level = i / len(dabs)
        length, wide = (random.uniform(2.6, 4) * (1.25 - .45 * level) * k), random.uniform(1.2, 1.9) * k
        tint = tints[min(5, int(level * 5.2 + random.uniform(-.3, .9)))] * random.uniform(.88, 1.14)
        for ox in range(-1, 4):
            for oy in range(-1, 4):
                px, py = (cx + ox * 32 - 48) * k, (cy + oy * 32 - 48) * k
                if np.hypot(px, py) / k > 41 + 5 * (random.random() - .5) and not (abs(px) < 17 * k and abs(py) < 17 * k):
                    continue
                left, top = int(px + big / 2 - length - 2), int(py + big / 2 - length - 2)
                box = np.s_[max(0, top):max(0, top + int(2 * length) + 5), max(0, left):max(0, left + int(2 * length) + 5)]
                dx, dy = x[box] - px, y[box] - py
                if not dx.size:
                    continue
                u, v = dx * np.cos(turn) + dy * np.sin(turn), dy * np.cos(turn) - dx * np.sin(turn)
                far = (u / length) ** 2 + (v / (wide * (1 - .35 * u / length))) ** 2
                leaf = far < 1
                shadow = ((u - 2) / length) ** 2 + ((v - 2) / wide) ** 2 < 1.25
                color[box][shadow & ~leaf] *= .82
                fold = 1 - np.abs(v) / wide
                color[box][leaf] = (tint * (.74 + .42 * fold + .2 * np.clip(-(dx + dy) / length, -1, 1))[..., None])[leaf]
                height[box][leaf] = (level * 2 + fold * 1.1)[leaf] * k
                alpha[box][leaf] = 1
    a = reduced(alpha, k // DENSE)
    c = reduced(color * alpha[..., None], k // DENSE) / np.maximum(a, 1e-4)[..., None]
    middle = np.s_[32 * DENSE:64 * DENSE, 32 * DENSE:64 * DENSE]
    a[middle] = np.maximum(a[middle], .9)
    write("wood", c, a, dense=True)
    relief("wood", blur(height, 1.2), alpha, k // DENSE, xframes=3, yframes=3)
    wide = 256 * DENSE
    gx, gy = np.mgrid[0:wide, 0:wide][::-1] / DENSE
    crowns = np.zeros((wide, wide))
    for _ in range(34):
        cx, cy, r, tall = random.uniform(0, 256), random.uniform(0, 256), random.uniform(20, 38), random.uniform(.75, 1.1)
        far = np.hypot((gx - cx + 128) % 256 - 128, (gy - cy + 128) % 256 - 128)
        crowns = np.maximum(crowns, tall * np.sqrt(np.clip(1 - (far / r) ** 2, 0, 1)))
    ragged = crowns + (cloudy(wide, wide, 32, 4) - .5) * .5
    bright, _ = lit(blur(ragged, 5, True) * 26, .55 * DENSE, True)
    shine = np.clip((bright - 1) * 1.5, 0, 1) * smooth(ragged, .35, .9)
    deep = np.clip(np.clip(1 - bright, 0, 1) * .75 + (1 - smooth(ragged, .1, .65)) * .7, 0, .82)
    both = np.maximum(shine * .42, deep)
    write("wood_crown", np.where((shine * .42 > deep)[..., None], np.array([188, 176, 104.]), np.array([5, 8, 7.])), both)
    describe("wood_crown", xpivot=0, ypivot=0, xscale=1 / DENSE, yscale=1 / DENSE, magfilter=True)
    patches = cloudy(256, 256, 64, 4)
    tone = np.where(patches[..., None] > .5, np.array([196, 190, 96.]), np.array([6, 12, 8.]))
    write("wood_light", tone, np.where(patches > .5, smooth(patches, .5, .78) * .12, smooth(1 - patches, .5, .78) * .22))
    write("wood_shadow", np.zeros((*a.shape, 3)), np.clip(blur(a, 2 * DENSE) * 1.1, 0, 1), dense=True)
    describe("wood_shadow", xframes=3, yframes=3)


def scenery(p):
    side = 64 * DENSE

    def blades(count, reach, codes):
        c, a = np.zeros((256, 256, 3)), np.zeros((256, 256))
        for i in range(count):
            turn, base = random.uniform(0, 6.28), random.normal(0, reach * .45, 2)
            tip = base + np.array([np.cos(turn), np.sin(turn)]) * random.uniform(.4, 1) * reach
            im = Image.new("L", (256, 256))
            q = [(base[0] * 4 + 128 - 3, base[1] * 4 + 128), (base[0] * 4 + 131, base[1] * 4 + 128), (tip[0] * 4 + 128, tip[1] * 4 + 128)]
            ImageDraw.Draw(im).polygon(q, fill=255)
            on = np.asarray(im) > 127
            c[on] = rgb(codes[random.integers(len(codes))]) * random.uniform(.75, 1.15)
            a[on] = 1
        a2 = np.maximum(a, np.clip(blur(a, 5) * .7, 0, .5))
        s = reduced(a2, 4 // DENSE)
        return reduced(c * a[..., None], 4 // DENSE) / np.maximum(s, 1e-4)[..., None], s

    def stones(count):
        x, y = (v / DENSE for v in grid(side, side))
        up = np.zeros((side, side))
        for _ in range(count):
            px, py = random.normal(0, 9, 2)
            r = random.uniform(1, 3.1)
            wob = 1 + .18 * np.cos(np.arctan2(y - py, x - px) * 3 + random.uniform(0, 6))
            up = np.maximum(up, np.sqrt(np.clip(1 - (np.hypot(x - px, (y - py) * 1.15) / (r * wob)) ** 2, 0, 1)) * r)
        bright, _ = lit(up, .9 * DENSE)
        solid = np.clip(up * 2, 0, 1)
        shadow = np.clip(blur(np.roll(solid, (4, 4), (0, 1)), 2.4) * .6, 0, 1)
        c = np.array([98, 91, 78]) * (.36 + .72 * bright * (.85 + .3 * noise(side, side, 4)))[..., None]
        a = np.maximum(solid, shadow)
        return c * (solid / np.maximum(a, 1e-4))[..., None], a

    def crater():
        x, y = (v / DENSE for v in grid(side, side))
        r = np.hypot(x, y) + (cloudy(side, side, 32, 5) - .5) * 9
        up = np.interp(r, [0, 9, 14, 19, 27], [-3.4, -2, 1.9, .8, 0])
        bright, _ = lit(blur(up, 1), .55 * DENSE)
        c = shade(np.interp(r, [0, 12, 26], [.3, .65, .95]), ["17120d", "44392a", "625540"]) * (.4 + .62 * bright)[..., None]
        return c, (1 - smooth(r, 15, 26)) * .8

    def stain():
        r = np.hypot(*grid(side, side)) / DENSE + (cloudy(side, side, 32, 5) - .5) * 26
        return np.broadcast_to(np.array([15, 12, 9.]), (side, side, 3)), (1 - smooth(r, 8, 17)) * .55

    def cases():
        t = Art(None, 64, 64)
        for _ in range(9):
            px, py, turn = *random.normal(0, 8, 2), random.uniform(0, 6.28)
            ux, uy = np.cos(turn) * 1.7, np.sin(turn) * 1.7
            t.solid(t.poly([(px - ux - uy * .4, py - uy + ux * .4), (px + ux - uy * .4, py + uy + ux * .4),
                            (px + ux + uy * .4, py + uy - ux * .4), (px - ux + uy * .4, py - uy - ux * .4)], False), "b08a3a", bevel=.5)
        return t.render()

    def cracks():
        im = Image.new("L", (256, 256))
        pen = ImageDraw.Draw(im)
        for _ in range(5):
            at, turn = np.array([128., 128.]), random.uniform(0, 6.28)
            for step in range(9):
                turn += random.normal(0, .5)
                to = at + np.array([np.cos(turn), np.sin(turn)]) * random.uniform(6, 14)
                pen.line([*at, *to], fill=255, width=max(1, 5 - step // 2))
                at = to
        a = np.asarray(im) / 255.
        return np.broadcast_to(np.array([18, 14, 10.]), (side, side, 3)), reduced(a, 4 // DENSE) * .75

    dry, fresh = ("6d6338", "7d7143", "565029"), ("3b4722", "4a572a", "5a6632", "2d3819")
    frames = [lambda: blades(46, 10, fresh), lambda: blades(30, 8, dry), lambda: stones(7), lambda: stones(3),
              crater, stain, cases, cracks]
    cells("ground_decal", 4, 2, 64, 64, lambda i, _: frames[i]())
    describe("ground_decal", xframes=4, yframes=2)

    def spots(i, _):
        near, _ = near_edges("wall")
        near, side = reduced(near), 32 * DENSE
        if i < 2:
            r = cloudy(side, side, 32, 5)
            return np.broadcast_to(np.array([58, 62, 32.]), (side, side, 3)), smooth(r, .55, .7) * .7
        if i == 2:
            x, y = (v / DENSE for v in grid(side, side))
            drip = smooth(noise(side, side, 8)[:1] * (1 - (y + 16) / 40), .4, .62)
            return np.broadcast_to(np.array([92, 52, 24.]), (side, side, 3)), drip * .5 * (near > 2)
        im = Image.new("L", (128, 128))
        pen, at, turn = ImageDraw.Draw(im), np.array([random.uniform(20, 100), 6.]), 1.4
        for _ in range(12):
            turn += random.normal(0, .45) + (1.5 - turn) * .3
            to = at + np.array([np.cos(turn), np.sin(turn)]) * random.uniform(6, 13)
            pen.line([*at, *to], fill=255, width=3)
            at = to
        a = reduced(np.asarray(im) / 255., 4 // DENSE)
        return np.broadcast_to(np.array([24, 20, 16.]), (side, side, 3)), a * .85

    cells("wall_stain", 4, 1, 32, 32, spots)
    describe("wall_stain", xframes=4)
    old = classic("cat_track")
    write("cat_track", np.broadcast_to(paint("track"), old[..., :3].shape), old[..., 3] / 255 * .95)
    ruts()


def ruts(depths=11, looks=4):
    long, wide = 16, 32
    x, y = np.mgrid[0:wide * 4, 0:long * 4][::-1] / 4 + .125
    side = np.abs(y - wide / 2) / 2
    joint = np.sin(x / long * np.pi) ** .5
    rough = [[(noise(wide * 4, long * 4, cell) - .5) * joint for cell in (16, 8, 4)] for _ in range(looks)]

    def piece(i, _):
        deep = max(0, i % (depths + 1) - 1) / (depths - 1)
        large, middle, small = rough[i // (depths + 1)]
        half = 2.5 + 2.2 * deep + middle * 1.1
        inside = smooth(half - side, -.35, .45)
        lug = smooth(np.cos(x / 8 * 2 * np.pi - side * .5) + small * 1.2, -.25, .4)
        wall = inside * smooth(side, half - 1.6, half - .2)
        reach = .5 + 1.9 * deep + large * 2.4 * deep
        berm = smooth(side, half - .1, half + .4) * (1 - smooth(side, half + reach * .5, half + reach + .3))
        berm = berm * np.clip(.62 + small * 1.3 + large * .8, 0, 1)
        dark = inside * (.04 + .34 * deep + lug * (.2 + .2 * deep) + large * .3) + wall * .4 * deep
        light = np.clip(berm * .95 * deep + inside * (1 - lug) * (1 - wall) * .2 * deep, 0, 1)
        dark = np.clip(dark, 0, .94) * (1 - light)
        c = (paint("track") * dark[..., None] + rgb("8f7d5c") * (1 + small * .5)[..., None] * light[..., None])
        a = reduced(dark + light, 4)
        return reduced(c, 4) / np.maximum(a, .001)[..., None], a

    cells("track_rut", depths + 1, looks, long, wide, piece)
    describe("track_rut", xframes=depths + 1, yframes=looks, xscale=.5, yscale=.5)


LIGHTS = dict(
    green=((16, 120, 50), (70, 255, 140), (235, 255, 240)), blue=((20, 60, 190), (70, 170, 255), (240, 250, 255)),
    yellow=((150, 90, 0), (255, 214, 40), (255, 255, 235)), orange=((150, 30, 0), (255, 120, 16), (255, 240, 180)))


class Glow:
    def __init__(self, units, code):
        self.units, self.size, self.code = units, units * FINE, LIGHTS[code]
        self.x, self.y = (v / FINE for v in grid(self.size, self.size))
        self.c, self.a = np.zeros((self.size, self.size, 3)), np.zeros((self.size, self.size))

    def shine(self, heat, solid=0.):
        heat = np.clip(heat, 0, 1)
        low, middle, high = (np.array(c) / 255 for c in self.code)
        h = heat[..., None]
        tone = np.where(h < .5, low + (middle - low) * h * 2, middle + (high - middle) * (h - .5) * 2)
        self.c = self.c * (1 - h * solid) + tone * h
        self.a = self.a * (1 - heat * solid) + heat * solid

    def cover(self, color, alpha):
        self.c = self.c * (1 - alpha[..., None]) + color * alpha[..., None]
        self.a = self.a * (1 - alpha) + alpha

    def stroke(self, points, width):
        im = Image.new("L", (self.size, self.size))
        ImageDraw.Draw(im).line([((x + self.units / 2) * FINE, (y + self.units / 2) * FINE) for x, y in points],
                                fill=255, width=max(1, int(width * FINE)), joint="curve")
        return np.asarray(im) / 255.

    def frame(self):
        c, a = np.clip(reduced(self.c), 0, 1), np.clip(reduced(self.a), 0, 1)
        whole = np.maximum(a, c.max(2))
        return c / np.maximum(whole, .004)[..., None] * 255, whole, 1 - a / np.maximum(whole, .004)


def signs_of_items():
    def wrench(t):
        def turned(points):
            return t.poly([((x + y) * .71 + 1.6, (y - x) * .71) for x, y in points], False)

        def around(x, count, size):
            return [(x + size * np.cos(i * 2 * np.pi / count), size * np.sin(i * 2 * np.pi / count)) for i in range(count)]

        body = turned([(-8, -2.3), (8, -2.3), (8, 2.3), (-8, 2.3)]) | turned(around(9.5, 24, 5.3)) | turned(around(-9.5, 24, 4.9))
        return body & ~turned([(9, -2), (18, -2), (18, 2), (9, 2)]) & ~turned(around(-9.5, 6, 2.5))

    def shield(t):
        return t.poly([(-9.6, -9), (0, -11.6), (9.6, -9), (9.6, .8), (6.4, 6.9), (0, 11.6), (-6.4, 6.9), (-9.6, .8)], False)

    def bolt(t):
        return t.poly([(-3.6, -12.6), (6.4, -12.6), (2.6, -3.4), (8.6, -3.4), (-4.6, 12.6), (-1.2, 1.6), (-7.6, 1.6)], False)

    def shells(t):
        mask = np.zeros_like(t.a)
        for x, y, k in ((-8.4, 2, .72), (8.4, 2, .72), (0, -.5, .98)):
            for part in ([(-4, 2), (4, 2), (4, 10), (-4, 10)], [(-4.6, 11), (4.6, 11), (4.6, 13), (-4.6, 13)],
                         [(-4, .8), (-3.6, -4), (-1.8, -9), (0, -12), (1.8, -9), (3.6, -4), (4, .8)]):
                mask |= t.poly([(px * k + x, py * k + y) for px, py in part], False)
        return mask

    return wrench, shield, bolt, shells


def holograms(p):
    units, foot, lift, depth = 48, 17, 5, 2
    t = Art(p, units, units)
    t.solid(t.disc(0, foot, 6.6, False), DARK, bevel=1.4)
    t.solid(t.disc(0, foot, 4.4, False) & ~t.disc(0, foot, 3, False), STEEL, bevel=.7)
    for i in range(4):
        a = np.pi / 4 + i * np.pi / 2
        u, v = np.array([np.cos(a), np.sin(a)]), np.array([-np.sin(a), np.cos(a)]) * 1.3
        t.solid(t.poly([(x, y + foot) for x, y in (u * 5 - v, u * 8.2 - v, u * 8.2 + v, u * 5 + v)], False), STEEL, bevel=.7)
    lamp = [np.repeat(np.repeat(part, FINE // DENSE, 0), FINE // DENSE, 1) for part in t.render()]

    def reached(mask):
        turns, steps = np.linspace(-.9, .9, 721), np.arange(3, 44, 1 / FINE)
        column = ((units / 2 + np.sin(turns)[:, None] * steps) * FINE).astype(int)
        row = ((units / 2 + foot - np.cos(turns)[:, None] * steps) * FINE).astype(int)
        seen = (np.minimum(column, row) >= 0) & (np.maximum(column, row) < units * FINE)
        size = units * FINE - 1
        hit = seen & (mask[np.clip(row, 0, size), np.clip(column, 0, size)] > .5)
        return turns, np.where(hit.any(1), steps[hit.argmax(1)], 0)

    def breath(t, n):
        slow, quick = (np.sin(2 * np.pi * (t * times + n * step)) for times, step in ((1, .382), (2 + n % 2, .271)))
        return .08 + .92 * np.clip(.5 + .36 * slow + .24 * quick, 0, 1) ** 1.6

    def hologram(sign, tops, code, count, pattern=None):
        body = np.roll(sign.astype(float), -lift * FINE, 0)
        edge = body * (1 - np.clip((blur(body, FINE) - .55) * 2.4, 0, 1))

        def draw(i, _):
            t = i / count
            g = Glow(units, code)
            x, y, far = g.x, g.y, np.hypot(g.x, g.y - foot)
            g.cover(np.zeros(3), np.clip(1 - np.hypot(x - 1, (y - foot - 1) * 1.5) / 10, 0, 1) * .45)
            g.cover(lamp[0] / 255, lamp[1])
            g.shine(np.clip(1 - far / 4, 0, 1) * 1.2, .4)
            shift = int(round(1.1 * np.sin(2 * np.pi * t) * FINE))
            mask, rim = np.roll(body, shift, 0), np.roll(edge, shift, 0)
            behind = np.roll(rim, int(-depth * FINE), 0) * (1 - mask * .8)
            wall = np.maximum.reduce([np.roll(mask, -step, 0) for step in range(0, int(depth * FINE) + 1, 2)]) * (1 - mask)
            turned, away = np.arctan2(x, np.maximum(foot - y, .01)), np.hypot(x, y - foot)
            turns, reach = reached(mask)
            left, right = turns[reach > 0][[0, -1]]
            stop = np.interp(turned, turns, reach) * (y < foot)
            beam = blur(np.clip((stop - away) / .5, 0, 1), FINE * .3)
            near = reach[reach > 0].min() - 5
            pulse = np.exp(-((away - near - (48 - near) * t) / 1.8) ** 2)
            g.shine(beam * (.2 + .22 * np.clip(1 - away / 20, 0, 1)))
            touched = np.exp(-((away - stop) / .7) ** 2) * (stop > 0)
            rays, inside = np.zeros_like(x), np.zeros_like(x)
            for n, side in enumerate(np.linspace(0, 1, 7)):
                outer = side in (0, 1)
                turn = left + (right - left) * (side if outer else side + .07 * np.sin(2 * np.pi * (t + n * .29)))
                end = np.interp(turn, turns, reach)
                if not end:
                    continue
                flicker = breath(t, n)
                line = np.exp(-((turned - turn) * np.maximum(away, 3) / .42) ** 2) * (y < foot)
                inside += line * mask * np.exp(-np.maximum(away - end, 0) / 7) * flicker
                line *= np.clip((end - away) / .5 + .5, 0, 1) * (.45 + .55 * np.clip(np.abs(away / end - .45) / .55, 0, 1))
                spot = np.exp(-((x - end * np.sin(turn)) ** 2 + (y - foot + end * np.cos(turn)) ** 2) / 1.1)
                rays += (line * (.5 if outer else .4) + spot * (.3 if outer else .5)) * flicker
            for n, (left, top) in enumerate(tops):
                top += shift / FINE - lift - depth
                turn, end = np.arctan2(left, foot - top), np.hypot(left, foot - top)
                flicker = breath(t, n + 7)
                line = np.exp(-((turned - turn) * np.maximum(away, 3) / .42) ** 2) * (y < foot) * np.clip((end - away) / .5 + .5, 0, 1)
                spot = np.exp(-((x - left) ** 2 + (y - top) ** 2) / 1.2)
                rays += (line * (.28 + .2 * np.clip(away / end, 0, 1) ** 2) * (1 - mask * .25) + spot * .3) * flicker
            g.shine(rays)
            g.shine(wall * (.2 + .3 * pulse) + behind * (.26 + .4 * pulse), .2)
            g.shine(np.clip(1 - away / 7, 0, 1) ** 2 * (y < foot) * .6)
            lines = .72 + .28 * np.sin(y * 2 * np.pi / 1.5 + 4 * np.pi * t)
            fill = mask * .42 * lines
            if pattern is not None:
                fill = fill * .7 + np.roll(pattern, shift - lift * FINE, 0) * mask * .5
            g.shine(blur(mask, FINE * 1.7) * .55)
            g.shine(fill + rim * (.6 + .6 * touched) + mask * (pulse * .6 + inside * .35), .45)
            return g.frame()

        return draw

    def combs():
        x, y = (v / FINE for v in grid(units * FINE, units * FINE))
        q, r = 2 / 3 * x / 3.1, (-x / 3 + np.sqrt(3) / 3 * y) / 3.1
        cell = np.stack([np.round(q), np.round(r), np.round(-q - r)])
        miss = np.abs(cell - np.stack([q, r, -q - r]))
        u = q - np.where((miss[0] > miss[1]) & (miss[0] > miss[2]), -cell[1] - cell[2], cell[0])
        v = r - np.where((miss[1] >= miss[0]) & (miss[1] > miss[2]), -cell[0] - cell[2], cell[1])
        return smooth(np.maximum.reduce([np.abs(u - v), np.abs(u + 2 * v), np.abs(2 * u + v)]), .62, .86)

    wrench, shield, bolt, shells = (sign(Art(p, units, units)) for sign in signs_of_items())
    corners = dict(pu_health=((9.6, -11.8), (13.3, -8.6), (-7.5, 2.6)), pu_inv=((-9.4, -8.9), (0, -11.4), (9.4, -8.9)),
                   pu_shock=((-3.5, -12.4), (6.2, -12.4), (-7.4, 1.4)), pu_booster=((-8.4, -6.5), (0, -12.1), (8.4, -6.5)))
    for name, sign, code, cols, rows, pattern in (
            ("pu_health", wrench, "green", 8, 4, None), ("pu_inv", shield, "blue", 6, 4, combs()),
            ("pu_shock", bolt, "yellow", 8, 4, None), ("pu_booster", shells, "orange", 8, 4, None)):
        cells(name, cols, rows, units, units, hologram(sign, corners[name], code, cols * rows, pattern))
        describe(name, xframes=cols, yframes=rows, rate=cols * rows / 2.2, ypivot=units / 2 + foot)

    def ball(i, _):
        g = Glow(40, "yellow")
        r = np.hypot(g.x, g.y)
        g.shine(np.clip(1 - r / 20, 0, 1) ** 2 * .4)
        g.shine(np.exp(-((r - 16) / .5) ** 2) * .35 + np.clip(r / 16, 0, 1) ** 7 * (r < 16) * .4, .15)
        arcs, turn = np.zeros_like(r), random.uniform(0, 6.28)
        for n in range(6):
            a = turn + n * np.pi / 3 + random.uniform(-.35, .35)
            end = np.array([np.cos(a), np.sin(a)]) * 15.8
            side = np.array([-end[1], end[0]])
            points = [end * k / 6 + side * (random.uniform(-.2, .2) if 0 < k < 6 else 0) for k in range(7)]
            arcs = np.maximum(arcs, g.stroke(points, .75))
            fork = points[3] + np.array([np.cos(a + .9), np.sin(a + .9)]) * 6
            arcs = np.maximum(arcs, g.stroke([points[3], (points[3] + fork) / 2 + side * .05, fork], .4) * .8)
        g.shine(blur(arcs, FINE * .5) * 2.2 + arcs, .3)
        g.shine(np.clip(1 - r / 6, 0, 1) ** 1.2, .3)
        return g.frame()

    cells("shock_ball", 4, 2, 40, 40, ball)
    describe("shock_ball", xframes=4, yframes=2, rate=14)


def items(p):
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


def fbm_at(texture, x, y):
    h, w = texture.shape
    x0, y0 = np.floor(x).astype(int), np.floor(y).astype(int)
    fx, fy = x - x0, y - y0
    at = lambda i, j: texture[(y0 + j) % h, (x0 + i) % w]
    return (at(0, 0) * (1 - fx) + at(1, 0) * fx) * (1 - fy) + (at(0, 1) * (1 - fx) + at(1, 1) * fx) * fy


HEAT = ["0c0a08", "2a120a", "7a1f08", "d9480f", "ff9a26", "ffd873", "fffbe6"]
ACID = ["07140a", "0b3516", "0f7a2c", "2fce4e", "a0ff96", "f0fff0"]
SPARK = ["1a1206", "6a4408", "d8981a", "ffe070", "fffdf0"]


def fireball(size, reach, codes, ash=1., jets=0.):
    texture = cloudy(128, 128, 32, 5)
    swirl = cloudy(128, 128, 32, 3)
    turn0, lobes = random.uniform(0, 6.28), random.integers(5, 9)

    def draw(i, t):
        x, y = grid(size, size)
        r, angle = np.hypot(x, y) / reach, np.arctan2(y, x)
        wide = .34 + .66 * min(1, t / .3) ** .55
        u, v = angle / (2 * np.pi) * 128, r * 34 - t * 46
        n = fbm_at(texture, u + fbm_at(swirl, u * 2, v) * 10, v)
        m = fbm_at(texture, x * 1.2 + 40, y * 1.2 - t * 30)
        n = .55 * n + .45 * m
        billow = 1 - np.abs(2 * n - 1) * 1.6
        star = jets * (np.abs(np.cos((angle + turn0) * lobes / 2)) ** 3 - .3)
        density = smooth(wide * (1 + star) - r + (billow - .55) * .62 * wide - max(0, t - .45) * (1.25 - n * 1.4), -.02, .3)
        core = np.clip(1 - r / wide, 0, 1)
        heat = core * (1.5 - 1.55 * t) + (billow - .4) * .75 * (1 - .5 * t) + .34 - t * .75
        heat = np.clip(heat * (.35 + .65 * density), 0, 1)
        alpha = density * (1 - smooth(np.array(t), .55, 1.) * .75) * (ash + (1 - ash) * smooth(heat, .1, .5))
        return shade(heat, codes), alpha, smooth(heat, .32, .8) * .85
    return draw


def explosions(p):
    for name, cols, rows, size, reach, codes, ash, jets in (
            ("explosion_big", 6, 3, 128, 51, HEAT, 1, .12), ("explosion_o", 8, 1, 64, 30, HEAT, 1, .18),
            ("explosion_e", 8, 1, 64, 26, SPARK, 0, .75), ("explosion_g", 2, 4, 64, 30, ACID, .2, .35),
            ("explosion_plazma", 5, 2, 48, 20, ACID, .2, .3), ("explosion_s", 2, 4, 64, 19, HEAT, .6, .6),
            ("minigun_fire", 2, 2, 64, 30, SPARK, 0, .9)):
        cells(name, cols, rows, size, size, fireball(size, reach, codes, ash, jets))
    describe("explosion_big", xframes=6, yframes=3, xscale=1.52, yscale=1.52, magfilter=True)


def puffs(name, cols, rows, size, color, power, grown):
    texture = cloudy(128, 128, 32, 5)

    def draw(i, t):
        x, y = grid(size, size)
        wide = size * (.16 + .3 * t ** .55) * grown
        n = fbm_at(texture, x * 1.5 + i * 1.3, y * 1.5 + i * 2.1)
        r = np.hypot(x, y) / wide + (n - .5) * .9
        thick = 1 - smooth(r, .2, 1.02)
        bright, _ = lit(blur(thick * 7 + n * 5, 1), .8)
        c = np.array(color) * (.45 + .55 * bright)[..., None]
        return c, thick * power * (1 - t) ** 1.1 * min(1, .35 + t * 5)
    cells(name, cols, rows, size, size, draw)
    describe(name, xframes=cols, yframes=rows, magfilter=True)


def smoke(p):
    puffs("particle_smoke", 4, 4, 32, (142, 136, 126), .4, 1)
    puffs("particle_soot", 4, 4, 64, (52, 47, 42), .62, 1)
    puffs("particle_dust", 4, 2, 32, (128, 108, 80), .34, 1)


def splashes(p):
    water_codes = ["1f4644", "4c8a85", "9fd2ca", "eefcf9"]
    x, y = (v / DENSE for v in grid(5 * DENSE, 5 * DENSE))
    far = np.hypot(x, y)
    ball = np.sqrt(np.clip(1 - (far / 2.3) ** 2, 0, 1))
    bright = .32 + .4 * ball + np.exp(-((x + .8) ** 2 + (y + .8) ** 2) / .6) * .6
    write("water_drop", shade(np.clip(bright, 0, 1), water_codes), smooth(2.5 - far, 0, .7) * .92, .15)
    dense_ones.add((FOLDER, "water_drop"))
    describe("water_drop", magfilter=True)
    x, y = grid(16, 16)
    field = smooth(1 - np.hypot(x, y) / 8 + (cloudy(16, 16, 8, 2) - .5) * .5, .1, .5)
    write("wet_spot", np.broadcast_to(np.array([12, 14, 12.]), (16, 16, 3)), field * .5)
    describe("wet_spot", magfilter=True)


def scorch(p):
    for name, size in (("bigblast", 128), ("smallblast", 64)):
        x, y = grid(size, size)
        r, angle = np.hypot(x, y) / (size / 2), np.arctan2(y, x)
        rays = sum(random.uniform(.03, .1) * np.cos(angle * n + random.uniform(0, 6.28)) for n in (5, 9, 14, 23, 37))
        rough = cloudy(size, size, 16)
        field = 1 - r / np.clip(.72 + rays + (rough - .5) * .5, .2, .99)
        a = smooth(field, 0, .55) * (.5 + .5 * rough)
        c = np.array([17, 13, 10]) + smooth(field, .55, .9)[..., None] * np.array([26, 22, 19]) * rough[..., None]
        write(name, c, a * .92)
        describe(name, magfilter=True)
        heat = smooth(field + (rough - .5) * .7, .42, .85) * smooth(cloudy(size, size, 8, 2), .42, .7)
        write("ember_" + name, shade(heat * .75, HEAT), heat, 1)
        describe("ember_" + name, magfilter=True)


def lights(p):
    x, y = grid(128, 128)
    r = np.clip(np.hypot(x, y) / 64, 0, 1)
    write("glow", np.full((128, 128, 3), 255.), (1 - r) ** 2.2 * .85, 1)
    describe("glow", magfilter=True)
    for end in ("tga", "lua"):
        shutil.copyfile(FOLDER / f"glow.{end}", CLASSIC / f"glow.{end}")
    ring = np.exp(-((r - .86) / .045) ** 2) + np.exp(-((r - .78) / .1) ** 2) * .35
    write("shock_ring", np.broadcast_to(np.array([255, 226, 180.]), (128, 128, 3)), ring * .55, .8)
    describe("shock_ring", magfilter=True)
    x, y = grid(144, 256)
    far = np.hypot(x / 128, y / 72 * .92)
    write("vignette", np.broadcast_to(np.array([8, 6, 4.]), (144, 256, 3)), smooth(far, .7, 1.46) * .46)
    describe("vignette", magfilter=True)
    sky = cloudy(256, 256, 128, 4)
    write("cloud_shadow", np.zeros((256, 256, 3)), smooth(sky, .5, .74) * .2)
    x, y = grid(8, 8)
    write("mote", np.broadcast_to(np.array([226, 206, 170.]), (8, 8, 3)), np.clip(1 - np.hypot(x, y) / 2.6, 0, 1) * .5, .6)


def sparks(p):
    def dot(size, codes, most, least, glow=.8):
        def draw(i, t):
            r = np.hypot(*grid(size, size)) / (most + (least - most) * t)
            core = np.clip(1.25 - r, 0, 1)
            return shade(np.clip(core * (1.2 - t * .75) + .12, 0, 1), codes), np.clip(1.5 - r, 0, 1) ** 1.3 * (1 - t * .6), glow
        return draw

    cells("particle_1", 10, 1, 16, 16, dot(16, HEAT[2:], 2.1, .9))
    cells("particle_2", 5, 1, 16, 16, dot(16, HEAT[2:], 4, 1.3))
    cells("particle_3", 10, 1, 8, 8, dot(8, BLUE, 2.8, .9))
    cells("particle_fire", 16, 2, 4, 4, dot(4, HEAT[1:], 1.8, 1, .5))
    cells("particle_fire2", 16, 2, 8, 8, dot(8, HEAT[1:], 3.4, 1.8, .5))
    cells("particle_green", 16, 2, 4, 4, dot(4, ACID[2:], 1.8, .9))
    cells("particle_yellow", 1, 32, 1, 1, dot(1, HEAT[2:], 1, 1))

    def streak(codes, power, glow):
        def draw(i, t):
            x, y = grid(5, 20)
            tail = 9 - 16 * (1 - t * .45)
            along = np.clip((x - tail) / (9 - tail), 0, 1) * (x < 9)
            across = np.clip(1.3 - np.abs(y) / (.35 + 1.1 * along), 0, 1)
            return shade(along ** .7, codes), along ** 1.2 * across * power * (1 - t * .55), glow
        return draw

    cells("particle_trace", 1, 4, 20, 5, streak(HEAT[2:], 1, .85))
    cells("particle_trace2", 1, 4, 20, 5, streak(["b0a48c", "ece2c8"], .4, .5))


def jet(h, w, head, y0, length, radius):
    y, x = np.mgrid[0:h, 0:w]
    along, across = (x + .5 - head) / length, np.abs(y + .5 - y0)
    shape = np.where(along > 0, radius * np.clip(1 - along, 0, 1) ** .75, np.sqrt(np.clip(radius ** 2 - (along * length) ** 2, 0, None)))
    return (along < 1) * (shape > 0) * np.clip(1 - across / np.maximum(shape, .01), 0, 1) * np.clip(1.15 - .8 * np.clip(along, 0, 1), 0, 1)


def flare(heat, codes, glow=.85):
    return shade(heat ** .6, codes), smooth(heat, 0, .3), glow


def flashes(p):
    def muzzle(h, lengths, radius):
        def draw(i, t):
            rough = noise(h, 64, 8)
            heat = jet(h, 64, 9, h / 2, lengths[i], radius[i]) * (.72 + .56 * rough)
            side = np.maximum(jet(h, 64, 9, h / 2 - radius[i] * .5, lengths[i] * .35, radius[i] * .5),
                              jet(h, 64, 9, h / 2 + radius[i] * .5, lengths[i] * .35, radius[i] * .5))
            return flare(np.clip(np.maximum(heat, side * .7), 0, 1), HEAT[2:])
        return draw

    cells("particle_fire3", 1, 4, 64, 16, muzzle(16, (24, 42, 38, 18), (6, 7, 5, 3)))
    cells("particle_fire4", 2, 2, 64, 32, muzzle(32, (32, 52, 50, 26), (9, 11, 8, 4)))
    barrel, muzzle = 10.5, 49
    heat = jet(32, 88, muzzle, barrel, 36, 4.2)
    for turn in (-1, 1):
        im = Image.new("L", (88 * 4, 32 * 4))
        points = [(x, barrel + turn * (random.uniform(1.5, 5.5) if x < 48 else 0)) for x in np.linspace(17, muzzle + 1, 12)]
        ImageDraw.Draw(im).line([(x * 4, y * 4) for x, y in points], fill=255, width=3)
        arc = np.asarray(im) / 255.
        heat = np.maximum(heat, np.clip(reduced(arc, 4) * .5 + reduced(blur(arc, 4), 4) * .35, 0, 1))
    y, x = np.mgrid[0:32, 0:88]
    far = np.hypot(x + .5 - muzzle, y + .5 - barrel)
    heat = np.maximum(heat, np.clip(1.05 - far / 6, 0, 1) ** 1.4)
    spike = np.clip(1 - np.abs(x + .5 - muzzle) / 1.8, 0, 1) * np.clip(1 - np.abs(y + .5 - barrel) / 10, 0, 1)
    write("particle_gaussfire", *flare(np.maximum(heat, spike), BLUE, .7))
    describe("particle_gaussfire", xpivot=28)
    x, y = grid(48, 48)
    heat = np.clip(1 - np.hypot(x - 15, y) / 8.5, 0, 1) * (.7 + .6 * noise(48, 48, 8))
    write("particle_plazma_fire", *flare(np.clip(heat, 0, 1), ACID[2:]))
    x, y = grid(8, 12)
    write("particle_gausshit", *flare(np.clip(1 - np.hypot(x / 6, y / 4), 0, 1), BLUE))
    for name, codes in (("particle_gauss1", BLUE), ("particle_gauss2", HEAT[2:])):
        away = np.abs(np.mgrid[0:7, 0:16][0] - 3) / 3.4
        write(name, shade((1 - away) * .8, codes), (1 - away) ** 1.1, .8)


def shots(p):
    heat = np.clip(jet(16, 64, 12, 8, 42, 5.6)[:, ::-1], 0, 1)
    write("projectile_plazma", *flare(heat, ACID[2:], .7))
    texture = cloudy(128, 128, 32, 5)

    def orb(i, t):
        x, y = grid(128, 128)
        r, angle = np.hypot(x, y), np.arctan2(y, x)
        n = fbm_at(texture, x * 1.6 + np.cos(i * np.pi / 2) * 9, y * 1.6 + np.sin(i * np.pi / 2) * 9)
        core = np.clip(1.25 - r / (19 + 7 * (n - .5)), 0, 1)
        arcs = np.clip(1 - np.abs(np.sin(angle * 4 + n * 9 + i * np.pi / 2)) * 5, 0, 1) * np.clip(1 - r / 48, 0, 1) * 1.1
        heat = np.clip(core + arcs * .6 + np.clip(1 - r / 60, 0, 1) ** 2 * .3, 0, 1)
        return shade(heat, ACID[1:]), smooth(heat, .02, .5), .85

    cells("projectile_bfg", 2, 2, 128, 128, orb)
    cells("projectile_fire", 2, 2, 64, 64, lambda i, t: fireball(64, 31, HEAT[1:], .3, .1)(i, .22 + .08 * i))
    x, y = grid(4, 4)
    r = np.hypot(x, y)
    write("projectile_ac", shade(1 - r / 2.6, SPARK[2:]), np.clip(2.4 - r, 0, 1))


def fields(p):
    write("shield", np.zeros((64, 64, 3)), np.zeros((64, 64)))
    describe("shield", xframes=4, yframes=4, xscale=3.5, yscale=3.5, dome=29, comb=5.2)
    x, y = grid(64, 64)
    r = np.hypot(x, y)
    rings = sum(np.exp(-((r - ring) / 1.5) ** 2) * power for ring, power in ((14, .3), (20, .34), (26, .5)))
    write("booster", np.broadcast_to(np.array([255, 140, 44.]), (64, 64, 3)), rings + np.clip(1 - r / 30, 0, 1) * .16, .8)
    x, y = grid(128, 128)
    r, angle = np.hypot(x, y), np.arctan2(y, x)
    beads = .62 + .38 * np.sin(angle * 9) * np.sin(angle * 4 + 1)
    heat = np.clip((np.exp(-((r - 54) / 2.1) ** 2) + np.exp(-((r - 54) / 6) ** 2) * .3) * beads + np.exp(-((r - 45) / 1.4) ** 2) * .3, 0, 1)
    heat *= 1 - smooth(r, 60, 63)
    write("booster_ring", shade(heat ** .7, HEAT[2:]), np.clip(heat * 1.1, 0, 1), .9)

    height = np.zeros(256)
    for n, depth in ((3, 3), (7, 2.5), (13, 1.8), (23, 1.2), (41, .7)):
        height += depth * np.sin(np.arange(256) / 256 * 2 * np.pi * n + random.uniform(0, 6.28))
    y = np.mgrid[0:32, 0:256][0] + .5 - 16
    away = np.maximum(np.abs(y - height) - np.abs(np.roll(height, -1) - height) / 2, 0)
    heat = np.clip(1.3 - away / 1.6, 0, 1) + np.clip(1 - away / 9, 0, 1) ** 2 * .4
    write("lightning", shade(heat * .72, BLUE), np.clip(heat, 0, 1), .85)

    t = Art(p, 16, 16)
    t.solid(t.box(-6, -4, 3, 4), DARK, bevel=1)
    t.solid(t.poly([(3, -4), (6, -5), (6, 5), (3, 4)], False), STEEL, bevel=.8)
    t.fill(t.box(5, -3, 7, 3), "ffe98a")
    t.save("spotlight")


def signs(p):
    for name, codes in (("indicator_health", ["d8261c", "e8a820", "4fc23c"]), ("indicator_fuel", ["d8261c", "e8a820", "e8b830"]),
                        ("indicator_ammo", ["cfc5a8", "cfc5a8"])):
        h, w = classic(name).shape[:2]
        c = np.broadcast_to(shade(np.arange(w) / (w - 1), codes), (h, w, 3)).copy()
        c[1] = np.clip(c[1] * 1.15 + 34, 0, 255)
        c[h - 2] *= .72
        c[0], c[h - 1] = 10, 10
        a = np.ones((h, w))
        a[0] = a[h - 1] = .8
        write(name, c, a)
    for name, rows, code in (("font_digits_green", 4, "52d846"), ("font_digits_red", 4, "ee3a2c"), ("font_default", 12, "d8c88a")):
        old = classic(name)
        body = (old[..., 3] > 100) & (lum(old) > 45)
        h, w = body.shape
        y = np.mgrid[0:h, 0:w][0] % (h // rows) / (h // rows)
        full = np.clip(rgb(code) * (1.18 - .46 * y)[..., None] + (12 * (1 - y))[..., None], 0, 255)
        if name == "font_default":
            full *= (.86 + .24 * noise(h, w, 4))[..., None]
        c = np.where(body[..., None], np.clip(full, 0, 255), paint("ink"))
        write(name, c, np.where(body, 1, old[..., 3] / 255))
    shutil.copyfile(CLASSIC / "font_small.tga", FOLDER / "font_small.tga")
    (FOLDER / "font_small.lua").write_text((CLASSIC / "font_small.lua").read_text().rstrip() + "\nshadow = true\n", newline="\n")


def lettering(p):
    found = subprocess.run(["go", "list", "-m", "-f", "{{.Dir}}", "golang.org/x/image"], cwd=ROOT, capture_output=True, text=True, check=True)
    face = pathlib.Path(found.stdout.strip()) / "font" / "gofont" / "ttfs" / "Go-Bold.ttf"
    for name, size, cell, pad in (("hud_small", 21, 26, 3), ("menu_text", 24, 30, 3), ("hud_title", 38, 46, 4)):
        font = ImageFont.truetype(str(face), size)
        high, wide = 14 * cell, 16 * cell
        solid, advances = Image.new("L", (wide, high)), []
        pen = ImageDraw.Draw(solid)
        for i in range(224):
            letter = bytes([32 + i]).decode("cp1251", "ignore")
            pen.text((i % 16 * cell + pad, i // 16 * cell + cell * .76), letter, font=font, fill=255, anchor="ls")
            advances.append(round(font.getlength(letter)))
        a = np.asarray(solid) / 255
        edge = np.clip(blur(a, 1) * 2.6, 0, 1) * .8
        both = np.maximum(a, edge)
        worn = .9 + .16 * noise(high, wide, 4) if name == "hud_title" else np.ones_like(a)
        write(name, rgb("e9e1cb") * (worn * a / np.maximum(both, .01))[..., None], both)
        describe(name, xpivot=0, ypivot=0, xframes=16, yframes=14, xscale=1 / DENSE, yscale=1 / DENSE, advances=" ".join(map(str, advances)))


def wear(p):
    def mark(i, _):
        t = Art(p, 16, 16)
        x, y = grid(*t.a.shape)
        x, y = x / FINE, y / FINE
        look, rough = i % 4, cloudy(16 * FINE, 16 * FINE, 24, 4)
        if i < 4:
            field = np.full(x.shape, -1.)
            for k in range(1 + look % 3):
                row, length = random.uniform(-2.5, 2.5), random.uniform(3.4, 6.4)
                slope = random.uniform(-.25, .25)
                field = np.maximum(field, 1 - np.abs(y - row - x * slope) / (.55 * np.clip(1.15 - np.abs(x) / length, .01, 1)))
            a, deep = smooth(field, 0, .4), smooth(field, .2, .8)
            c = paint("rust") + (paint("under") * 1.15 - paint("rust")) * deep[..., None]
        elif i < 8:
            r = np.hypot(x, y) + (rough - .5) * 9
            wide = 2.8 + look * .55
            a = 1 - smooth(r, wide, wide + .5)
            up = -np.clip(wide - r, 0, 1.2) * 1.6 + rough
            bright, _ = lit(blur(up, 2), FINE * .6)
            metal = paint("under") * (.5 + .55 * bright)[..., None]
            c = metal + (paint("rust") * .8 - metal) * smooth(rough, .44, .66)[..., None]
            hole = 1 - smooth(r, wide * .28, wide * .42)
            c = c * (1 - hole * (look % 2))[..., None]
        else:
            r = np.hypot(x, y) + (rough - .5) * 6
            a = np.clip(1 - r / (6.4 + look * .5), 0, 1) ** .7 * .92
            c = np.broadcast_to(np.array([13, 11, 9.]), (*r.shape, 3))
        s = reduced(a)
        return reduced(c * a[..., None]) / np.maximum(s, 1e-4)[..., None], s

    cells("wear", 4, 3, 16, 16, mark)
    describe("wear", xframes=4, yframes=3)
    x, y = grid(64, 64)
    side = np.maximum(np.abs(x), np.abs(y)) / 18
    grime = cloudy(64, 64, 16, 4)
    write("wear_dust", np.broadcast_to(paint("dust") * .72, (64, 64, 3)), np.clip(grime * 1.3 + side * .5 - .6, .1, .66))


def debris(p):
    def piece(code, shape):
        t = Art(p, 16, 16)
        t.solid(shape(t), paint(code) * random.uniform(.8, 1.15), bevel=.7)
        return t.render(.4)

    def rubble(t):
        turns = np.sort(random.uniform(0, 6.28, 7))
        size, reach = random.uniform(1.4, 4), random.uniform(.7, 1, 7)
        mask = t.poly([(np.cos(a) * size * 1.3 * r, np.sin(a) * size * r) for a, r in zip(turns, reach)], False)
        return mask if mask.sum() > 60 else t.box(-1.4, -1, 1.4, 1, False)

    def splinter(t):
        long, wide = random.uniform(3.4, 7), random.uniform(.6, 1.7)
        a, b = random.uniform(-2, 2, 2)
        return t.poly([(-long, -wide), (long + a, -wide * .6), (long - a, wide), (-long + b, wide * .8)], False)

    cells("particle_brick", 8, 4, 16, 16, lambda i, t: piece("brick", rubble))
    cells("particle_wood", 8, 4, 16, 16, lambda i, t: piece("crate", splinter))
    for name in ("particle_brick", "particle_wood"):
        describe(name, xframes=8, yframes=4, rest=6)
    source = FOLDER / "particle_wood.tga"
    shutil.copyfile(source, CLASSIC / "particle_wood.tga")
    describe("particle_wood", CLASSIC, xframes=8, yframes=4)
    dense_ones.add((CLASSIC, "particle_wood"))


def main():
    global random
    for draw in (tanks, weapons, turrets, holograms, items, ground, concrete, bricks, crates, water, leaves, scenery, explosions, smoke, splashes,
                 scorch, lights, sparks, flashes, shots, fields, signs, lettering, wear, debris):
        random = np.random.default_rng(7)
        draw(None)
    save_descriptions()


if __name__ == "__main__":
    main()
