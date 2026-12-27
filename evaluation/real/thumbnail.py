"""Decode only bounded WebP pixels. Emit fixed-size RGB, never source bytes."""

import base64
import ctypes as c
import tempfile
import os
from isolate import restrict


def decode(data):
    lib = c.CDLL("libwebp.so.7")
    w, h = c.c_int(), c.c_int()
    if not lib.WebPGetInfo(data, len(data), c.byref(w), c.byref(h)):
        return b""
    width, height = w.value, h.value
    if not (0 < width <= 8192 and 0 < height <= 8192 and width * height <= 16000000):
        return b""
    size = width * height * 3
    rgb = c.create_string_buffer(size)
    lib.WebPDecodeRGBInto.restype = c.c_void_p
    if not lib.WebPDecodeRGBInto(data, len(data), rgb, size, width * 3):
        return b""
    step = max(width, height) / 320
    pixels = bytearray(b"\xf4" * 320 * 320 * 3)
    for y in range(int(height / step)):
        for x in range(int(width / step)):
            i = (int(y * step) * width + int(x * step)) * 3
            j = (y * 320 + x) * 3
            pixels[j : j + 3] = rgb[i : i + 3]
    return pixels


def thumbnail(data):
    c.CDLL("libwebp.so.7")
    with tempfile.TemporaryDirectory() as tmp, tempfile.TemporaryFile() as out:
        pid = os.fork()
        if pid == 0:
            try:
                os.chdir(tmp)
                restrict()
                out.write(decode(data))
                out.flush()
            finally:
                os._exit(0)
        os.waitpid(pid, 0)
        out.seek(0)
        pixels = out.read(320 * 320 * 3 + 1)
        if len(pixels) == 320 * 320 * 3:
            return base64.b64encode(pixels).decode()
