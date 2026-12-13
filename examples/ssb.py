"""Receive EasySpyServ single-sideband audio as a mono 16-bit WAV file."""
import argparse
import socket
import struct
import wave

AF = 0x45530001


def receive(f):
    header = f.read(20)
    if not header:
        return None
    version, kind, stream, seq, n = struct.unpack("<5I", header)
    if version >> 24 != 2 or n > 1 << 20:
        raise ValueError("unexpected message header")
    data = f.read(n)
    if len(data) != n:
        raise EOFError("truncated frame")
    return kind, stream, seq, data


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", help="output WAV path")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=5555)
    parser.add_argument("--sideband", choices=["usb", "lsb"], default="usb")
    parser.add_argument("--offset", type=int, default=0, help="carrier minus receiver center, Hz")
    parser.add_argument("--bandwidth", type=int, default=2700, help="passband width in Hz")
    parser.add_argument("--rate", type=int, default=48000)
    parser.add_argument("--seconds", type=int, default=10)
    args = parser.parse_args()
    if not (100 <= args.bandwidth <= 6000 and 8000 <= args.rate <= 48000
            and 2*(300+args.bandwidth) < args.rate and args.seconds > 0):
        parser.error("invalid width, sample rate or duration")
    with socket.create_connection((args.host, args.port), timeout=10) as sock, sock.makefile("rb") as f:
        sock.sendall(struct.pack("<3I", 0, 4, 0x020006a4))
        info = receive(f)
        sync = receive(f)
        if not info or not sync or info[:2] != (0, 0) or sync[:2] != (1, 0):
            raise ValueError("missing device information or sync")
        fs = struct.unpack_from("<I", info[3], 8)[0]
        direction = 1 if args.sideband == "usb" else -1
        if fs < 8000 or any(abs(args.offset+direction*x)*2 > fs for x in (300, 300+args.bandwidth)):
            parser.error("selected sideband lies outside the captured spectrum")
        for key, value in [(0, 2), (AF, 2), (AF+1, args.rate), (AF+2, 1 if direction == 1 else 2),
                           (AF+3, args.offset), (AF+4, args.bandwidth), (1, 1)]:
            sock.sendall(struct.pack("<4I", 2, 8, key, value & 0xffffffff))
        with wave.open(args.output, "wb") as w:
            w.setparams((1, 2, args.rate, 0, "NONE", "not compressed"))
            remaining = args.seconds * args.rate * 2
            expected = 0
            while remaining:
                msg = receive(f)
                if msg is None:
                    if not expected:
                        raise EOFError("server closed before sending audio")
                    break
                kind, stream, seq, data = msg
                if stream == 0:
                    continue
                if (kind, stream, seq) != (201, 2, expected) or not data or len(data) % 2:
                    raise ValueError("unexpected audio frame")
                expected = (expected+1) & 0xffffffff
                chunk = data[:remaining]
                w.writeframesraw(chunk)
                remaining -= len(chunk)


if __name__ == "__main__":
    main()
