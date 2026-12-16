"""Cut the Maktaba app icon into every size the apps ship.

    uv run --no-project --with pillow python tools/icons/make-icons.py

Two masters, both square and 1024 px, in tools/icons/source/:

- maktaba-art.png, the icon: a thin brass arch over an open book, lit from
  above, on a flat navy ground (#020E1F). Every icon of 64 px and up, and
  every launcher and app icon, is cut from it.
- maktaba-icon.png, the flat mark: the gold arch and book on navy. The art's
  lines vanish at 16 and 24 px, so those sizes, the desktop tray icon and
  Android's monochrome (themed) layer use it instead. At 32 and 48 px a
  crop of the art, zoomed in on the arch and book and its light lifted,
  still reads (`art_small`).

Every file below is derived from them, so a new icon is a new master plus
one run of this script. Needs Pillow and, for the .icns, macOS `iconutil`.
"""

from __future__ import annotations

import json
import pathlib
import shutil
import subprocess
import tempfile

from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

ROOT = pathlib.Path(__file__).resolve().parents[2]
ART = ROOT / "tools/icons/source/maktaba-art.png"
SOURCE = ROOT / "tools/icons/source/maktaba-icon.png"
NAVY = (11, 17, 28)  # #0B111C, the dark theme's ground (the flat mark's)
ART_NAVY = (2, 14, 31)  # #020E1F, the art's ground: the ground behind the art
# the art's arch and book with a little of its light around them, for 32 and 48 px
ART_SMALL_BOX = (90, 40, 940, 890)
# at 24 px and below the art's lines vanish: the flat mark instead
FLAT_MAX = 24
GOLD = (227, 178, 82)  # #E3B252, the brand gold
AMIRI = ROOT / "apps/tv/tvos/MaktabaTV/Resources/Fonts/Amiri-Bold.ttf"

DESKTOP = ROOT / "apps/desktop/src-tauri/icons"
# the native apps: Apple's shared catalog, the in-app logos, the Android Remote
APPLE = ROOT / "apps/apple/Shared/Assets.xcassets"
APPLE_LOGO = (
    ROOT / "apps/apple/MaktabaKit/Sources/MaktabaKit/Resources/Art/maktaba-logo.png"
)
ANDROID_LOGO = ROOT / "apps/android/core/src/main/res/drawable-nodpi/maktaba_logo.png"
ANDROID_REMOTE = ROOT / "apps/android/remote/src/main/res"
# the desktop Player for Windows and Linux (Epic 42.4): the same .ico and a 256 px PNG
DESKTOP_PLAYER = ROOT / "apps/desktop-player/icons"
WEB = ROOT / "web/public/icons"
WEB_ROOT = ROOT / "web/public"
TV_ANDROID = ROOT / "apps/tv/android/app/src/main/res"
TV_OS = ROOT / "apps/tv/tvos/MaktabaTV/Resources/Assets.xcassets/AppIcon.brandassets"
# the Samsung TV package (story 58.10): config.xml's icon, 512 x 423 as Seller Office takes it
TV_SAMSUNG = ROOT / "apps/tv/web/tizen/icon.png"
MOBILE = ROOT / "apps/mobile/icons"
ANDROID_NATIVE = ROOT / "apps/android/core/src/main/res"
LIBRARY_ART = ROOT / "web/public/art/library/dark-wide-1.jpg"
# the LG webOS package (Epic 58 story 58.11): appinfo.json's icon, largeIcon, splash
WEBOS = ROOT / "apps/tv/web/webos"

# Android density buckets: launcher icons are 48 dp, adaptive layers 108 dp.
DENSITIES = {"mdpi": 1, "hdpi": 1.5, "xhdpi": 2, "xxhdpi": 3, "xxxhdpi": 4}


def load_art() -> Image.Image:
    im = Image.open(ART).convert("RGB")
    assert im.size == (1024, 1024), f"{ART} must be 1024 x 1024, is {im.size}"
    return im


def art_small(art: Image.Image) -> Image.Image:
    """The art zoomed in on its arch and book, its light lifted off the navy ground:
    what reads of it at 32 and 48 px."""
    crop = art.crop(ART_SMALL_BOX).resize((1024, 1024), Image.LANCZOS)
    k = 1.8  # each channel's distance from the ground, times k
    return Image.merge(
        "RGB",
        [
            ch.point(lambda v, b=b: max(0, min(255, round(b + (v - b) * k))))
            for ch, b in zip(crop.split(), ART_NAVY)
        ],
    )


