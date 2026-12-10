"""Generate local credentials without overwriting or printing existing secrets."""
import argparse
import os
from pathlib import Path
import secrets

parser = argparse.ArgumentParser()
parser.add_argument("--output", type=Path, default=Path(__file__).resolve().parents[1] / ".env")
args = parser.parse_args()
password, root_password, token = (secrets.token_hex(32) for _ in range(3))
content = (f"MYSQL_ROOT_PASSWORD={root_password}\nMYSQL_PASSWORD={password}\n"
           f"PNL_OPERATOR_TOKEN={token}\nPNL_HTTP_PORT=8080\n"
           f"PNL_MYSQL_DSN='pnl:{password}@tcp(127.0.0.1:3306)/pnl_engine'\n"
           "PNL_ADDR=127.0.0.1:8080\nPNL_RULES_FILE=config/rules.json\n"
           "PNL_REQUEST_TIMEOUT=30s\nPNL_SHUTDOWN_TIMEOUT=10s\n")
try:
    fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
except FileExistsError:
    parser.exit(1, "Refused to overwrite existing configuration.\n")
with os.fdopen(fd, "w") as handle:
    handle.write(content)
print("Created private local configuration; no credentials printed.")
