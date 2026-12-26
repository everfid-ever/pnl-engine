#!/usr/bin/env python3
"""核验分层依赖方向，防止 Domain/Service/Mapper/Controller 越层引用。"""
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def module_path() -> str:
    match = re.search(r"^module\s+(\S+)", (ROOT / "go.mod").read_text(), re.M)
    if not match:
        raise SystemExit("module path not found in go.mod")
    return match.group(1)


# 每条规则描述一个分层的禁止依赖。模块内路径去掉 module 前缀后比较，
# 外部依赖（Hertz、net/http、database/sql）按导入路径前缀比较。
RULES = (
    (
        "biz/domain/",
        (
            "biz/adaptor",
            "biz/infra",
            "biz/application",
            "pkg/httpx",
            "github.com/cloudwego/hertz",
            "net/http",
            "database/sql",
        ),
        (),
    ),
    (
        "biz/application/service",
        (
            "biz/adaptor",
            "biz/infra",
            "biz/application",
            "pkg/httpx",
            "github.com/cloudwego/hertz",
            "net/http",
            "database/sql",
        ),
        ("biz/application/service", "biz/application/dto"),
    ),
    (
        "biz/infra/mapper/",
        (
            "biz/adaptor",
            "biz/application",
            "github.com/cloudwego/hertz",
            "net/http",
        ),
        (),
    ),
    (
        "biz/adaptor/controller",
        (
            "biz/domain",
            "biz/infra",
            "biz/application/service",
            "database/sql",
        ),
        (),
    ),
    (
        "types/",
        (
            "biz",
            "pkg",
            "github.com/cloudwego/hertz",
            "net/http",
            "database/sql",
        ),
        (),
    ),
    (
        "pkg/",
        ("biz",),
        # 仅 pkg/httpx 可依赖生成的 base.Meta，其余 pkg 不得依赖 biz。
        (("pkg/httpx", "biz/application/dto/base"),),
    ),
    (
        "cmd/",
        (
            "biz/adaptor",
            "biz/application/service",
            "biz/infra/mapper",
            "database/sql",
        ),
        (("cmd/pnl-consumer", "biz/adaptor/kafka"),),
    ),
)


def matches(import_path: str, pattern: str) -> bool:
    return import_path == pattern or import_path.startswith(pattern + "/")


def allows(rule, pkg: str, dep: str) -> bool:
    # allowed 项可以是导入前缀，也可以是 (所属包前缀, 导入前缀) 仅对该包放行。
    if isinstance(rule, tuple):
        owner, dep_prefix = rule
        return matches(pkg, owner) and matches(dep, dep_prefix)
    return matches(dep, rule)


def load_imports(module: str) -> list[tuple[str, list[str]]]:
    result = subprocess.run(
        ["go", "list", "-f", '{{.ImportPath}}|{{join .Imports " "}}', "./..."],
        cwd=ROOT,
        text=True,
        capture_output=True,
    )
    if result.returncode != 0:
        print(result.stderr.strip() or "go list failed", file=sys.stderr)
        raise SystemExit(1)
    packages = []
    for line in result.stdout.splitlines():
        pkg, _, deps = line.partition("|")
        if not pkg.startswith(module):
            continue
        relative = pkg[len(module) + 1:] if pkg != module else ""
        normalized = []
        for dep in deps.split():
            if dep == module:
                normalized.append("")
            elif dep.startswith(module + "/"):
                normalized.append(dep[len(module) + 1:])
            else:
                normalized.append(dep)
        packages.append((relative, normalized))
    return packages


def main() -> int:
    module = module_path()
    packages = load_imports(module)
    violations = []
    for pkg, imports in packages:
        for prefix, forbidden, allowed in RULES:
            if not pkg.startswith(prefix):
                continue
            for dep in imports:
                if any(allows(allow, pkg, dep) for allow in allowed):
                    continue
                for rule in forbidden:
                    if matches(dep, rule):
                        violations.append(
                            f"{pkg or '<root>'}: forbidden import {dep} by rule {prefix} -> {rule}"
                        )
    if violations:
        print("layer boundary violations:", file=sys.stderr)
        for violation in sorted(set(violations)):
            print("  " + violation, file=sys.stderr)
        return 1
    print("layer dependencies respect the domain/application/adaptor boundaries")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
