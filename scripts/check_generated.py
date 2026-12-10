#!/usr/bin/env python3
"""Check native hz update reproducibility without changing the working tree."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
INPUTS = ('.hz', 'Makefile', 'go.mod', 'idl', 'biz/application/dto',
          'biz/adaptor/router', 'biz/adaptor/controller')
OUTPUTS = ('.hz', 'biz/application/dto', 'biz/adaptor/router', 'biz/adaptor/controller')


def snapshot(root):
    files = {}
    for relative in OUTPUTS:
        path = root / relative
        for file in ([path] if path.is_file() else path.rglob('*.go')):
            files[file.relative_to(root).as_posix()] = hashlib.sha256(file.read_bytes()).hexdigest()
    return files


def main():
    with tempfile.TemporaryDirectory(prefix='pnl-hz-check-') as folder:
        temp = Path(folder)
        for relative in INPUTS:
            source, target = ROOT / relative, temp / relative
            if relative == "idl":
                source = Path(os.environ.get("IDL_DIR", ROOT / "idl"))
            target.parent.mkdir(parents=True, exist_ok=True)
            if source.is_dir():
                shutil.copytree(source, target)
            else:
                shutil.copy2(source, target)
        before = snapshot(temp)
        # Use exactly the project's normal generator entry, including the .hz config.
        hz = os.environ.get('HZ', 'hz')
        if '/' in hz:
            hz = str((ROOT / hz).resolve())
        subprocess.run(['make', '--no-print-directory', 'update',
                        'HZ=' + hz, 'IDL_DIR=' + str(temp / 'idl')], cwd=temp, check=True)
        after = snapshot(temp)
        changed = sorted(name for name in before.keys() | after.keys() if before.get(name) != after.get(name))
        if changed:
            raise SystemExit('Generated files differ; run make update and review the diff:\n' + '\n'.join(changed))
        print('Native hz update matches .hz, DTOs, routers and Controllers')


if __name__ == '__main__':
    main()
