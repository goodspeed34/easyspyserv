"""All stream masks, per-stream sequence counters, AF controls and example client."""
import math
from pathlib import Path
import socket
import struct
import subprocess
import sys
import tempfile
import wave

exe = sys.argv[1]
AF = 0x45530001


def start():
    p = subprocess.Popen([exe, "-l", "127.0.0.1:0", "-r", "96000"],
                         stderr=subprocess.PIPE)
    return p, int(p.stderr.readline().split(b":")[-1])


def verify(mask, fmt):
    p, port = start()
    try:
        with socket.create_connection(("127.0.0.1", port), timeout=4) as sock, sock.makefile("rb") as f:
            counters = {}

            def frame():
                version, kind, stream, seq, n = struct.unpack("<5I", f.read(20))
                assert version == 0x020006a4 and n <= 1 << 20
                assert seq == counters.get(stream, 0)
                counters[stream] = seq+1
                data = f.read(n)
                assert n == len(data)
                return stream, kind, data

            def put(key, value):
                sock.sendall(struct.pack("<4I", 2, 8, key, value))

            sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
            assert frame()[:2] == (0, 0)
            assert frame()[:2] == (0, 1)
            put(0, mask)
            put(AF, fmt)
            put(AF+2, 2)
            put(AF+3, 11000)
            put(AF+4, 2100)
            for key, value in [(0, mask), (AF, fmt), (AF+1, 48000), (AF+2, 2),
                               (AF+3, 11000), (AF+4, 2100)]:
                sock.sendall(struct.pack("<3I", 1, 4, key))
                assert frame() == (0, 3, struct.pack("<2I", key, value))
            put(1, 1)
            if not mask:
                sock.sendall(struct.pack("<2I", 3, 0))
                assert frame() == (0, 2, b"")
                put(0, 2)
                mask = 2
            got = 0
            for _ in range(64):
                stream, kind, data = frame()
                assert mask & stream
                assert kind == {1: 100, 2: 199+fmt, 4: 301}[stream]
                assert len(data) == {1: 8192, 2: 480*fmt, 4: 1024}[stream]
                got |= stream
                if got == mask:
                    break
            assert got == mask
            if mask == 2:
                # Change the bandwidth during capture, drain older in-flight
                # frames and verify that the 1 kHz tone is filtered away.
                put(AF+4, 200)
                sock.sendall(struct.pack("<3I", 1, 4, AF+4))
                for _ in range(64):
                    if frame() == (0, 3, struct.pack("<2I", AF+4, 200)):
                        break
                else:
                    raise AssertionError("missing bandwidth acknowledgement")
                for _ in range(8):
                    stream, kind, data = frame()
                    assert stream == 2
                for i in range(0, len(data), fmt):
                    if fmt == 4:
                        v = struct.unpack_from("<f", data, i)[0]
                    elif fmt == 1:
                        v = (data[i]-128)/128
                    else:
                        v = int.from_bytes(data[i:i+fmt], "little", signed=True)/2**(8*fmt-1)
                    assert abs(v) < .01
    finally:
        p.terminate()
        p.wait(timeout=5)


for mode in range(8):
    verify(mode, 2)
for width in (1, 3, 4):
    verify(2, width)
assert b"-af-" not in subprocess.check_output([exe, "--help"])
for invalid in ("--af-sideband=usb", "--af-bandwidth=2700", "--af-rate=48000", "--af-offset=0"):
    assert subprocess.run([exe, invalid], capture_output=True, timeout=2).returncode == 2

with tempfile.TemporaryDirectory() as tmp:
    path = Path(tmp) / "audio.wav"
    for side, offset in [("usb", "9000"), ("lsb", "11000")]:
        p, port = start()
        try:
            subprocess.run([sys.executable, "examples/ssb.py", "--port", str(port), "--seconds", "1",
                            "--sideband", side, "--offset", offset, "--rate", "44100", str(path)],
                           check=True, timeout=6)
            with wave.open(str(path), "rb") as w:
                assert (w.getnframes(), w.getframerate(), w.getnchannels()) == (44100, 44100, 1)
                values = struct.unpack("<44100h", w.readframes(44100))
                amplitude = 2*sum(x*math.cos(2*math.pi*1000*i/44100) for i,x in enumerate(values[4410:]))/39690
                quadrature = 2*sum(x*math.sin(2*math.pi*1000*i/44100) for i,x in enumerate(values[4410:]))/39690
                assert 22000 < math.hypot(amplitude, quadrature) < 24000
        finally:
            p.terminate()
            p.wait(timeout=5)
