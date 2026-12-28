import unittest
from pathlib import Path

from render import render


class FirewallTests(unittest.TestCase):
    def setUp(self):
        self.template = Path(__file__).with_name("guard.nft.in").read_text()
        self.endpoint = {"address": "1.1.1.1", "port": 443}
        self.stream = {"security": "tls"}
        self.config = {"outbounds": [{"protocol": "vless", "settings": self.endpoint,
                                      "streamSettings": self.stream}]}

    def rules(self, connection="", ssh_port=""):
        return render(self.template, self.config, "991", connection, ssh_port)

    def test_default_rules(self):
        rules = self.rules()
        self.assertNotIn("@", rules)
        self.assertIn("meta skuid 991 ip daddr 1.1.1.1", rules)
        self.assertIn("th dport 443 accept", rules)
        self.assertIn("tcp sport { 22 } ct direction reply accept", rules)
        self.assertNotIn("ct state established", rules)
        self.assertIn("hook postrouting priority filter; policy drop", rules)
        self.assertIn('meta nfproto ipv4 oifname "xwvpn0" accept', rules)

    def test_current_ssh_and_extra_port(self):
        for prefix in ("", "::ffff:"):
            rules = self.rules(f"{prefix}192.0.2.1 41111 {prefix}192.0.2.2 2222", "22")
            self.assertIn("tcp sport { 22, 2222 } ct direction reply accept", rules)
            self.assertIn("ip saddr 192.0.2.2 ip daddr 192.0.2.1 tcp sport 2222 tcp dport 41111 accept", rules)
        rules = self.rules("2001:db8::1 41234 2001:db8::2 2222")
        self.assertIn("tcp sport { 2222 } ct direction reply accept", rules)
        self.assertIn("ip6 saddr 2001:db8::2 ip6 daddr 2001:db8::1 tcp sport 2222 tcp dport 41234 accept", rules)

    def test_invalid_input_is_rejected(self):
        for invalid in ("0", "65536", "22, 80", "22 } accept"):
            with self.assertRaises(ValueError):
                self.rules(ssh_port=invalid)
        for invalid in ("not an SSH tuple", "192.0.2.1 1234 ::1 22", "fe80::1%net 1234 fe80::2 22"):
            with self.assertRaises(ValueError):
                self.rules(connection=invalid)
        for address in ("127.0.0.1", "192.168.1.2", "ff02::1", "224.1.1.1", "vpn.example"):
            self.endpoint["address"] = address
            with self.assertRaises(ValueError):
                self.rules()

    def test_one_secure_outbound(self):
        self.stream["security"] = "none"
        with self.assertRaises(ValueError):
            self.rules()
        self.stream["security"] = "reality"
        self.rules()
        self.config["outbounds"].append({"protocol": "freedom"})
        with self.assertRaises(ValueError):
            self.rules()


if __name__ == "__main__":
    unittest.main()
