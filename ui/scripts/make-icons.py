#!/usr/bin/env python3
"""Render the app icons from assets/*.svg (macOS only: qlmanage, iconutil).

  assets/icon.svg          -> assets/AppIcon.icns   (FastPeer.app)
  assets/icon-windows.svg  -> assets/fastpeer.ico   (fastpeer.exe, via windows-version.py)

Run by hand after changing an SVG and commit the results; CI only uses them.
"""
from pathlib import Path
import shutil
import struct
import subprocess
import tempfile

ASSETS = Path(__file__).resolve().parents[1] / 'assets'


def render(svg, size, out):
    with tempfile.TemporaryDirectory() as d:
        subprocess.run(['qlmanage', '-t', '-s', str(size), '-o', d, svg],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        png = Path(d) / (Path(svg).name + '.png')
        width, height = struct.unpack('>II', png.read_bytes()[16:24])
        if (width, height) != (size, size):
            raise SystemExit(f'{svg} rendered at {width}x{height}, wanted {size}')
        shutil.move(png, out)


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
