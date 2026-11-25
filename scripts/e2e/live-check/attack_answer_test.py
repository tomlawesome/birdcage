#!/usr/bin/env python3
"""Offline tests for the `answer` mode of attack.py (#187, owner decision 98).

Run as:  python3 -I scripts/e2e/live-check/attack_answer_test.py
(-I drops the script directory from sys.path, so attack.py is loaded by path.)

The synthetic answerer replaces Responder in the live check: it answers an
LLMNR (UDP 5355) or NBT-NS (UDP 137) query only when the name is one of the
canary's bait names, with one fixed address, and serves nothing. No network
is touched here: the answer logic is pure bytes in, bytes out.

Interface this suite fixes (the builder implements it in attack.py):
  answer_llmnr(datagram: bytes, names, address: str) -> bytes | None
  answer_nbns(datagram: bytes, names, address: str) -> bytes | None
      names is an iterable of bait names (matched case-insensitively);
      address a dotted-quad string. Return the reply datagram, or None to
      stay silent (non-bait name, a response, a malformed datagram). Never
      raise on junk input.
  attack.py answer <address> <name>[,<name>...]
      listens on UDP 5355 and UDP 137 on all interfaces; nothing else.
Wire shapes are those of internal/agent/poisoner/encode.go and parse.go.
"""
import importlib.util
import os
import re
import socket
import struct
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
ATTACK = os.path.join(HERE, "attack.py")
ADDR = "192.0.2.77"
ADDR_B = socket.inet_aton(ADDR)
NAMES = ["fs-lon-02", "fs-lon-07", "wpad"]   # two derived neighbours plus wpad


def load():
    spec = importlib.util.spec_from_file_location("attack_under_test", ATTACK)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def llmnr_query(name, qtype=1, qid=0x1234):
    qname = bytes([len(name)]) + name.encode() + b"\x00"
    return struct.pack(">HHHHHH", qid, 0, 1, 0, 0, 0) + qname + struct.pack(">HH", qtype, 1)


def nbns_query(name, qid=0x4321, suffix=0x00):
    raw = name.upper().encode().ljust(15, b" ") + bytes([suffix])
    enc = bytes([32]) + b"".join(bytes([0x41 + (b >> 4), 0x41 + (b & 15)]) for b in raw) + b"\x00"
    return struct.pack(">HHHHHH", qid, 0x0110, 1, 0, 0, 0) + enc + struct.pack(">HH", 0x20, 1)


class AnswerLogic(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_api_present(self):
        self.assertTrue(callable(getattr(self.m, "answer_llmnr", None)), "answer_llmnr missing")
        self.assertTrue(callable(getattr(self.m, "answer_nbns", None)), "answer_nbns missing")

    def test_llmnr_bait_name_gets_fixed_address(self):
        q = llmnr_query("fs-lon-02")
        r = self.m.answer_llmnr(q, NAMES, ADDR)
        self.assertIsNotNone(r)
        qid, flags, qd, an = struct.unpack(">HHHH", r[:8])
        self.assertEqual(qid, 0x1234)
        self.assertTrue(flags & 0x8000, "response bit")
        self.assertEqual(an, 1)
        self.assertEqual(qd, 1)
        self.assertEqual(r[-4:], ADDR_B)

    def test_llmnr_wpad_and_case_insensitive(self):
        self.assertIsNotNone(self.m.answer_llmnr(llmnr_query("wpad"), NAMES, ADDR))
        self.assertIsNotNone(self.m.answer_llmnr(llmnr_query("FS-LON-07"), NAMES, ADDR))
        self.assertIsNotNone(self.m.answer_llmnr(llmnr_query("wpad"), ["WPAD"], ADDR))

    def test_llmnr_other_name_is_ignored(self):
        for n in ("printer-01", "fs-lon-03", "wpad2", "isatap"):
            self.assertIsNone(self.m.answer_llmnr(llmnr_query(n), NAMES, ADDR), n)

    def test_llmnr_no_names_answers_nothing(self):
        self.assertIsNone(self.m.answer_llmnr(llmnr_query("wpad"), [], ADDR))

    def test_llmnr_ignores_responses_and_junk(self):
        resp = bytearray(llmnr_query("wpad"))
        resp[2] |= 0x80
        self.assertIsNone(self.m.answer_llmnr(bytes(resp), NAMES, ADDR))
        for junk in (b"", b"\x00", b"\xff" * 5, llmnr_query("wpad")[:14], os.urandom(64)[:3]):
            self.assertIsNone(self.m.answer_llmnr(junk, NAMES, ADDR))

    def test_nbns_bait_name_gets_fixed_address(self):
        r = self.m.answer_nbns(nbns_query("fs-lon-07"), NAMES, ADDR)
        self.assertIsNotNone(r)
        qid, flags = struct.unpack(">HH", r[:4])
        self.assertEqual(qid, 0x4321)
        self.assertTrue(flags & 0x8000, "response bit")
        self.assertEqual(struct.unpack(">H", r[6:8])[0], 1, "one answer record")
        self.assertEqual(r[-4:], ADDR_B)

    def test_nbns_wpad_and_case_insensitive(self):
        self.assertIsNotNone(self.m.answer_nbns(nbns_query("WPAD"), NAMES, ADDR))
        self.assertIsNotNone(self.m.answer_nbns(nbns_query("wpad"), ["Wpad"], ADDR))

    def test_nbns_other_name_is_ignored(self):
        for n in ("printer-01", "fs-lon-03", "workgroup"):
            self.assertIsNone(self.m.answer_nbns(nbns_query(n), NAMES, ADDR), n)

    def test_nbns_ignores_responses_and_junk(self):
        resp = bytearray(nbns_query("wpad"))
        resp[2] |= 0x80
        self.assertIsNone(self.m.answer_nbns(bytes(resp), NAMES, ADDR))
        for junk in (b"", b"\x00" * 3, b"\xff" * 20, nbns_query("wpad")[:20]):
            self.assertIsNone(self.m.answer_nbns(junk, NAMES, ADDR))

    def test_reply_parses_as_the_agent_would(self):
        # parse.go: a response needs the QR bit, and the name echoes the query.
        r = self.m.answer_llmnr(llmnr_query("wpad"), NAMES, ADDR)
        self.assertIn(b"\x04wpad\x00", r)


class AnswerSource(unittest.TestCase):
    """The answerer serves nothing: static limits on attack.py itself."""

    @classmethod
    def setUpClass(cls):
        cls.src = open(ATTACK).read()

    def test_usage_lists_answer(self):
        self.assertRegex(self.src.split('"""')[1], r"attack\.py answer\b")

    def test_main_dispatches_answer(self):
        self.assertRegex(self.src, r'c\s*==\s*"answer"')

    def test_only_the_two_bait_ports_are_bound(self):
        binds = re.findall(r"\.bind\(([^)]*)\)", self.src)
        self.assertTrue(binds, "answer mode never binds a socket")
        for b in binds:
            self.assertNotRegex(b, r"\b(445|139|80|443|21|23|3389)\b")

    def test_no_stream_server_or_credential_collection(self):
        self.assertNotRegex(self.src, r"\.listen\(|http\.server|socketserver|SOCK_STREAM.*bind")
        self.assertNotRegex(self.src, r"ntlmssp.*(hash|capture)|HTTPServer")

    def test_stdlib_only(self):
        mods = set(re.findall(r"^(?:import|from)\s+([A-Za-z_][\w]*)", self.src, re.M))
        std = set(sys.stdlib_module_names)
        self.assertEqual(sorted(m for m in mods if m not in std), [])


if __name__ == "__main__":
    unittest.main(verbosity=1)
