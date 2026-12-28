"""Generate the server firewall from the actual pinned Xray dial target."""
import ipaddress
import json
import sys
from pathlib import Path


def port(value):
    number = int(value)
    if not 1 <= number <= 65535:
        raise ValueError("invalid port")
    return str(number)


def render(template, config, uid, connection, ssh_port):
    # All fields reaching nft are parsed numbers or canonical IP literals.
    outbound, = config["outbounds"]
    stream = outbound["streamSettings"]
    if (outbound["protocol"] != "vless" or config.get("observatory")
            or config.get("routing", {}).get("balancers")
            or stream["security"] not in ("tls", "reality")
            or stream.get("tlsSettings", {}).get("allowInsecure")):
        raise ValueError("expected one fixed VLESS endpoint")
    endpoint = outbound["settings"]
    address = ipaddress.IPv4Address(endpoint["address"])
    if not address.is_global or address.is_multicast or int(uid) <= 0:
        raise ValueError("invalid endpoint or service UID")
    session = ""
    ports = set()
    if connection:
        remote, source, local, dest = connection.split()
        if "%" in remote or "%" in local:
            raise ValueError("scoped SSH addresses are unsupported")
        peer = ipaddress.ip_address(remote)
        host = ipaddress.ip_address(local)
        if peer.version == 6 and peer.ipv4_mapped:
            peer = peer.ipv4_mapped
        if host.version == 6 and host.ipv4_mapped:
            host = host.ipv4_mapped
        if host.version != peer.version:
            raise ValueError("SSH address family mismatch")
        # A session established before conntrack was loaded may have the
        # wrong direction. Keep only its exact response tuple reachable.
        family = "ip" if peer.version == 4 else "ip6"
        session = (f"{family} saddr {host} {family} daddr {peer} "
                   f"tcp sport {port(dest)} tcp dport {port(source)} accept")
        ports.add(port(dest))
    if ssh_port or not ports:
        ports.add(port(ssh_port or 22))
    fields = {
        "UID": str(int(uid)), "IP": str(address), "PORT": port(endpoint["port"]),
        "SSH": "{ " + ", ".join(sorted(ports)) + " }", "SESSION": session,
    }
    for key, value in fields.items():
        template = template.replace(f"@{key}@", value)
    return template


if __name__ == "__main__":
    try:
        config, uid, connection, ssh_port = sys.argv[1:]
        rules = render(Path(__file__).with_name("guard.nft.in").read_text(),
                       json.loads(Path(config).read_text()), uid, connection, ssh_port)
        sys.stdout.write(rules)
    except (ValueError, KeyError, TypeError):
        sys.exit("Не удалось проверить адрес VPN или параметры SSH. Маршруты не изменены.")
