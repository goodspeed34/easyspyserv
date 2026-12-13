"""EasySpyServ exec driver. Arguments are device selector, center Hz and rate."""
import sys
import numpy as np
import SoapySDR as s

selector, frequency, rate = sys.argv[1:]
rx = s.SOAPY_SDR_RX
dev = s.Device(selector)
dev.setSampleRate(rx, 0, float(rate))
if abs(dev.getSampleRate(rx, 0) - float(rate)) > 1:
    raise ValueError("device selected a different rate")
dev.setFrequency(rx, 0, float(frequency))
stream = dev.setupStream(rx, s.SOAPY_SDR_CF32, [0])
buf = np.empty(16384, np.complex64)
try:
    dev.activateStream(stream)
    while True:
        result = dev.readStream(stream, [buf], len(buf), timeoutUs=2000000)
        if result.ret <= 0:
            raise RuntimeError(s.errToStr(result.ret))
        iq = buf[:result.ret].view(np.float32)
        sys.stdout.buffer.write(np.clip(iq * 128 + 128, 0, 255).astype(np.uint8))
finally:
    dev.deactivateStream(stream)
    dev.closeStream(stream)
