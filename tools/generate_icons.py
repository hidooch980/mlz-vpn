#!/usr/bin/env python3
"""Generate every SHAH icon from the text source tools/shah_logo.png.b64.

The logo (Shahin-Homa mix, transparent) is kept as base64 text so it can be
pushed through text-only paths; release CI runs this script before building
so Android, Windows, Linux and macOS all ship the SHAH icon without any
binary icon file being committed. Requires Pillow (CI installs it).
"""
import base64
import io
import os
import sys

try:
    from PIL import Image, ImageDraw
except ImportError:
    sys.exit("Pillow is required: python -m pip install pillow")

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BG = (7, 11, 22, 255)  # deep navy, matches the Aurora minimal theme


def load_logo() -> Image.Image:
    with open(os.path.join(ROOT, "tools", "shah_logo.png.b64")) as f:
        raw = base64.b64decode("".join(f.read().split()))
    return Image.open(io.BytesIO(raw)).convert("RGBA")


def compose(logo: Image.Image, size: int, pad_ratio: float, bg=BG, round_mask=False):
    canvas = Image.new("RGBA", (size, size), bg)
    inner = max(1, int(size * (1 - 2 * pad_ratio)))
    art = logo.copy()
    art.thumbnail((inner, inner), Image.LANCZOS)
    canvas.alpha_composite(art, ((size - art.width) // 2, (size - art.height) // 2))
    if round_mask:
        mask = Image.new("L", (size, size), 0)
        ImageDraw.Draw(mask).ellipse((0, 0, size, size), fill=255)
        canvas.putalpha(mask)
    return canvas


def save(img: Image.Image, *parts: str) -> None:
    path = os.path.join(ROOT, *parts)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    img.save(path, "PNG", optimize=True)


def main() -> None:
    logo = load_logo()
    transparent = (0, 0, 0, 0)

    # In-app assets (home logo, tray, theme).
    save(logo.resize((1024, 1024), Image.LANCZOS), "app/assets/icon/shah_logo.png")
    save(compose(logo, 1024, 0.08), "app/assets/icon/logo_shield.png")
    save(compose(logo, 1024, 0.08), "app/assets/icon/app_icon_1024.png")
    save(compose(logo, 1024, 0.22, bg=transparent),
         "app/assets/icon/adaptive_foreground_1024.png")
    save(Image.new("RGBA", (1024, 1024), BG),
         "app/assets/icon/adaptive_background_1024.png")
    mono = compose(logo, 1024, 0.22, bg=transparent)
    alpha = mono.split()[3]
    white = Image.new("RGBA", mono.size, (255, 255, 255, 0))
    white.putalpha(alpha)
    save(white, "app/assets/icon/monochrome_1024.png")

    # Android launcher mipmaps + adaptive layers.
    densities = {"mdpi": (48, 108), "hdpi": (72, 162), "xhdpi": (96, 216),
                 "xxhdpi": (144, 324), "xxxhdpi": (192, 432)}
    for name, (legacy, adaptive) in densities.items():
        base = f"app/android/app/src/main/res/mipmap-{name}"
        save(compose(logo, legacy, 0.08), base, "ic_launcher.png")
        save(compose(logo, legacy, 0.08, round_mask=True), base, "ic_launcher_round.png")
        save(Image.new("RGBA", (adaptive, adaptive), BG), base, "ic_launcher_background.png")
        save(compose(logo, adaptive, 0.22, bg=transparent), base, "ic_launcher_foreground.png")
        save(compose(white, adaptive, 0.0, bg=transparent), base, "ic_launcher_monochrome.png")

    # macOS app icon set.
    for size in (16, 32, 64, 128, 256, 512, 1024):
        save(compose(logo, size, 0.08),
             "app/macos/Runner/Assets.xcassets/AppIcon.appiconset",
             f"app_icon_{size}.png")

    # Windows .ico (multi-size).
    ico_path = os.path.join(ROOT, "app/windows/runner/resources/app_icon.ico")
    os.makedirs(os.path.dirname(ico_path), exist_ok=True)
    compose(logo, 256, 0.08).save(
        ico_path, format="ICO",
        sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)],
    )
    # Website + browser extension logos (also binary, also generated).
    save(logo.resize((512, 512), Image.LANCZOS), "website/assets/shah-logo.png")
    save(compose(logo, 128, 0.08), "browser-extension/icon128.png")

    print("SHAH icons generated from tools/shah_logo.png.b64")


if __name__ == "__main__":
    main()
