#!/usr/bin/env python3
"""List, find, or execute a SwitchBot scene by name.

Usage:
  switchbot_scene.py --list
  switchbot_scene.py --find TVer
  switchbot_scene.py TVer

Reads switchbot_token/switchbot_secret from /config/secrets.yaml.
Runs inside the Home Assistant Core container.
"""

import base64
import hashlib
import hmac
import json
import sys
import time
import urllib.error
import urllib.request
import uuid

import yaml

API = "https://api.switch-bot.com/v1.1"


def auth_headers(token: str, secret: str) -> dict[str, str]:
    t = str(int(time.time() * 1000))
    nonce = str(uuid.uuid4())
    sign = base64.b64encode(
        hmac.new(
            secret.encode(),
            (token + t + nonce).encode(),
            hashlib.sha256,
        ).digest()
    ).decode()
    return {
        "Authorization": token,
        "sign": sign,
        "t": t,
        "nonce": nonce,
        "Content-Type": "application/json",
    }


def request(path: str, token: str, secret: str, method: str = "GET") -> dict:
    data = b"{}" if method == "POST" else None
    req = urllib.request.Request(
        API + path,
        data=data,
        headers=auth_headers(token, secret),
        method=method,
    )
    with urllib.request.urlopen(req, timeout=10) as response:
        return json.loads(response.read().decode())


def scenes(token: str, secret: str) -> list[dict]:
    data = request("/scenes", token, secret)
    return data.get("body") or []


def find_scene(items: list[dict], name: str) -> dict | None:
    for scene in items:
        if scene.get("sceneName") == name:
            return scene
    lowered = name.lower()
    for scene in items:
        if str(scene.get("sceneName", "")).lower() == lowered:
            return scene
    return None


def main() -> int:
    with open("/config/secrets.yaml", encoding="utf-8") as f:
        secrets = yaml.safe_load(f) or {}
    token = secrets.get("switchbot_token")
    secret = secrets.get("switchbot_secret")
    if not token or not secret:
        print("switchbot_token/switchbot_secret not found", file=sys.stderr)
        return 2

    args = sys.argv[1:]
    try:
        if args and args[0] == "--list":
            for scene in scenes(token, secret):
                print(f"{scene.get('sceneName')}\t{scene.get('sceneId')}")
            return 0

        find_only = False
        if args and args[0] == "--find":
            find_only = True
            args = args[1:]
        if len(args) != 1:
            print(
                "usage: switchbot_scene.py [--list|--find] <scene-name>",
                file=sys.stderr,
            )
            return 2

        name = args[0]
        items = scenes(token, secret)
        match = find_scene(items, name)
        if match is None:
            print(f"scene not found: {name}", file=sys.stderr)
            available = ", ".join(str(s.get("sceneName")) for s in items)
            print(f"available: {available}", file=sys.stderr)
            return 1

        if find_only:
            print(f"found: {match.get('sceneName')} {match.get('sceneId')}")
            return 0

        result = request(
            f"/scenes/{match['sceneId']}/execute",
            token,
            secret,
            method="POST",
        )
        print(json.dumps(result, ensure_ascii=False))
        return 0 if result.get("statusCode") == 100 else 1
    except urllib.error.HTTPError as exc:
        print(f"HTTP {exc.code}: {exc.read().decode(errors='replace')}", file=sys.stderr)
        return 1
    except urllib.error.URLError as exc:
        print(f"connection error: {exc.reason}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
