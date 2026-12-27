"""Regenerate the small generated pictures used by internal/imaging tests.

    python3 evaluation/image/testdata.py

Needs Pillow with WebP and AVIF. Everything here is synthetic.
"""

import math
from pathlib import Path

from PIL import Image, PngImagePlugin

OUT = Path(__file__).resolve().parents[2] / "internal/imaging/testdata"


def scene(w, h):
    im = Image.new("RGB", (w, h))
    im.putdata(
        [
            (
                int(128 + 60 * math.sin(x / 9 + y / 31) + (x * y) % 17),
                int(110 + 50 * math.cos(y / 13) + (x * 7 + y * 3) % 23),
                int(140 + 70 * math.sin((x + y) / 21)),
            )
            for y in range(h)
            for x in range(w)
        ]
    )
    return im


XMP = b"""<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:photoshop="http://ns.adobe.com/photoshop/1.0/" photoshop:Headline="Harbour opening day">
<dc:title><rdf:Alt><rdf:li xml:lang="x-default">Lighthouse at Cape Winter</rdf:li></rdf:Alt></dc:title>
</rdf:Description></rdf:RDF></x:xmpmeta>"""


def main():
    OUT.mkdir(exist_ok=True)
    im = scene(160, 120)
    exif = Image.Exif()
    exif[0x010E] = "Ferry crossing at dawn"
    exif[0x010F], exif[0x0110], exif[0x0112] = "Example", "Example X100", 6
    exif.get_ifd(0x8769)[0x9003] = "2021:07:04 05:06:07"
    exif.get_ifd(0x8769)[0x829A] = (1, 250)
    exif.get_ifd(0x8825)[1] = "N"
    exif.get_ifd(0x8825)[2] = (12.0, 34.0, 56.0)
    im.save(OUT / "metadata.jpg", quality=80, exif=exif, xmp=XMP, comment=b"plain comment")
    im.save(OUT / "progressive.jpg", quality=80, progressive=True)
    im.save(OUT / "lossy.webp", quality=70, exif=exif, xmp=XMP)
    # Known colours: WebP stores a narrower range than JPEG and must be expanded.
    range_ = Image.new("RGB", (96, 32), (0, 0, 0))
    range_.paste((255, 255, 255), (32, 0, 64, 32))
    range_.paste((255, 0, 0), (64, 0, 96, 32))
    range_.save(OUT / "range.webp", quality=95)
    clear = im.convert("RGBA")
    clear.paste((0, 0, 0, 0), (0, 0, 40, 120))
    clear.save(OUT / "lossless.webp", lossless=True)
    im.resize((80, 60)).save(
        OUT / "animated.webp", save_all=True, append_images=[im.resize((80, 60)).rotate(180)], duration=80, quality=60
    )
    im.save(OUT / "interlaced.gif", interlace=1)
    im.save(OUT / "scene.avif", quality=50, exif=exif)
    im.resize((64, 64)).save(OUT / "png.ico", sizes=[(16, 16), (64, 64)])
    im.resize((32, 32)).convert("RGBA").save(OUT / "bmp.ico", sizes=[(32, 32)], bitmap_format="bmp")
    text = PngImagePlugin.PngInfo()
    text.add_text("Title", "Orchard survey map")
    text.add_itxt("Description", "Plot boundaries – north field", zip=True)
    text.add_text("Software", "ExampleDraw 3")
    im.save(OUT / "text.png", pnginfo=text)


if __name__ == "__main__":
    main()
