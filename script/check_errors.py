#!/usr/bin/env python3
"""核验错误码常量、HTTP 元数据和字面量 code 的一致性。"""
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CODE_FILE = ROOT / "types/errno/code.go"
META_FILE = ROOT / "pkg/httpx/response.go"


def fail(message: str) -> int:
    print(message, file=sys.stderr)
    return 1


def main() -> int:
    code_src = CODE_FILE.read_text()
    constants = {}
    for match in re.finditer(r'\b(Code\w+)\s*=\s*"([A-Z_]+)"', code_src):
        constants[match.group(1)] = match.group(2)
    if not constants:
        return fail("no error code constants found")

    meta_src = META_FILE.read_text()
    marker = "var codeMeta = map[string]codeMetaInfo{"
    start = meta_src.find(marker)
    if start < 0:
        return fail("codeMeta map not found")
    rest = meta_src[start + len(marker):]
    end = rest.find("\n}\n")
    if end < 0:
        return fail("codeMeta map closing brace not found")
    block = rest[:end]

    entries = re.findall(r"errorx\.(Code\w+)\s*:\s*\{(.*?)\},", block, re.S)
    names = [name for name, _ in entries]
    if len(names) != len(set(names)):
        return fail("duplicate codeMeta entries")

    missing = sorted(set(constants) - set(names))
    unknown = sorted(set(names) - set(constants))
    if missing:
        return fail("codes missing HTTP metadata: " + ", ".join(missing))
    if unknown:
        return fail("codeMeta contains unknown codes: " + ", ".join(unknown))

    for name, body in entries:
        status = re.search(r"Status:\s*(\d+)", body)
        message = re.search(r'Message:\s*"[^"]+"', body)
        if not status or not 400 <= int(status.group(1)) <= 599:
            return fail(f"{name}: invalid or missing Status")
        if not message:
            return fail(f"{name}: missing Message")

    literal = re.compile(r"errorx\.(?:New|Wrap)\(\s*\"", re.S)
    for path in ROOT.rglob("*.go"):
        text_path = path.as_posix()
        if "/.git/" in text_path or "/artifacts/" in text_path or "/biz/application/dto/" in text_path:
            continue
        text = path.read_text()
        match = literal.search(text)
        if match:
            line_no = text.count("\n", 0, match.start()) + 1
            return fail(f"{path.relative_to(ROOT)}:{line_no}: literal error code; use errorx.Code*")

    print("error codes, HTTP metadata and call sites are consistent")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
