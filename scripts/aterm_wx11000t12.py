#!/usr/bin/env python3
"""Read status and send limited commands to a NEC Aterm WX11000T12.

The router exposes an undocumented local HTTP interface used by NEC's
"Aterm Home Network Link" app. Read-only requests work without auth;
set/exec requests use HTTP Basic auth (admin + the router's Web PW).

Usage:
  aterm_wx11000t12.py status
  aterm_wx11000t12.py devices
  aterm_wx11000t12.py support
  aterm_wx11000t12.py get PRODUCT_NAME_GET
  aterm_wx11000t12.py exec REBOOT_EXE --yes
  aterm_wx11000t12.py web-reboot --dry-run
  aterm_wx11000t12.py web-reboot --yes
  aterm_wx11000t12.py dhcp-list
  aterm_wx11000t12.py dhcp-add AA:BB:CC:DD:EE:FF 192.168.10.50
  aterm_wx11000t12.py dhcp-del AA:BB:CC:DD:EE:FF
  aterm_wx11000t12.py dns-show
  aterm_wx11000t12.py nextdns-set f7ac4b
  aterm_wx11000t12.py dns-unset

Environment:
  ATERM_HOST          default 192.168.10.1
  ATERM_USER          default admin
  ATERM_PASSWORD      Web PW (required for get/exec/web-reboot/dhcp-*)
  ATERM_PASSWORD_FILE Path to the Web PW file (takes precedence)
"""

import argparse
import base64
import ipaddress
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

HOST = os.environ.get("ATERM_HOST", "192.168.10.1")
USER = os.environ.get("ATERM_USER", "admin")
BASE = f"http://{HOST}/aterm_httpif.cgi"

SYS_MODES = {
    0: "ブリッジ",
    1: "PPPoEルータ",
    2: "ローカルルータ",
    3: "無線LAN子機",
    4: "無線LAN中継機",
    5: "MAP-E",
    6: "464XLAT",
    7: "DS-Lite",
    8: "固定IP1",
    9: "複数固定IP",
    10: "メッシュ中継機",
}


def read_password() -> str:
    path = os.environ.get("ATERM_PASSWORD_FILE")
    if path:
        try:
            with open(path, encoding="utf-8") as password_file:
                return password_file.read().rstrip("\r\n")
        except OSError:
            return ""
    return os.environ.get("ATERM_PASSWORD", "")


def post(path: str, req_id: str, auth: bool = False) -> str:
    headers = {
        "Content-Type": "application/x-www-form-urlencoded",
        "Accept-Language": "ja",
    }
    if auth:
        password = read_password()
        if not password:
            raise RuntimeError("ATERM_PASSWORD is not set")
        token = base64.b64encode(f"{USER}:{password}".encode()).decode()
        headers["Authorization"] = f"Basic {token}"
    body = urllib.parse.urlencode({"REQ_ID": req_id}).encode()
    request = urllib.request.Request(
        f"{BASE}/{path}", data=body, headers=headers, method="POST"
    )
    with urllib.request.urlopen(request, timeout=6) as response:
        return response.read().decode("utf-8", errors="replace")


def parse_kv(text: str) -> dict[str, str]:
    result = {}
    for line in text.splitlines():
        key, sep, value = line.partition("=")
        if sep:
            result[key] = value
    return result


def parse_devices(text: str) -> list[dict]:
    entries: dict[int, dict] = {}
    for key, value in parse_kv(text).items():
        match = re.fullmatch(r"ENTRY(\d+)_(.+)", key)
        if not match:
            continue
        entry = entries.setdefault(int(match.group(1)), {})
        field = match.group(2).lower()
        if field in {"rssi", "connected_time"}:
            entry[field] = int(value)
        else:
            entry[field] = value
    return [entries[number] for number in sorted(entries)]


def status() -> dict:
    product = parse_kv(post("getparamcmd_no_auth", "PRODUCT_NAME_GET"))
    mode = parse_kv(post("getparamcmd_no_auth", "SYS_MODE_GET"))
    devices = parse_devices(post("getparamcmd_no_auth", "DEV_INFO_GET"))
    mode_number = int(mode.get("SYSTEM_MODE", "-1"))
    return {
        "host": HOST,
        "product": product.get("PRODUCT_NAME"),
        "sys_mode": mode_number,
        "sys_mode_name": SYS_MODES.get(mode_number),
        "access_timer_url": parse_kv(
            post("getparamcmd_no_auth", "ACCESS_TIMER_URL_GET")
        ).get("ACCESS_TIMER_URL"),
        "aim_key": parse_kv(post("getparamcmd_no_auth", "AIM_KEY_GET")).get("AIM_KEY"),
        "device_count": len(devices),
    }


