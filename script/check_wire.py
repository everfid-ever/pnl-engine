#!/usr/bin/env python3
"""在不修改工作树的情况下，核验 wire_gen.go 与当前 Provider/Wire Set 一致。"""
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
INPUTS = ("go.mod", "go.sum", "biz", "types", "pkg")
OUTPUT = "biz/application/wire_gen.go"


def main() -> int:
    wire = os.environ.get("WIRE", "wire")
    if "/" in wire:
        wire = str((ROOT / wire).resolve())
    with tempfile.TemporaryDirectory(prefix="pnl-wire-check-") as folder:
        temp = Path(folder)
        for relative in INPUTS:
            source, target = ROOT / relative, temp / relative
            if source.is_dir():
                shutil.copytree(source, target)
            else:
                shutil.copy2(source, target)
        before = (temp / OUTPUT).read_bytes()
        try:
            subprocess.run([wire, "./biz/application"], cwd=temp, check=True)
        except FileNotFoundError:
            raise SystemExit(f"wire tool not found: {wire}")
        after = (temp / OUTPUT).read_bytes()
        if before != after:
            raise SystemExit("wire_gen.go differs from Provider/Wire Sets; run make wire and review the diff")
    print("Wire generated Provider matches Provider/Wire Sets")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
