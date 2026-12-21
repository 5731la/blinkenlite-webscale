#!/usr/bin/env python3
"""Counting listener for `make test-send`: accepts one TCP connection, ACKs
every 3096-byte frame, prints the total before exiting. Stands in for the real
device when TEST_DEVICE points at localhost."""
import socket
import sys

port = int(sys.argv[1]) if len(sys.argv) > 1 else 12340
max_frames = 20

s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", port))
s.listen(1)
s.settimeout(30)
c, _ = s.accept()
n = 0
buf = b""
while n < max_frames:
    d = c.recv(65536)
    if not d:
        break
    buf += d
    while len(buf) >= 3096 and n < max_frames:
        c.sendall(b"\x00")
        buf = buf[3096:]
        n += 1
print(f"frames_received={n}")
s.close()