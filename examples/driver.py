"""Minimal exec driver for protocol testing, producing a quarter-rate tone."""
import sys
import time

frequency, rate = map(int, sys.argv[1:])
block = bytes([208, 128, 128, 208, 48, 128, 128, 48]) * 1024
while True:
    sys.stdout.buffer.write(block)
    sys.stdout.buffer.flush()
    time.sleep(4096 / rate)
