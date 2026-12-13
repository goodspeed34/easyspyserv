"""Exercise recording playback and the ExtIO helper transport over TCP."""
import os
from pathlib import Path
import socket
import struct
import subprocess
import sys
import tempfile


def chunk(name, body):
    return name + struct.pack("<I", len(body)) + body + bytes(len(body) % 2)


def recording(samples, tag, bits, rf=False, extended=False):
    fmt = struct.pack("<HHIIHH", 65534 if extended else tag, 2, 48000,
                      48000 * bits // 4, bits // 4, bits)
    if extended:
        fmt += struct.pack("<HHII", 22, bits, 3, tag) + bytes.fromhex("00001000800000aa00389b71")
    body = chunk(b"JUNK", b"odd") + chunk(b"fmt ", fmt)
    body += chunk(b"auxi", bytes(32) + struct.pack("<I", 7100000))
    if rf:
        body += b"data" + bytes([255])*4 + samples
        ds = struct.pack("<QQQI", 40 + len(body), len(samples), len(samples)*4//bits, 0)
        return b"RF64" + bytes([255])*4 + b"WAVE" + chunk(b"ds64", ds) + body
    body += chunk(b"data", samples)
    return b"RIFF" + struct.pack("<I", 4 + len(body)) + b"WAVE" + body


def read(f, expected):
    version, kind, stream, seq, length = struct.unpack("<5I", f.read(20))
    assert version == 0x020006a4 and kind == expected
    b = f.read(length)
    assert len(b) == length
    return b


def check(args, fmt, want, finite=True, extio=False):
    p = subprocess.Popen([sys.argv[1], "-l", "127.0.0.1:0", *args], stderr=subprocess.PIPE)
    try:
        port = int(p.stderr.readline().split(b":")[-1])
        with socket.create_connection(("127.0.0.1", port), timeout=5) as sock, sock.makefile("rb") as f:
            sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
            info = struct.unpack("<12I", read(f, 0))
            sync = struct.unpack("<9I", read(f, 1))
            if not extio:
                assert info[2] == 48000 and sync[0] == 0 and sync[2] == 7100000
            for key, value in [(100, fmt), (1, 1)]:
                sock.sendall(struct.pack("<4I", 2, 8, key, value))
            got = b""
            while len(got) < len(want):
                data = read(f, 99 + fmt)
                assert data
                got += data
            assert got == want, (len(got), got[:16], len(want), want[:16])
            if finite:
                assert f.read(1) == b""
    finally:
        if os.name == "nt":
            # Let the server observe the client disconnect before termination.
            import time
            time.sleep(.2)
        p.terminate()
        p.wait(timeout=5)


with tempfile.TemporaryDirectory() as tmp:
    path = Path(tmp) / "test signal.wav"
    args = ["-d", "wav", "--file", str(path)]
    for fmt, width in [(1, 8), (2, 16), (3, 24)]:
        data = bytes(range(2 * fmt)) * 4099
        path.write_bytes(recording(data, 1, width, rf=fmt == 3, extended=fmt == 2))
        check(args, fmt, data)
    for bits, code in [(32, "f"), (64, "d")]:
        data = struct.pack("<"+code*2, .125, -.75)
        path.write_bytes(recording(data, 3, bits, rf=True))
        check(args, 4, struct.pack("<ff", .125, -.75))
    path.write_bytes(recording(struct.pack("<ii", 1 << 30, -(1 << 29)), 1, 32))
    check(args + ["--loop"], 4, struct.pack("<ff", .5, -.25)*8192, False)
    for extra in [["--rate", "1000000"], []]:
        if not extra:
            path.write_bytes(path.read_bytes()[:-1])
        assert subprocess.run([sys.argv[1], *args, *extra], timeout=3, capture_output=True).returncode == 2

    if len(sys.argv) == 4:
        host, dll = sys.argv[2:]
    elif os.name != "nt":
        host = Path(tmp) / "host"
        host.write_text("""#!/usr/bin/env python3
import struct, sys
assert sys.argv[2:] == ['100000000', '2400000']
sys.stdout.buffer.write(struct.pack('<ff', .5, -.25) * 4096)
sys.stdout.buffer.flush()
sys.stdin.buffer.read()
""")
        host.chmod(0o700)
        dll = path
    else:
        sys.exit(0)
    check(["-d", "extio", "--dll", str(dll), "--extio-host", str(host)],
          2, struct.pack("<hh", 16384, -8192)*4096, False, True)
