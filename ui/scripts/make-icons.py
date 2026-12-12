#!/usr/bin/env python3
"""Render the app icons from assets/*.svg (macOS only: swift, iconutil).

  assets/icon.svg          -> assets/AppIcon.icns   (FastPeer.app)
  assets/icon-windows.svg  -> assets/fastpeer.ico   (fastpeer.exe, via windows-version.py)

Run by hand after changing an SVG and commit the results; CI only uses them.
"""
from pathlib import Path
import struct
import subprocess
import tempfile

ASSETS = Path(__file__).resolve().parents[1] / 'assets'


RENDER = Path(__file__).resolve().with_name('render-svg.swift')


def render(svg, size, out):
    # AppKit draws on a transparent canvas; Quick Look thumbnails are opaque.
    subprocess.run(['swift', RENDER, svg, str(size), out], check=True)
    data = Path(out).read_bytes()
    width, height, depth, kind = struct.unpack('>IIBB', data[16:26])
    if (width, height) != (size, size) or kind != 6:
        raise SystemExit(f'{svg} rendered at {width}x{height}, color type {kind}; wanted {size} RGBA')


def main():
    with tempfile.TemporaryDirectory() as d:
        iconset = Path(d) / 'AppIcon.iconset'
        iconset.mkdir()
        for size in (16, 32, 128, 256, 512):
            render(ASSETS / 'icon.svg', size, iconset / f'icon_{size}x{size}.png')
            render(ASSETS / 'icon.svg', size * 2, iconset / f'icon_{size}x{size}@2x.png')
        subprocess.run(['iconutil', '-c', 'icns', iconset, '-o', ASSETS / 'AppIcon.icns'], check=True)

        # ICO with PNG entries (Windows Vista and later).
        images = []
        for size in (16, 20, 24, 32, 40, 48, 64, 256):
            png = Path(d) / f'win-{size}.png'
            render(ASSETS / 'icon-windows.svg', size, png)
            images.append((size, png.read_bytes()))
        header = struct.pack('<HHH', 0, 1, len(images))
        offset = 6 + 16 * len(images)
        entries, blobs = b'', b''
        for size, data in images:
            entries += struct.pack('<BBBBHHII', size % 256, size % 256, 0, 0, 1, 32, len(data), offset + len(blobs))
            blobs += data
        (ASSETS / 'fastpeer.ico').write_bytes(header + entries + blobs)


if __name__ == '__main__':
    main()