def support() -> dict[str, str]:
    return parse_kv(post("negotiate", "SUPPORT_IF_GET"))


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def web_login() -> tuple[str, str]:
    password = read_password()
    if not password:
        raise RuntimeError("ATERM_PASSWORD is not set")
    data = urllib.parse.urlencode(
        {"luci_username": USER, "luci_password": password}
    ).encode()
    request = urllib.request.Request(
        f"http://{HOST}/cgi-bin/gui", data=data, method="POST"
    )
    opener = urllib.request.build_opener(NoRedirect)
    try:
        response = opener.open(request, timeout=6)
    except urllib.error.HTTPError as exc:
        response = exc
    location = response.headers.get("Location", "")
    cookie = response.headers.get("Set-Cookie", "").split(";", 1)[0]
    match = re.search(r";stok=([0-9a-f]+)", location)
    if not cookie.startswith("sysauth=") or match is None:
        raise RuntimeError(f"login failed (HTTP {response.code})")
    return cookie, match.group(1)


def web_reboot(dry_run: bool) -> str:
    cookie, stok = web_login()
    url = (
        f"http://{HOST}/cgi-bin/gui/;stok={stok}"
        "/adm/system/reboot/control?reboot"
    )
    if dry_run:
        return url
    request = urllib.request.Request(url, headers={"Cookie": cookie})
    try:
        with urllib.request.urlopen(request, timeout=6) as response:
            return f"HTTP {response.status}"
    except urllib.error.URLError:
        return "connection closed (reboot started)"


def luci_post(path: str, payload: dict) -> object:
    cookie, stok = web_login()
    request = urllib.request.Request(
        f"http://{HOST}/cgi-bin/gui/;stok={stok}{path}",
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json", "Cookie": cookie},
        method="POST",
    )
    with urllib.request.urlopen(request, timeout=10) as response:
        body = response.read().decode()
    try:
        return json.loads(body)
    except json.JSONDecodeError as exc:
        raise RuntimeError("unexpected response from router") from exc


def dhcp_entries() -> list[dict]:
    return luci_post(
        "/adm/network/dhcp_assign/control",
        {
            "method": "get_s",
            "config": "vext_wdhcps",
            "section": "host",
            "params": {},
        },
    )


def dhcp_add(mac: str, ip: str) -> dict:
    mac = mac.upper()
    if not re.fullmatch(r"([0-9A-F]{2}:){5}[0-9A-F]{2}", mac):
        raise RuntimeError(f"invalid MAC address: {mac}")
    try:
        ipaddress.IPv4Address(ip)
    except ValueError as exc:
        raise RuntimeError(f"invalid IPv4 address: {ip}") from exc
    response = luci_post(
        "/adm/network/dhcp_assign_add/control",
        {
            "method": "add",
            "config": "vext_wdhcps",
            "section": "host",
            "params": {"mac": mac, "ip": ip},
        },
    )
    entry = next(
        (e for e in dhcp_entries() if str(e.get("mac", "")).upper() == mac), None
    )
    return {"response": response, "entry": entry}


def dhcp_del(mac: str) -> dict:
    mac = mac.upper()
    entry = next(
        (e for e in dhcp_entries() if str(e.get("mac", "")).upper() == mac), None
    )
    if entry is None:
        raise RuntimeError(f"DHCP reservation not found: {mac}")
    response = luci_post(
        "/adm/network/dhcp_assign/control",
        {
            "method": "del",
            "config": "vext_wdhcps",
            "section": entry[".name"],
            "apply": 1,
            "params": "",
        },
    )
    return {"response": response, "deleted": entry}


def dnsmasq_entry() -> dict:
    entries = luci_post(
        "/adm/network/lanv6_main/control",
        {
            "method": "get_s",
            "config": "dhcp",
            "section": "dnsmasq",
            "params": {},
        },
    )
    entry = next((e for e in entries if e.get(".type") == "dnsmasq"), None)
    if entry is None:
        raise RuntimeError("dnsmasq section not found")
    return entry


def dns_show() -> dict:
    entry = dnsmasq_entry()
    return {key: entry.get(key) for key in ("server", "noresolv", "resolvfile")}


def dns_set(servers: list[str]) -> dict:
    addresses = []
    for server in servers:
        try:
            addresses.append(str(ipaddress.ip_address(server)))
        except ValueError as exc:
            raise RuntimeError(f"invalid IP address: {server}") from exc
    entry = dnsmasq_entry()
    response = luci_post(
        "/adm/network/lanv6_main/control",
        {
            "method": "set",
            "config": "dhcp",
            "section": entry[".name"],
            "params": {"server": addresses, "noresolv": "1"},
        },
    )
    return {"response": response, "dns": dns_show()}


