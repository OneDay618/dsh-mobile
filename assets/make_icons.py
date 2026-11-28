import os
from PIL import Image, ImageDraw, ImageFont

OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)))
SIZES = {
    "AppIcon60x60@2x.png": 120,
    "AppIcon60x60@3x.png": 180,
}

BG = (11, 13, 16)
ACCENT = (76, 141, 255)
FG = (232, 234, 237)


def font(size):
    for p in [
        r"C:\Windows\Fonts\seguisb.ttf",
        r"C:\Windows\Fonts\segoeuib.ttf",
        r"C:\Windows\Fonts\arialbd.ttf",
    ]:
        if os.path.exists(p):
            try:
                return ImageFont.truetype(p, size)
            except Exception:
                pass
    return ImageFont.load_default()


def make(size):
    s = size * 4
    img = Image.new("RGB", (s, s), BG)
    d = ImageDraw.Draw(img)
    # subtle radial glow
    for i in range(s // 2, 0, -4):
        alpha = int(40 * (1 - i / (s / 2)))
        if alpha <= 0:
            continue
        d.ellipse([s // 2 - i, s // 2 - i, s // 2 + i, s // 2 + i],
                  fill=(BG[0] + alpha // 4, BG[1] + alpha // 6, BG[2] + alpha // 3))
    f = font(int(s * 0.34))
    text = "DSH"
    bbox = d.textbbox((0, 0), text, font=f)
    tw, th = bbox[2] - bbox[0], bbox[3] - bbox[1]
    d.text(((s - tw) / 2 - bbox[0], (s - th) / 2 - bbox[1] - s * 0.02), text, font=f, fill=FG)
    # accent underline
    d.rounded_rectangle([s * 0.3, s * 0.66, s * 0.7, s * 0.685], radius=s * 0.012, fill=ACCENT)
    return img.resize((size, size), Image.LANCZOS)


for name, size in SIZES.items():
    img = make(size)
    path = os.path.join(OUT, name)
    img.save(path, "PNG")
    print("wrote", path, img.size)

# 1024 for reference / GitHub
make(1024).save(os.path.join(OUT, "icon-1024.png"), "PNG")
print("wrote icon-1024.png")
