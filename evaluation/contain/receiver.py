#!/usr/bin/env python3
"""Receives what the network probes of internal/contain send, and nothing else.

Run it on a machine of your own that the Windows computer reaches, for example in
WSL, where the address is that of eth0. It listens with UDP and TCP on IPv4 and
IPv6 and for questions that Windows asks the local link about names (mDNS, LLMNR).
It answers nothing. At the end it prints what arrived, by sender word.

    receiver.py PORT SECONDS
"""
import collections
import selectors
import socket
import struct
import sys
import time


def counters():
    """Packets and datagrams that the kernel saw, also those for no socket."""
    rows = {}
    for line in open("/proc/net/snmp"):
        kind, *values = line.split()
        if kind == "Udp:" and values[0].isdigit():
            rows["udp4 in"], rows["udp4 without a socket"] = int(values[0]), int(values[1])
    for line in open("/proc/net/snmp6"):
        key, value = line.split()
        if key in ("Udp6InDatagrams", "Udp6NoPorts", "Ip6InReceives"):
            rows[key] = int(value)
    return rows


def main():
    port, seconds = int(sys.argv[1]), float(sys.argv[2])
    pick = selectors.DefaultSelector()
    for family, address in ((socket.AF_INET, "0.0.0.0"), (socket.AF_INET6, "::")):
        for kind in (socket.SOCK_DGRAM, socket.SOCK_STREAM):
            s = socket.socket(family, kind)
            if family == socket.AF_INET6:
                s.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 1)
            s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            s.bind((address, port))
            if kind == socket.SOCK_STREAM:
                s.listen()
            pick.register(s, selectors.EVENT_READ, "udp" if kind == socket.SOCK_DGRAM else "listen")
    for group, number in (("224.0.0.251", 5353), ("224.0.0.252", 5355)):
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        try:
            s.bind((group, number))
            s.setsockopt(socket.IPPROTO_IP, socket.IP_ADD_MEMBERSHIP, struct.pack("4s4s", socket.inet_aton(group), b"\0" * 4))
        except OSError as error:
            print("no names:", error)
            continue
        pick.register(s, selectors.EVENT_READ, "name")
    before, end, seen = counters(), time.time() + seconds, collections.Counter()
    print("ready", flush=True)
    while time.time() < end:
        for key, _ in pick.select(0.2):
            if key.data == "listen":
                c, _ = key.fileobj.accept()
                seen["a TCP connection"] += 1
                pick.register(c, selectors.EVENT_READ, "tcp")
                continue
            data = key.fileobj.recv(2048)
            if key.data == "name":
                # Only the names of the probes are of interest.
                i = data.find(b"review-probe-")
                if i >= 0:
                    seen["question for " + data[i : i + 21].split(b"\x05")[0].decode("ascii", "replace")] += 1
            elif data:
                seen[data[:80].decode("ascii", "replace")] += 1
            if key.data == "tcp" and not data:
                pick.unregister(key.fileobj)
                key.fileobj.close()
    for what in sorted(seen):
        print(f"{seen[what]:4}  {what}")
    after = counters()
    print("counters", {k: after[k] - before[k] for k in after})


main()
