"""Prepare private staging files for install-xray-vless.sh."""
import getpass
import json
import sys
import unicodedata
from pathlib import Path
from urllib.parse import urlsplit

import yaml

HOME = Path.home()
CONFIG = HOME / ".config/xray-waybar"
XRAY = "/usr/local/lib/xray-waybar/xray"
WRAPPER = str(HOME / ".local/lib/xray-waybar-compat/xray")


def save(path, data):
    path.write_text(yaml.safe_dump(data, allow_unicode=True, sort_keys=False))


def prepare(work, repair):
    if repair:
        config = yaml.safe_load((CONFIG / "app.yaml").read_text())
        if not isinstance(config, dict) or not config.get("subscription_url"):
            sys.exit("В app.yaml нет ссылки на подписку.")
        if config.get("xray_bin") not in (None, "", "xray", XRAY, WRAPPER):
            sys.exit("В app.yaml указан другой xray_bin. Проверь конфигурацию.")
        if config.get("xray_port", 1080) != 1080 or not config.get("system_wide"):
            sys.exit("Для этого TUN нужны system_wide и SOCKS на порту 1080.")
        cache = Path(config.get("cache_file", "~/.cache/xray-waybar/servers.json")).expanduser()
        if cache != HOME / ".cache/xray-waybar/servers.json":
            sys.exit("Установщик не управляет нестандартным cache_file.")
    else:
        url = getpass.getpass("Ссылка на подписку (ввод скрыт) › ").strip()
        config = dict(subscription_url=url, system_wide=True, routing_profile="proxy-all",
                      pid_file="~/.cache/xray-waybar/xray.pid")
    url = config["subscription_url"]
    parts = urlsplit(url)
    if parts.scheme not in ("https", "http") or not parts.hostname or any(c.isspace() for c in url):
        sys.exit("Проверь ссылку на подписку.")
    config["xray_bin"] = XRAY
    config.setdefault("xhttp_failover", parts.scheme == "https")
    config.setdefault("test_url", "https://www.gstatic.com/generate_204")
    config.setdefault("test_timeout", 6000)
    config.setdefault("test_concurrency", 3)
    save(work / "app.yaml", config)
    # The staged Xray binary has no network capabilities on a fresh install.
    # In repair mode keep SO_MARK so tests can run with the old tunnel up.
    config.update(cache_file=str(work / "servers.json"), state_file=str(work / "state.json"),
                  system_wide=repair, xray_bin=XRAY if repair else str(work / "xray"))
    save(work / "staging.yaml", config)


def select(work, repair, pinned=False):
    servers = json.loads((work / "servers.json").read_text())["servers"]
    choices = {}
    for server in servers:
        if pinned and (server.get("protocol") != "vless"
                       or server.get("network") not in ("tcp", "xhttp")
                       or server.get("security") not in ("tls", "reality")
                       or server.get("allow_insecure")):
            continue
        name = server.get("name", "")
        if name.strip() and not any(unicodedata.category(c) in ("Cc", "Cs", "Zl", "Zp") for c in name):
            choices.setdefault(name, server)
    if not choices:
        sys.exit("В подписке нет подходящих серверов.")
    if repair:
        selected = (CONFIG / "selected").read_text().rstrip("\n")
        if selected not in choices:
            sys.exit("Сохранённый сервер пропал из подписки. Старое подключение сохранено.")
    else:
        for i, (name, server) in enumerate(choices.items(), 1):
            paths = 1 + len(server.get("xhttp_alternates", []))
            print(f"  {i:2}  {server['network'].upper():<7} ×{paths}  {name}")
        while True:
            choice = input("Номер сервера › ").strip()
            if choice.isdecimal() and len(choice) <= 6 and 1 <= int(choice) <= len(choices):
                selected = list(choices)[int(choice) - 1]
                break
            print("Введи номер из списка.")
    (work / "selected").write_text(selected + "\n")


if __name__ == "__main__":
    operation, directory, mode = sys.argv[1:]
    try:
        if operation == "select":
            select(Path(directory), mode == "repair", mode == "server")
        elif operation == "prepare":
            prepare(Path(directory), mode == "repair")
        else:
            sys.exit("Неизвестная операция.")
    except (OSError, ValueError, TypeError, yaml.YAMLError):
        sys.exit("Проверь app.yaml, кэш подписки и права доступа к файлам.")
