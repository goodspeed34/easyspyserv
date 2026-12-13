"""Five simultaneous CW IQ and USB consumers on a synthetic loopback receiver."""
import argparse
import cmath
from concurrent.futures import ThreadPoolExecutor
import json
import math
from pathlib import Path
import socket
import struct
import subprocess
import tempfile
import time
import wave

from qualify import measure, message

CENTER = 14_100_000
CW = 14_035_000
# Illustrative dial frequencies and distinct in-band audio markers, in Hz.
USB = [("FT8-A", 14_074_000, 900), ("FT4", 14_080_000, 1300),
       ("FT8-B", 14_090_000, 2100), ("WSPR", 14_095_600, 1500)]
AF = 0x45530001
IQ_RATE = 0x45530101


def probes(iq_rate):
    # Leave a transition band when the output Nyquist limit is 35 kHz.
    edge = 35000 if not iq_rate or iq_rate >= 80000 else 30000
    return [-edge, 0, edge]


def source(path, rate, iq_rate):
    # All tones are multiples of 100 Hz, so 10 ms loops without a phase jump.
    tones = [CW + hz - CENTER for hz in probes(iq_rate)]
    tones.extend(dial + hz - CENTER for _, dial, hz in USB)
    data = bytearray()
    for i in range(rate // 100):
        z = sum(cmath.rect(14, math.tau * hz * i / rate) for hz in tones)
        data.extend((128 + round(z.real), 128 + round(z.imag)))
    with wave.open(str(path), "wb") as out:
        out.setparams((2, 1, rate, 0, "NONE", ""))
        out.writeframes(data)


def verify(data, rate, marker, iq_rate):
    iq = marker is None
    fmt = "<hh" if iq else "<h"
    # Ignore filter startup and take a coherent one-second observation.
    samples = [complex(*pair) for pair in struct.iter_unpack(fmt, data)][-rate:]
    if len(samples) != rate:
        raise RuntimeError("short observation")
    levels = {}
    for hz in probes(iq_rate) if iq else [row[2] for row in USB]:
        step = -math.tau * hz / rate
        value = sum(x * cmath.rect(1, step*i) for i, x in enumerate(samples))
        amplitude = abs(value) * (1 if iq else 2) / (rate * 32768)
        levels[hz] = 20 * math.log10(max(amplitude, 1e-12))
    wanted = levels[0 if iq else marker]
    if abs(wanted - 20*math.log10(14/128)) > 1:
        raise RuntimeError(f"wrong center level {levels}")
    if iq:
        if min(levels.values()) < wanted - 6:
            raise RuntimeError(f"weak CW edge {levels}")
        return {"edge_db": [round(levels[f] - wanted, 2) for f in probes(iq_rate) if f]}
    rejection = wanted - max(v for f, v in levels.items() if f != marker)
    if rejection < 35:
        raise RuntimeError(f"unexpected audio marker {levels}")
    return {"tone_hz": marker, "other_markers_down_db": round(rejection, 1)}


def listen(port, rate, depth, client, window, seconds, iq_rate):
    name, dial, marker = client
    iq = marker is None
    target = (iq_rate or rate >> depth) if iq else 48000
    selector = (IQ_RATE, iq_rate) if iq_rate else (102, depth)
    stride = 4 if iq else 2
    settings = ([(0, 1), (100, 2), selector, (101, dial)] if iq else
                [(0, 2), (AF, 2), (AF+1, target), (AF+2, 1),
                 (AF+3, dial-CENTER), (AF+4, 3000)])
    with socket.create_connection(("127.0.0.1", port), timeout=5) as sock, sock.makefile("rb") as f:
        counters = {}
        sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
        for kind in (0, 1):
            if message(f, counters)[:2] != (kind, 0):
                raise RuntimeError("handshake failed")
        for key, value in settings + [(1, 1)]:
            sock.sendall(struct.pack("<4I", 2, 8, key, value & 0xffffffff))
        payload = bytearray()
        frames = count = wire = phase = 0
        start, stop = window
        while True:
            kind, stream, body = message(f, counters)
            now = time.monotonic()
            if stream == 0:
                continue
            pairs, phase = divmod(phase + 4096*target, rate)
            if (kind, stream, len(body)) != ((101, 1, pairs*4) if iq else (201, 2, 960)):
                raise RuntimeError(f"invalid frame for {name}")
            if now < start:
                continue
            if now >= stop:
                break
            frames += 1
            wire += 20 + len(body)
            count += len(body) // stride
            if len(payload) < 2 * target * stride:
                payload.extend(body)
        if abs(count / seconds / target - 1) > 0.02:
            raise RuntimeError(f"{name} delivered {count / seconds} expected {target}")
    return name, {"samples_s": round(count / seconds, 1), "frames": frames, "wire": wire,
                  **verify(payload, target, marker, iq_rate)}


def run(exe, path, rate, seconds, iq_rate):
    depth = max(d for d in range(7) if rate >> d >= 70000)
    source(path, rate, iq_rate)
    cmd = [exe, "-l", "127.0.0.1:0", "--max-clients=5", "-d", "wav",
           "--file", str(path), "--loop", "-f", str(CENTER)]
    p = subprocess.Popen(cmd, stderr=subprocess.PIPE)
    try:
        port = int(p.stderr.readline().split(b":")[-1])
        with ThreadPoolExecutor(max_workers=5) as pool:
            start = time.monotonic() + 1
            stop = start + seconds
            tasks = [pool.submit(listen, port, rate, depth, c, (start, stop), seconds, iq_rate)
                     for c in [("CW", CW, None), *USB]]
            time.sleep(max(0, start-time.monotonic()))
            cpu0, _ = measure(p.pid)
            time.sleep(max(0, stop-time.monotonic()))
            cpu, rss = measure(p.pid)
            results = dict(task.result() for task in tasks)
        wire = sum(row.pop("wire") for row in results.values())
        print(json.dumps(dict(rate=rate, depth=None if iq_rate else depth, seconds=seconds,
                              iq_target=iq_rate or rate >> depth, cw_probes=probes(iq_rate),
                              clients=results,
                              mbps=round(8*wire/seconds/1e6, 3), rss=rss,
                              cpu_percent=round(100*(cpu-cpu0)/seconds, 2)
                              if cpu is not None else None), indent=2), flush=True)
    finally:
        p.terminate()
        p.wait(timeout=5)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("executable")
    parser.add_argument("--seconds", type=int, default=30)
    parser.add_argument("--iq-rate", type=int, default=0,
                        help="exact IQ pairs/s, e.g. 80000 (default uses legacy stages)")
    args = parser.parse_args()
    if args.iq_rate and not 70000 <= args.iq_rate <= 1000000:
        parser.error("this CW test needs an IQ rate from 70000 through 1000000")
    if args.seconds < 3:
        parser.error("use at least three seconds")
    with tempfile.TemporaryDirectory() as tmp:
        for capture in (1000000, 5000000):
            run(args.executable, Path(tmp)/"synthetic.wav", capture, args.seconds, args.iq_rate)
