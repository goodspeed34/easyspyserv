"""Exercise private IQ and spectrum DDC settings over real loopback TCP."""
import socket
import struct
import subprocess
import sys

from qualify import message

IQ_RATE, IQ_DIV, FFT_RATE, FFT_DIV = range(0x45530101, 0x45530105)
CENTER = 14_100_000
RATE = 1_000_000


def check(port):
    with socket.create_connection(("127.0.0.1", port), timeout=4) as sock, sock.makefile("rb") as f:
        counters = {}

        def receive():
            return message(f, counters)

        def status(kind):
            while True:
                msg, stream, body = receive()
                if stream == 0:
                    assert msg == kind
                    return body

        def put(key, value):
            sock.sendall(struct.pack("<4I", 2, 8, key, value))

        def sync(key, value):
            put(key, value)
            return struct.unpack("<9I", status(1))

        def get(key, value):
            sock.sendall(struct.pack("<3I", 1, 4, key))
            assert status(3) == struct.pack("<2I", key, value)

        sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
        assert struct.unpack("<12I", status(0))[2:5] == (RATE, RATE, 6)
        status(1)
        get(IQ_RATE, 0)
        put(0, 5)
        put(100, 2)
        assert sync(IQ_DIV, 3)[5:7] == (CENTER-333333, CENTER+333333)
        assert sync(101, CENTER+450000)[3] == CENTER+333333
        sync(101, CENTER+9000)
        sync(FFT_DIV, 5)
        get(IQ_DIV, 3)
        get(FFT_DIV, 5)
        put(1, 1)
        phase = frames = spectra = 0
        while frames < 30 or spectra < 2:
            kind, stream, body = receive()
            if stream == 1:
                n, phase = divmod(phase+4096, 3)
                assert kind == 101 and len(body) == 4*n
                frames += 1
            else:
                assert (kind, stream, len(body)) == (301, 4, 1024)
                assert body.index(max(body)) == 563  # 10 kHz at 200 kS/s
                spectra += 1
        assert sync(IQ_RATE, 70000)[5:7] == (CENTER-465000, CENTER+465000)
        phase = 0
        for _ in range(25):
            kind, stream, body = receive()
            if stream == 1:
                n, phase = divmod(phase+4096*70000, RATE)
                assert kind == 101 and len(body) == 4*n
        get(IQ_RATE, 70000)
        get(IQ_DIV, 0)
        get(102, 0)
        get(FFT_DIV, 5)
        assert sync(FFT_RATE, 80000)[7:9] == (CENTER-460000, CENTER+460000)
        while True:
            kind, stream, body = receive()
            if stream == 4:
                assert kind == 301 and body.index(max(body)) == 640
                break
        sync(102, 2)
        get(IQ_RATE, 0)
        get(102, 2)
        get(FFT_RATE, 80000)
        assert sync(FFT_RATE, 0)[7:9] == (CENTER, CENTER)
        while True:
            kind, stream, body = receive()
            if stream == 1:
                assert kind == 101 and len(body) == 4096
                break


if __name__ == "__main__":
    p = subprocess.Popen([sys.argv[1], "-l", "127.0.0.1:0", "--read-only",
                          "-r", str(RATE), "-f", str(CENTER)], stderr=subprocess.PIPE)
    try:
        check(int(p.stderr.readline().split(b":")[-1]))
    finally:
        p.terminate()
        p.wait(timeout=5)