def nextdns_set(profile_id: str) -> dict:
    if not re.fullmatch(r"[0-9a-fA-F]{6}", profile_id):
        raise RuntimeError(f"invalid NextDNS profile ID: {profile_id}")
    suffix = f"{profile_id[:2]}:{profile_id[2:]}".lower()
    return dns_set([f"2a07:a8c0::{suffix}", f"2a07:a8c1::{suffix}"])


def dns_unset() -> dict:
    entry = dnsmasq_entry()
    deleted = luci_post(
        "/adm/network/lanv6_main/control",
        {
            "method": "del",
            "config": "dhcp",
            "section": entry[".name"],
            "option": "server",
            "apply": 1,
            "params": "",
        },
    )
    response = luci_post(
        "/adm/network/lanv6_main/control",
        {
            "method": "set",
            "config": "dhcp",
            "section": entry[".name"],
            "params": {"noresolv": "0"},
        },
    )
    return {"deleted": deleted, "response": response, "dns": dns_show()}


def main() -> int:
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("status")
    sub.add_parser("devices")
    sub.add_parser("support")
    get_parser = sub.add_parser("get")
    get_parser.add_argument("req_id")
    exec_parser = sub.add_parser("exec")
    exec_parser.add_argument("req_id")
    exec_parser.add_argument("--yes", action="store_true")
    reboot_parser = sub.add_parser("reboot")
    reboot_parser.add_argument("--yes", action="store_true")
    web_parser = sub.add_parser("web-reboot")
    web_parser.add_argument("--yes", action="store_true")
    web_parser.add_argument("--dry-run", action="store_true")
    sub.add_parser("dhcp-list")
    dhcp_add_parser = sub.add_parser("dhcp-add")
    dhcp_add_parser.add_argument("mac")
    dhcp_add_parser.add_argument("ip")
    dhcp_del_parser = sub.add_parser("dhcp-del")
    dhcp_del_parser.add_argument("mac")
    sub.add_parser("dns-show")
    dns_set_parser = sub.add_parser("dns-set")
    dns_set_parser.add_argument("servers", nargs="+")
    nextdns_set_parser = sub.add_parser("nextdns-set")
    nextdns_set_parser.add_argument("profile_id")
    sub.add_parser("dns-unset")
    args = parser.parse_args()

    try:
        if args.command == "status":
            print(json.dumps(status(), ensure_ascii=False, indent=2))
        elif args.command == "devices":
            devices = parse_devices(post("getparamcmd_no_auth", "DEV_INFO_GET"))
            print(
                json.dumps(
                    {"count": len(devices), "devices": devices},
                    ensure_ascii=False,
                    indent=2,
                )
            )
        elif args.command == "support":
            print(json.dumps(support(), ensure_ascii=False, indent=2))
        elif args.command == "get":
            print(post("getparamcmd", args.req_id, auth=True), end="")
        elif args.command == "exec":
            if not args.yes:
                print("exec needs --yes", file=sys.stderr)
                return 2
            print(post("execparamcmd", args.req_id, auth=True), end="")
        elif args.command == "reboot":
            if not args.yes:
                print("reboot needs --yes", file=sys.stderr)
                return 2
            print(post("execparamcmd", "REBOOT_EXE", auth=True), end="")
        elif args.command == "web-reboot":
            if not args.yes and not args.dry_run:
                print("web-reboot needs --yes or --dry-run", file=sys.stderr)
                return 2
            print(web_reboot(args.dry_run))
        elif args.command == "dhcp-list":
            print(json.dumps(dhcp_entries(), ensure_ascii=False, indent=2))
        elif args.command == "dhcp-add":
            print(json.dumps(dhcp_add(args.mac, args.ip), ensure_ascii=False, indent=2))
        elif args.command == "dhcp-del":
            print(json.dumps(dhcp_del(args.mac), ensure_ascii=False, indent=2))
        elif args.command == "dns-show":
            print(json.dumps(dns_show(), ensure_ascii=False, indent=2))
        elif args.command == "dns-set":
            print(json.dumps(dns_set(args.servers), ensure_ascii=False, indent=2))
        elif args.command == "nextdns-set":
            print(
                json.dumps(nextdns_set(args.profile_id), ensure_ascii=False, indent=2)
            )
        elif args.command == "dns-unset":
            print(json.dumps(dns_unset(), ensure_ascii=False, indent=2))
        return 0
    except RuntimeError as exc:
        print(exc, file=sys.stderr)
        return 2
    except urllib.error.HTTPError as exc:
        print(f"HTTP {exc.code}: {exc.read().decode(errors='replace')}", file=sys.stderr)
        return 1
    except urllib.error.URLError as exc:
        print(f"connection error: {exc.reason}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