def feathered(art: Image.Image, edge: int = 72) -> Image.Image:
    """The art on transparency, its edges fading out over `edge` px, so it sits on a navy
    ground of any size (adaptive foregrounds, banners, splashes, the tvOS front layer)."""
    w, h = art.size
    ramp = Image.linear_gradient("L").resize((1, edge))  # 0 at the edge, 255 inside
    alpha = Image.new("L", (w, h), 255)
    for i in range(edge):
        v = ramp.getpixel((0, i))
        ImageDraw.Draw(alpha).rectangle((i, i, w - 1 - i, h - 1 - i), outline=v)
    out = art.convert("RGBA")
    out.putalpha(alpha)
    return out


def load_master() -> Image.Image:
    im = Image.open(SOURCE).convert("RGB")
    side = min(im.size)
    left, top = (im.width - side) // 2, (im.height - side) // 2
    return im.crop((left, top, left + side, top + side)).resize(
        (1024, 1024), Image.LANCZOS
    )


def rounded_mask(size: int, radius: float, scale: int = 4) -> Image.Image:
    """An anti-aliased rounded-square mask (drawn large, then scaled down)."""
    big = Image.new("L", (size * scale, size * scale), 0)
    ImageDraw.Draw(big).rounded_rectangle(
        (0, 0, size * scale - 1, size * scale - 1), radius=radius * scale, fill=255
    )
    return big.resize((size, size), Image.LANCZOS)


def mark_layer(master: Image.Image) -> Image.Image:
    """The mark alone on transparency: key out the navy ground by colour distance.

    Glow fades to partial alpha, so the mark sits on any background (Android
    adaptive foreground, the tvOS parallax front layer).
    """
    bg = Image.new("RGB", master.size, master.getpixel((8, 8)))
    diff = ImageChops.difference(master, bg).convert("L")
    alpha = diff.point(lambda v: min(255, v * 3))
    out = master.convert("RGBA")
    out.putalpha(alpha)
    return out


def macos_icon(master: Image.Image) -> Image.Image:
    """Apple's macOS grid: an 824 px rounded square centred on a 1024 canvas, with a soft shadow."""
    canvas = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    body, off, radius = 824, 100, 185.4
    mask = rounded_mask(body, radius)
    shadow = Image.new("RGBA", (1024, 1024), (0, 0, 0, 0))
    shadow_alpha = Image.new("L", (1024, 1024), 0)
    shadow_alpha.paste(mask.point(lambda v: v * 0.45), (off, off + 12))
    shadow.putalpha(shadow_alpha.filter(ImageFilter.GaussianBlur(14)))
    canvas.alpha_composite(shadow)
    tile = master.resize((body, body), Image.LANCZOS).convert("RGBA")
    tile.putalpha(mask)
    canvas.alpha_composite(tile, (off, off))
    return canvas


def full_tile(
    master: Image.Image, size: int, margin: float = 0.03, radius: float = 0.2
) -> Image.Image:
    """A rounded square that nearly fills the canvas (Windows, Linux, web 'any')."""
    canvas = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    inner = round(size * (1 - 2 * margin))
    tile = master.resize((inner, inner), Image.LANCZOS).convert("RGBA")
    tile.putalpha(rounded_mask(inner, inner * radius))
    off = (size - inner) // 2
    canvas.alpha_composite(tile, (off, off))
    return canvas


def zoomed(master: Image.Image, zoom: float) -> Image.Image:
    """The master cropped in on its centre, so tiny sizes show the mark, not the margin."""
    side = round(1024 / zoom)
    off = (1024 - side) // 2
    return master.crop((off, off, off + side, off + side)).resize(
        (1024, 1024), Image.LANCZOS
    )


def sized(im: Image.Image, size: int) -> Image.Image:
    return im.resize((size, size), Image.LANCZOS)


