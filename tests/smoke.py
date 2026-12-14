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

# The built-in receiver produces +10 kHz. At 320 kS/s that is 32 bins
# above center in a 1024-point spectrum. Decimate IQ independently by four.
p = subprocess.Popen([exe, "-l", "127.0.0.1:0", "-r", "320000"], stderr=subprocess.PIPE)
try:
    port = int(p.stderr.readline().split(b":")[-1])
    with socket.create_connection(("127.0.0.1", port), timeout=5) as sock:
        with sock.makefile("rb") as f:
            sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
            frame(f, 0, 48)
            frame(f, 1, 36)
            for key, value in [(0, 5), (102, 2), (200, 1), (205, 1024), (1, 1)]:
                sock.sendall(struct.pack("<4I", 2, 8, key, value))
            pixels = frame(f, 301, 1024)
            assert pixels.index(max(pixels)) == 544
            frame(f, 100, 2048)
finally:
    p.terminate()
    p.wait(timeout=5)

# Two simultaneous listeners, one tuned to the test tone and one at full rate.
p = subprocess.Popen([exe, "-l", "127.0.0.1:0", "-r", "320000", "--max-clients=2"],
                     stderr=subprocess.PIPE)
try:
    port = int(p.stderr.readline().split(b":")[-1])
    addr = ("127.0.0.1", port)
    with socket.create_connection(addr, timeout=5) as a, socket.create_connection(addr, timeout=5) as b:
        with a.makefile("rb") as first, b.makefile("rb") as second:
            for client, reader in [(a, first), (b, second)]:
                client.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
                frame(reader, 0, 48)
                assert frame(reader, 1, 36)[:4] == bytes(4)
            for key, value in [(102, 2), (101, 100010000)]:
                a.sendall(struct.pack("<4I", 2, 8, key, value))
                sync = struct.unpack("<9I", frame(first, 1, 36))
            assert sync[2:5] == (100000000, 100010000, 100000000)
            for client in [a, b]:
                client.sendall(struct.pack("<4I", 2, 8, 1, 1))
            tuned = frame(first, 100, 2048)
            assert min(tuned[256::2]) >= 216 and max(tuned[256::2]) <= 220
            assert min(tuned[257::2]) >= 126 and max(tuned[257::2]) <= 130
            raw = frame(second, 100, 8192)
            assert min(raw) == 38 and max(raw) == 218
            a.shutdown(socket.SHUT_RDWR)
            frame(second, 100, 8192)
finally:
    p.terminate()
    status = p.wait(timeout=5)
    # Python's terminate() uses TerminateProcess on Windows, so a nonzero
    # process status is expected even when the test itself succeeded.
    if sys.platform != "win32":
        assert status == 0

# An idle client releases the sole slot. Continuous IQ is exempt from idle
# expiry but subject to the configured absolute session duration.
p = subprocess.Popen([exe, "-l", "127.0.0.1:0", "--read-only", "--idle-timeout=150ms",
                      "--session-timeout=800ms", "-r", "320000"], stderr=subprocess.PIPE)
try:
    port = int(p.stderr.readline().split(b":")[-1])
    for enable in [False, True]:
        with socket.create_connection(("127.0.0.1", port), timeout=3) as sock:
            with sock.makefile("rb") as f:
                sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
                frame(f, 0, 48)
                assert frame(f, 1, 36)[:4] == bytes(4)
                if enable:
                    sock.sendall(struct.pack("<4I", 2, 8, 1, 1))
                    data = f.read(100 * 8212)
                    assert 20 * 8212 < len(data) < 100 * 8212
                else:
                    assert f.read(1) == b""
finally:
    p.terminate()
    status = p.wait(timeout=5)
    if sys.platform != "win32":
        assert status == 0
