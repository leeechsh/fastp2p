"""Build the Windows PE icon and version resources for the tray (MinGW binutils)."""
from pathlib import Path
import re
import subprocess
import tempfile

ui = Path(__file__).resolve().parents[1]
version = (ui / 'VERSION').read_text().strip()
if not re.fullmatch(r'\d+\.\d+\.\d+', version):
    raise SystemExit('invalid FastPeer version')
numbers = version.replace('.', ',') + ',0'
icon = (ui / 'assets' / 'fastpeer.ico').as_posix()
resource = f'''1 ICON "{icon}"
1 VERSIONINFO
FILEVERSION {numbers}
PRODUCTVERSION {numbers}
FILEOS 0x40004
FILETYPE 1
BEGIN
 BLOCK "StringFileInfo"
 BEGIN
  BLOCK "040904b0"
  BEGIN
   VALUE "FileDescription", "FastPeer"
   VALUE "FileVersion", "{version}"
   VALUE "OriginalFilename", "fastpeer.exe"
   VALUE "ProductName", "FastPeer"
   VALUE "ProductVersion", "{version}"
  END
 END
 BLOCK "VarFileInfo"
 BEGIN
  VALUE "Translation", 0x0409, 1200
 END
END
'''
with tempfile.TemporaryDirectory() as tmp:
    rc = Path(tmp) / 'fastpeer.rc'
    rc.write_text(resource, encoding='ascii')
    subprocess.run(['x86_64-w64-mingw32-windres', '-i', str(rc), '-O', 'coff',
                    '-o', str(ui / 'version_windows_amd64.syso')], check=True)
