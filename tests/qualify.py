"""Decode simulated IQ over loopback and optionally measure sustained delivery."""
import argparse
import cmath
import json
import math
import os
import socket
import struct
import subprocess
import time


def message(reader, counters):
    header = reader.read(20)
    if len(header) != 20:
        raise RuntimeError("connection ended while reading header")
    version, kind, stream, seq, size = struct.unpack("<5I", header)
    if version != 0x020006A4 or size > 1 << 20:
        raise ValueError("invalid framing")
    expected = counters.get(stream, 0)
    if seq != expected:
        raise ValueError(f"stream {stream} expected {expected} received {seq}")
    counters[stream] = (seq + 1) & 0xffffffff
    data = reader.read(size)
    if len(data) != size:
        raise RuntimeError("short frame")
    return kind, stream, data


def decode(data, width):
    if width == 4:
        return [x[0] for x in struct.iter_unpack("<f", data)]
    if width == 1:
        return [(x - 128) / 128 for x in data]
    scale = 2 ** (8 * width - 1)
    return [int.from_bytes(data[i:i + width], "little", signed=True) / scale
            for i in range(0, len(data), width)]


def measure(pid):
    try:
        with open(f"/proc/{pid}/stat", encoding="ascii") as f:
            fields = f.read().rsplit(")", 1)[1].split()
        cpu = (int(fields[11]) + int(fields[12])) / os.sysconf("SC_CLK_TCK")
        rss = int(fields[21]) * os.sysconf("SC_PAGE_SIZE")
        return cpu, rss
    except FileNotFoundError:
        return None, None


def session(port, width, args, pid):
    counters = {}
    with socket.create_connection(("127.0.0.1", port), timeout=5) as sock, sock.makefile("rb") as f:
        sock.sendall(struct.pack("<3I", 0, 4, 0x020006A4))
        for expected in [0, 1]:
            kind, stream, _ = message(f, counters)
            if (kind, stream) != (expected, 0):
                raise ValueError("unexpected status")
        for key, value in [(100, width), (1, 1)]:
            sock.sendall(struct.pack("<4I", 2, 8, key, value))
        samples = 0
        started = None
        while True:
            kind, stream, data = message(f, counters)
            if (kind, stream, len(data)) != (99 + width, 1, 8192 * width):
                raise ValueError("unexpected IQ frame")
            if started is None:
                values = decode(data, width)
                for i in range(4096):
                    actual = complex(values[2*i], values[2*i+1])
                    expected = cmath.rect(90/128, math.tau * 10000 * i / args.rate)
                    if not abs(actual - expected) <= math.sqrt(2)/128:
                        raise ValueError(f"incorrect IQ at sample {i} for width {width}")
                print(f"width {width}: 4096 complex samples verified", flush=True)
                if width != 1 or args.seconds == 0:
                    return
                cpu0, rss = measure(pid)
                started = time.monotonic()
                report = started + 10
                continue
            samples += len(data) // 2
            now = time.monotonic()
            elapsed = now - started
            if now >= report or elapsed >= args.seconds:
                cpu, rss = measure(pid)
                print(json.dumps(dict(seconds=round(elapsed, 3), samples=samples,
                                      samples_per_second=round(samples / elapsed),
                                      requested=args.rate, sequence_gaps=0, rss_bytes=rss,
                                      cpu_percent=None if cpu is None else
                                      round(100 * (cpu - cpu0) / elapsed, 2))), flush=True)
                report = now + 10
            if elapsed >= args.seconds:
                if samples / elapsed < 0.98 * args.rate:
                    raise RuntimeError("delivery below 98% of requested rate")
                return


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("executable")
    parser.add_argument("--seconds", type=int, default=0, help="duration of U8 delivery test")
    parser.add_argument("--rate", type=int, default=2400000)
    args = parser.parse_args()
    if args.seconds < 0 or not 48000 <= args.rate <= 20000000:
        parser.error("invalid duration or tone rate")
    p = subprocess.Popen([args.executable, "-l", "127.0.0.1:0", "-r", str(args.rate)],
                         stderr=subprocess.PIPE)
    try:
        port = int(p.stderr.readline().split(b":")[-1])
        for width in [2, 3, 4, 1]:
            session(port, width, args, p.pid)
    finally:
        p.terminate()
        p.wait(timeout=5)


if __name__ == "__main__":
    main()
