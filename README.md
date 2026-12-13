# EasySpyServ

An experimental Go receiver server for SpyServer v2 IQ and unsigned 8-bit spectrum streams.
GPL-3.0-only. One client by default. No authentication or encryption.
Use loopback or a private tunnel. Compatibility with SDR# and SDR++ is pending.

## Run

Go 1.22 or later. The built-in 10 kHz test tone needs no hardware or external packages.

```sh
go build -o easyspyserv ./cmd/easyspyserv
./easyspyserv --help
./easyspyserv --listen 127.0.0.1:5555
```

Select SpyServer at 127.0.0.1 port 5555 in your client. Choose full IQ,
no decimation, and unsigned 8-bit samples. Expect a peak 10 kHz above center.
The simulator keeps the same relative offset when tuned.

## Shared listening and bandwidth

Use `./easyspyserv --max-clients 4 -f 100000000 -r 2400000` to share one
receiver at 100 MHz. Limits from 2 to 64 lock the hardware center. Each listener
can decimate IQ and spectrum independently by powers of two up to 64 and tune
within the captured band. At stage 2, a 2.4 MS/s source delivers 600 kS/s,
allowing a center offset up to 900 kHz. Requests beyond that window are clamped
within the device range. The default single listener can retune hardware and
both streams follow that center.

Use `--read-only` for the same center lock with a single listener.
Stopped sessions expire after two minutes without commands. Change this with
`--idle-timeout 30s` or disable it with zero. Use `--session-timeout 1h`
to cap the entire connection including streaming (default unlimited).
A session can start or restart capture ten times in a burst, then five times
per second. Exceeding this budget closes the connection.

Select IQ, U8 FFT or both. Spectrum output is capped at 20 frames/s. DINT4 and
audio are unavailable. Excess connections and slow subscribers are disconnected.
Choose a conservative client limit for the host CPU and network capacity.

## Alternative sources

Run one command at a time. Set a rate supported by your receiver.

```sh
./easyspyserv -d rtl -r 2400000
./easyspyserv -d rtl_tcp -u 127.0.0.1:1234
./easyspyserv -d hackrf -r 8000000
./easyspyserv -d exec -- python3 examples/driver.py
./easyspyserv -d exec -r 2500000 -- python3 examples/soapy.py driver=airspy
```

Local RTL-SDR and HackRF require rtl_sdr and hackrf_transfer respectively on PATH.
The rtl_tcp backend connects to an existing server. The optional Python adapter
requires NumPy, SoapySDR Python bindings and the matching device module.
Replace driver=airspy with your Soapy device selector. All physical paths are experimental.
The exec backend runs a trusted program in any language. See
[driver interface](man/easyspyserv-driver.7) and [receiver matrix](docs/receivers.md).

## Develop and install

Run `go test ./...`, `go vet ./...` and `go test -race ./...` on a race-enabled host.
On Linux, run `make && python3 tests/smoke.py bin/easyspyserv` for loopback tests covering external drivers, rtl_tcp, combined mode and simultaneous listeners.
Use `make install PREFIX="$HOME/.local"` with GNU install, then
`man easyspyserv` and `man 7 easyspyserv-driver`. Use the same prefix with make uninstall.

[Architecture](ARCHITECTURE.md) · [Protocol survey](docs/protocol.md) ·
[Release gates](docs/release.md) · [Contributing](CONTRIBUTING.md) · [License](LICENSE)

### Synthetic delivery qualification

Run `python3 tests/qualify.py bin/easyspyserv` after make. The Python decoder
checks the amplitude and phase of 4096 complex samples in each wire format.
Add `--rate 20000000 --seconds 3600` to exercise sustained unsigned 8-bit IQ.
This transfers about 144 GB over loopback in an hour, without saving samples.
The test reports cumulative throughput and sequence continuity every ten
seconds, plus server CPU and RSS on Linux. A sequence gap or delivery below
98% of the requested rate fails the run. This tests the synthetic source only.
