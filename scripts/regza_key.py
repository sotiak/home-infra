#!/usr/bin/env python3
"""Send a REGZA legacy remote key over HTTPS + Digest.

Runs inside the Home Assistant Core container, where curl and PyYAML are
available. HA's aiohttp/Python TLS stack cannot complete the handshake with
this TV, so curl does the request instead.
"""

import subprocess
import sys

import yaml

TV = "192.168.10.2"


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: regza_key.py <6-hex-key>", file=sys.stderr)
        return 2
    key = sys.argv[1]
    with open("/config/secrets.yaml", encoding="utf-8") as f:
        secrets = yaml.safe_load(f) or {}
    user = secrets.get("regza_user")
    password = secrets.get("regza_pass")
    if not user or not password:
        print("regza_user/regza_pass not found", file=sys.stderr)
        return 2
    result = subprocess.run(
        [
            "curl",
            "-sk",
            "--digest",
            "-u",
            f"{user}:{password}",
            "--max-time",
            "6",
            f"https://{TV}:4430/remote/remote.htm?key={key}",
        ],
        capture_output=True,
        text=True,
        timeout=10,
    )
    sys.stdout.write(result.stdout)
    sys.stderr.write(result.stderr)
    return result.returncode


if __name__ == "__main__":
    raise SystemExit(main())