def on_ground(
    mark: Image.Image,
    w: int,
    h: int,
    mark_h: float,
    ground: Image.Image | None = None,
    color: tuple[int, int, int] = ART_NAVY,
) -> Image.Image:
    """The mark (or the feathered art) centred on a navy (or given) ground of w x h."""
    canvas = (ground.copy() if ground else Image.new("RGB", (w, h), color)).convert(
        "RGBA"
    )
    side = round(h * mark_h)
    canvas.alpha_composite(sized(mark, side), ((w - side) // 2, (h - side) // 2))
    return canvas


class Icons:
    """The masters and what is cut from them, and which one each size takes."""

    def __init__(self) -> None:
        self.art = load_art()
        self.small = art_small(self.art)
        self.art_alpha = feathered(self.art)
        flat = load_master()
        self.flat_master = flat
        self.flat = zoomed(flat, 1.18)  # the flat mark, cropped in for tiny sizes
        self.flat_mark = mark_layer(flat)  # the flat mark alone: a silhouette

    def at(self, px: int) -> Image.Image:
        """The square image to cut a `px` icon from: the art from 64 px up, the art's
        zoomed crop at 32 and 48, the flat mark at 24 and below."""
        if px <= FLAT_MAX:
            return self.flat
        if px < 64:
            return self.small
        return self.art


def remote_badge(im: Image.Image, opaque: bool = True) -> Image.Image:
    """`im` (1024 px) with the Remote app's badge, a remote control on a gold disc in the
    bottom-right, so Remote and Player are told apart on a home screen. The badge sits
    inside the adaptive icon's safe circle. With opaque=False the badge is a silhouette
    (Android's monochrome layer): the disc, the remote cut out of it."""
    assert im.size == (1024, 1024)
    k = 4
    S = 1024 * k
    cx = cy = 750 * k
    r = 141 * k
    ring = 16 * k
    gold = Image.new("L", (S, S), 0)  # the disc
    cut = Image.new("L", (S, S), 0)  # the remote, drawn in the ground's navy
    gap = Image.new("L", (S, S), 0)  # the navy ring around the disc
    ImageDraw.Draw(gap).ellipse(
        (cx - r - ring, cy - r - ring, cx + r + ring, cy + r + ring), fill=255
    )
    ImageDraw.Draw(gold).ellipse((cx - r, cy - r, cx + r, cy + r), fill=255)
    d = ImageDraw.Draw(cut)
    bw, bh = round(r * 0.56), round(r * 1.2)
    d.rounded_rectangle(
        (cx - bw // 2, cy - bh // 2, cx + bw // 2, cy + bh // 2),
        radius=bw // 2,
        fill=255,
    )
    # the remote's ring and two buttons, back in gold
    keys = Image.new("L", (S, S), 0)
    kd = ImageDraw.Draw(keys)
    oy, orr, ir = cy - round(bh * 0.2), round(bw * 0.34), round(bw * 0.2)
    kd.ellipse((cx - orr, oy - orr, cx + orr, oy + orr), fill=255)
    hole = Image.new("L", (S, S), 0)
    ImageDraw.Draw(hole).ellipse((cx - ir, oy - ir, cx + ir, oy + ir), fill=255)
    dot = round(bw * 0.11)
    for dx in (-round(bw * 0.2), round(bw * 0.2)):
        by = cy + round(bh * 0.24)
        kd.ellipse((cx + dx - dot, by - dot, cx + dx + dot, by + dot), fill=255)
    keys = ImageChops.subtract(keys, hole)
    disc = ImageChops.subtract(gold, ImageChops.subtract(cut, keys))
    gap, disc = (m.resize((1024, 1024), Image.LANCZOS) for m in (gap, disc))
    out = im.convert("RGBA")
    if opaque:
        out = Image.composite(Image.new("RGBA", out.size, ART_NAVY + (255,)), out, gap)
        return Image.composite(Image.new("RGBA", out.size, GOLD + (255,)), out, disc)
    # a silhouette: clear a gap around the disc, then the disc
    a = ImageChops.subtract(out.getchannel("A"), gap)
    a = ImageChops.lighter(a, disc)
    out.putalpha(a)
    return out


def desktop(ic: Icons) -> None:
    with tempfile.TemporaryDirectory() as tmp:
        iconset = pathlib.Path(tmp) / "icon.iconset"
        iconset.mkdir()
        for pt in (16, 32, 128, 256, 512):
            for scale in (1, 2):
                px = pt * scale
                name = f"icon_{pt}x{pt}{'@2x' if scale == 2 else ''}.png"
                sized(macos_icon(ic.at(px)), px).save(iconset / name)
        subprocess.run(
            ["iconutil", "-c", "icns", str(iconset), "-o", str(DESKTOP / "icon.icns")],
            check=True,
        )
    ico_sizes = [16, 24, 32, 48, 64, 128, 256]
    big = full_tile(ic.art, 256)
    big.save(
        DESKTOP / "icon.ico",
        sizes=[(s, s) for s in ico_sizes],
        append_images=[full_tile(ic.at(s), s) for s in ico_sizes],
    )
    full_tile(ic.at(32), 32).save(DESKTOP / "32x32.png")
    full_tile(ic.art, 128).save(DESKTOP / "128x128.png")
    full_tile(ic.art, 256).save(DESKTOP / "128x128@2x.png")
    # the tray and the menu bar (shell.rs): the flat mark, which reads at 16 to 22 pt
    # beside the system's glyphs where the art's thin lines do not
    full_tile(ic.flat, 32).save(DESKTOP / "tray.png")
    DESKTOP_PLAYER.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(DESKTOP / "icon.ico", DESKTOP_PLAYER / "maktaba-player.ico")
    full_tile(ic.art, 256).save(DESKTOP_PLAYER / "maktaba-player.png")
    # the Player's own title bar draws its icon at 18 dp: the flat mark (PlayerFrame.kt)
    full_tile(ic.flat_master, 256).save(DESKTOP_PLAYER / "maktaba-player-frame.png")


def web(ic: Icons) -> None:
    WEB.mkdir(parents=True, exist_ok=True)
    full_tile(ic.at(32), 32).save(WEB / "favicon-32.png")
    # the desktop app's own title bar draws its icon at 16 px: the flat mark (DesktopFrame.tsx)
    full_tile(ic.flat, 32).save(WEB / "frame-32.png")
    for s in (192, 512):
        full_tile(ic.art, s).save(WEB / f"icon-{s}.png")
    # Maskable and Apple touch icons are square and opaque: the platform crops them.
    # A maskable icon may be cut to the inner 80% circle, so the art sits smaller.
    on_ground(ic.art_alpha, 512, 512, 0.8).convert("RGB").save(WEB / "maskable-512.png")
    sized(ic.art, 180).save(WEB / "apple-touch-icon.png")
    sizes = (16, 32, 48)
    full_tile(ic.at(48), 48).save(
        WEB_ROOT / "favicon.ico",
        sizes=[(s, s) for s in sizes],
        append_images=[full_tile(ic.at(s), s) for s in sizes],
    )


def tv_android(ic: Icons) -> None:
    for bucket, scale in DENSITIES.items():
        d = TV_ANDROID / f"mipmap-{bucket}"
        d.mkdir(parents=True, exist_ok=True)
        full_tile(ic.art, round(48 * scale), margin=0.04).save(d / "ic_launcher.png")
    # The leanback banner: 320x180 dp, drawn at xhdpi (640x360), the art and the name.
    banner = Image.new("RGBA", (640, 360), ART_NAVY + (255,))
    # Art and name as one group, centred, inside the 5% side margins.
    draw = ImageDraw.Draw(banner)
    font = ImageFont.truetype(str(AMIRI), 84)
    box = draw.textbbox((0, 0), "Maktaba", font=font)
    side, gap = 300, 0
    left = (640 - (side + gap + box[2] - box[0])) // 2
    banner.alpha_composite(sized(ic.art_alpha, side), (left, (360 - side) // 2))
    draw.text(
        (left + side + gap - box[0], (360 - (box[3] - box[1])) // 2 - box[1]),
        "Maktaba",
        font=font,
        fill=GOLD,
    )
    d = TV_ANDROID / "drawable-xhdpi"
    d.mkdir(parents=True, exist_ok=True)
    banner.convert("RGB").save(d / "app_banner.png")


def webos(ic: Icons) -> None:
    """LG's app icons (80 and 130 px, the launcher bar and the store) and the splash."""
    WEBOS.mkdir(parents=True, exist_ok=True)
    full_tile(ic.art, 80, margin=0.04).save(WEBOS / "icon.png")
    full_tile(ic.art, 130, margin=0.04).save(WEBOS / "largeIcon.png")
    on_ground(ic.art_alpha, 1920, 1080, 0.4).convert("RGB").save(
        WEBOS / "splash.png", optimize=True
    )


def tv_samsung(ic: Icons) -> None:
    TV_SAMSUNG.parent.mkdir(parents=True, exist_ok=True)
    on_ground(ic.art_alpha, 512, 423, 1.0).convert("RGB").save(
        TV_SAMSUNG, optimize=True
    )


def imageset(path: pathlib.Path, images: dict[str, Image.Image]) -> None:
    """Write an .imageset with one image per scale (keys are '1x' / '2x')."""
    path.mkdir(parents=True, exist_ok=True)
    entries = []
    for scale, im in images.items():
        name = f"{path.stem}@{scale}.png"
        im.save(path / name)
        entries.append({"filename": name, "idiom": "tv", "scale": scale})
    write_json(
        path / "Contents.json",
        {"images": entries, "info": {"author": "xcode", "version": 1}},
    )


def write_json(path: pathlib.Path, obj: object) -> None:
    path.write_text(json.dumps(obj, indent=2) + "\n")


def imagestack(
    path: pathlib.Path, w: int, h: int, mark: Image.Image, scales: tuple[int, ...]
) -> None:
    """A two-layer tvOS parallax icon: the art's navy ground behind, the art in front."""
    if path.exists():
        shutil.rmtree(path)
    path.mkdir(parents=True)
    layers = {"Back": None, "Front": mark}
    for layer, content in layers.items():
        lp = path / f"{layer}.imagestacklayer"
        lp.mkdir()
        write_json(lp / "Contents.json", {"info": {"author": "xcode", "version": 1}})
        images = {}
        for s in scales:
            if content is None:
                im = Image.new("RGB", (w * s, h * s), ART_NAVY)
            else:
                im = Image.new("RGBA", (w * s, h * s), (0, 0, 0, 0))
                side = h * s
                im.alpha_composite(
                    sized(content, side), ((w * s - side) // 2, (h * s - side) // 2)
                )
            images[f"{s}x"] = im
        imageset(lp / "Content.imageset", images)
    write_json(
        path / "Contents.json",
        {
            "layers": [{"filename": f"{n}.imagestacklayer"} for n in ("Front", "Back")],
            "info": {"author": "xcode", "version": 1},
        },
    )


def top_shelf(
    mark: Image.Image, w: int, scales: tuple[int, ...]
) -> dict[str, Image.Image]:
    """The library art behind the icon's art, for the tvOS top shelf."""
    art = Image.open(LIBRARY_ART).convert("RGB")
    out = {}
    for s in scales:
        W, H = w * s, 720 * s
        k = max(W / art.width, H / art.height)
        ground = art.resize(
            (round(art.width * k), round(art.height * k)), Image.LANCZOS
        )
        left, top = (ground.width - W) // 2, round((ground.height - H) * 0.35)
        ground = ground.crop((left, top, left + W, top + H))
        ground = Image.blend(ground, Image.new("RGB", ground.size, ART_NAVY), 0.45)
        out[f"{s}x"] = on_ground(mark, W, H, 0.7, ground).convert("RGB")
    return out


def tv_os(ic: Icons) -> None:
    mark = ic.art_alpha
    imagestack(TV_OS / "App Icon.imagestack", 400, 240, mark, (1, 2))
    imagestack(TV_OS / "App Icon - App Store.imagestack", 1280, 768, mark, (1,))
    for name, w in (("Top Shelf Image", 1920), ("Top Shelf Image Wide", 2320)):
        p = TV_OS / f"{name}.imageset"
        if p.exists():
            shutil.rmtree(p)
        imageset(p, top_shelf(mark, w, (1, 2)))
    assets = [
        {
            "filename": "App Icon - App Store.imagestack",
            "idiom": "tv",
            "role": "primary-app-icon",
            "size": "1280x768",
        },
        {
            "filename": "App Icon.imagestack",
            "idiom": "tv",
            "role": "primary-app-icon",
            "size": "400x240",
        },
        {
            "filename": "Top Shelf Image Wide.imageset",
            "idiom": "tv",
            "role": "top-shelf-image-wide",
            "size": "2320x720",
        },
        {
            "filename": "Top Shelf Image.imageset",
            "idiom": "tv",
            "role": "top-shelf-image",
            "size": "1920x720",
        },
    ]
    write_json(
        TV_OS / "Contents.json",
        {"assets": assets, "info": {"author": "xcode", "version": 1}},
    )


def adaptive_foreground(im: Image.Image, side: int) -> Image.Image:
    """An adaptive icon's 108 dp foreground: the art's arch and book inside the 66 dp
    safe circle, its edges fading into the background layer's navy (the same as its
    ground), so no mask shape crops the art's own edge."""
    fg = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    # the arch and book's farthest corners are 521 px from the art's centre: that radius
    # is the safe circle's 33 dp
    mk = round(side * (1024 / 1042) * 66 / 108)
    fg.alpha_composite(sized(im, mk), ((side - mk) // 2, (side - mk) // 2))
    return fg


def mark_foreground(mark: Image.Image, side: int) -> Image.Image:
    """The flat mark inside the 66 dp safe circle: Android's monochrome layer."""
    fg = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    mk = round(side * 0.62)
    fg.alpha_composite(sized(mark, mk), ((side - mk) // 2, (side - mk) // 2))
    return fg


def mobile(ic: Icons) -> None:
    """Prebuilt icons the mobile build copies over Capacitor's defaults after `cap add`."""
    res = MOBILE / "android-res"
    for bucket, scale in DENSITIES.items():
        d = res / f"mipmap-{bucket}"
        d.mkdir(parents=True, exist_ok=True)
        full_tile(ic.art, round(48 * scale), margin=0.04).save(d / "ic_launcher.png")
        circle = Image.new("RGBA", (round(48 * scale),) * 2, (0, 0, 0, 0))
        circle.alpha_composite(sized(ic.art, circle.width).convert("RGBA"))
        m = Image.new("L", circle.size, 0)
        ImageDraw.Draw(m).ellipse((0, 0, circle.width - 1, circle.height - 1), fill=255)
        circle.putalpha(m)
        circle.save(d / "ic_launcher_round.png")
        fg_side = round(108 * scale)
        adaptive_foreground(ic.art_alpha, fg_side).save(
            d / "ic_launcher_foreground.png"
        )
        mark_foreground(ic.flat_mark, fg_side).save(d / "ic_launcher_monochrome.png")
    values = res / "values"
    values.mkdir(parents=True, exist_ok=True)
    (values / "ic_launcher_background.xml").write_text(
        '<?xml version="1.0" encoding="utf-8"?>\n<resources>\n'
        '    <color name="ic_launcher_background">#020E1F</color>\n</resources>\n'
    )
    ios = MOBILE / "ios"
    ios.mkdir(parents=True, exist_ok=True)
    ic.art.save(ios / "AppIcon-512@2x.png")  # opaque 1024: the App Store rejects alpha


def android_native(ic: Icons) -> None:
    """The native Android apps (Player and Remote) share the phone icons, from their core: the
    adaptive icon's layers only (minSdk 26 always takes the adaptive icon). The Remote
    module's own foreground and monochrome layers, with its badge, win over core's."""
    src = MOBILE / "android-res"
    for d in src.glob("mipmap-*"):
        out = ANDROID_NATIVE / d.name
        out.mkdir(parents=True, exist_ok=True)
        for name in ("ic_launcher_foreground.png", "ic_launcher_monochrome.png"):
            shutil.copy2(d / name, out / name)
    (ANDROID_NATIVE / "values").mkdir(parents=True, exist_ok=True)
    shutil.copy2(
        src / "values" / "ic_launcher_background.xml",
        ANDROID_NATIVE / "values" / "ic_launcher_background.xml",
    )
    remote = remote_badge(ic.art_alpha)
    flat_remote = remote_badge(sized(ic.flat_mark, 1024), opaque=False)
    for bucket, scale in DENSITIES.items():
        out = ANDROID_REMOTE / f"mipmap-{bucket}"
        out.mkdir(parents=True, exist_ok=True)
        side = round(108 * scale)
        adaptive_foreground(remote, side).save(out / "ic_launcher_foreground.png")
        mark_foreground(flat_remote, side).save(out / "ic_launcher_monochrome.png")
    # the in-app logo (the start screens), a rounded tile of the art
    full_tile(ic.art, 512).save(ANDROID_LOGO)


def apple(ic: Icons) -> None:
    """The Apple apps' shared catalog (Player and Remote, iOS and macOS) and MaktabaKit's
    logo, which the Start screens show and the Roku channel builds its icons from."""
    icon = APPLE / "AppIcon.appiconset"
    ic.art.save(icon / "icon-1024.png")  # opaque: iOS rounds it
    for pt in (16, 32, 128, 256, 512):
        for scale in (1, 2):
            px = pt * scale
            name = f"mac-{pt}{'@2x' if scale == 2 else ''}.png"
            sized(ic.at(px), px).save(icon / name)
    remote = remote_badge(ic.art).convert("RGB")
    remote.save(APPLE / "RemoteIcon.appiconset" / "icon-1024.png")
    logo = APPLE / "LaunchLogo.imageset"
    for scale in (2, 3):
        full_tile(ic.art, 120 * scale).save(logo / f"launch-logo@{scale}x.png")
    full_tile(ic.art, 512).save(APPLE_LOGO)


def main() -> None:
    ic = Icons()
    desktop(ic)
    web(ic)
    tv_android(ic)
    tv_os(ic)
    webos(ic)
    tv_samsung(ic)
    mobile(ic)
    android_native(ic)
    apple(ic)
    print("icons written from", ART.relative_to(ROOT), "and", SOURCE.relative_to(ROOT))


if __name__ == "__main__":
    main()
