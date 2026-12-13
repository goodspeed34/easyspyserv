"""Run from project root after building the executable."""
import socket
import struct
import subprocess
import sys


def frame(f, kind, size):
    version, msg, stream, seq, n = struct.unpack("<5I", f.read(20))
    assert (version, msg, n) == (0x020006a4, kind, size)
    body = f.read(n)
    assert len(body) == n
    return body


exe = sys.argv[1]
for arg in ["-h", "--help", "-V", "--version", "--list-devices"]:
    assert subprocess.check_output([exe, arg])
for arg in ["--unknown", "--device=exec", "--rate=0", "unexpected"]:
    assert subprocess.run([exe, arg], capture_output=True).returncode == 2

p = subprocess.Popen([exe, "-l", "127.0.0.1:0", "-d", "exec", "--",
                      sys.executable, "examples/driver.py"], stderr=subprocess.PIPE)
try:
    port = int(p.stderr.readline().split(b":")[-1])
    with socket.create_connection(("127.0.0.1", port), timeout=5) as sock:
        with sock.makefile("rb") as f:
            sock.sendall(struct.pack("<7I", 0, 4, 0x020006a4, 2, 8, 1, 1))
            frame(f, 0, 48)
            frame(f, 1, 36)
            assert frame(f, 100, 8192)[:4] == bytes([208, 128, 128, 208])
finally:
    p.terminate()
    p.wait(timeout=5)

# Verify both TCP hops, including the upstream's big-endian commands.
with socket.socket() as listener:
    listener.bind(("127.0.0.1", 0))
    listener.listen()
    listener.settimeout(5)
    upstream = "127.0.0.1:%d" % listener.getsockname()[1]
    p = subprocess.Popen([exe, "-l", "127.0.0.1:0", "-d", "rtl_tcp", "-u", upstream],
                         stderr=subprocess.PIPE)
    try:
        port = int(p.stderr.readline().split(b":")[-1])
        with socket.create_connection(("127.0.0.1", port), timeout=5) as sock:
            with sock.makefile("rb") as f:
                sock.sendall(struct.pack("<7I", 0, 4, 0x020006a4, 2, 8, 1, 1))
                frame(f, 0, 48)
                frame(f, 1, 36)
                radio, _ = listener.accept()
                with radio, radio.makefile("rb") as control:
                    radio.settimeout(5)
                    radio.sendall(b"RTL0" + bytes(8))
                    assert control.read(10) == struct.pack(">BIBI", 2, 2400000, 1, 100000000)
                    samples = bytes(range(256)) * 32
                    radio.sendall(samples)
                    assert frame(f, 100, 8192) == samples
    finally:
        p.terminate()
        p.wait(timeout=5)
