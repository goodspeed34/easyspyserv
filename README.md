# EasySpyServ

An experimental Go receiver server for SpyServer v2 status, IQ, U8 spectrum and single-sideband audio streams.
GPL-3.0-only. One client by default. Spy Server sample connections are unauthenticated and unencrypted.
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
can decimate IQ and spectrum independently using standard stages up to ÷64 and tune
within the captured band. At stage 2, a 2.4 MS/s source delivers 600 kS/s,
allowing a center offset up to 900 kHz. Requests beyond that window are clamped
within the device range. The default single listener can retune hardware and
both streams follow that center.

Clients supporting the [EasySpyServ DDC extension](docs/protocol.md#variable-rate-ddc)
can also request an integer divisor from 1 to 4096 or a target rate in
whole samples/s. Set IQ divisor `0x45530102` to 3 for exactly one pair per
three inputs, or set IQ rate `0x45530101` to 80000 for 80 kS/s. Set the
rate before tuning the digital center. Standard clients keep their existing
power-of-two controls.

Use `--read-only` for the same center lock with a single listener.
Stopped sessions expire after two minutes without commands. Change this with
`--idle-timeout 30s` or disable it with zero. Use `--session-timeout 1h`
to cap the entire connection including streaming (default unlimited).
A session can start or restart capture ten times in a burst, then five times
per second. Exceeding this budget closes the connection.

Choose any combination of IQ, AF and U8 FFT, or status alone. Spectrum output
is capped at 20 frames/s. DINT4 compression is unavailable. Excess connections and slow subscribers are disconnected.
Choose a conservative client limit for the host CPU and network capacity.

## Single-sideband audio

AF supports **USB and LSB only**. Defaults are USB, 2700 Hz bandwidth
(300–3000 Hz), zero carrier offset and 48 kHz mono signed 16-bit PCM.
Choose 100–6000 Hz bandwidth. The low edge stays at 300 Hz. The upper edge
must stay below half the output rate. Offset is relative to the receiver
center, independent of the IQ and spectrum cursors.

With the default server running, capture its +10 kHz test tone as 1 kHz
audio from either sideband:

```sh
python3 examples/ssb.py --sideband usb --offset 9000 --bandwidth 2700 usb.wav
python3 examples/ssb.py --sideband lsb --offset 11000 --bandwidth 2400 lsb.wav
```

The example writes ten seconds per file unless you set `--seconds` or the
source ends earlier. For a receiver tuned to the suppressed carrier, use
`--offset 0`. Each client configures audio independently over TCP.
The server uses [EasySpyServ-specific AF controls](docs/protocol.md#single-sideband-audio).
Existing clients need to implement them for interactive audio selection.

## IQ recordings

```sh
./easyspyserv -d wav --file capture.wav -f 7100000
./easyspyserv -d wav --file capture.rf64 -f 100000000 --loop
```

The wav backend recognizes RIFF and RF64 by content, including WAVE_FORMAT_EXTENSIBLE.
Use stereo files with I on the left and Q on the right. Supported formats are
unsigned PCM8, signed PCM16/24/32 and IEEE float32/64. Playback follows the
file rate. An explicit rate must match. The center comes from `-f`, a preceding
SDR `auxi` center field, or the 100 MHz default, in that order. Use a known
center for files without metadata. Select I16, I24 or F32 in the client to
retain more than eight bits.

Playback starts when streaming begins. Listeners share one fixed-center playback
position and can digitally tune inside the recording. EOF ends their sessions
unless looping. The next first listener starts at the beginning. Only the first
data chunk is played. Compressed audio, mono and live-growing files are unsupported.

## Windows ExtIO

Build `easyspyserv.exe` with Go and the optional helpers with `make extio`
using both MinGW-w64 toolchains. Match the helper to the **DLL** architecture.
A 64-bit server can use the 32-bit helper. For example, in PowerShell:

```powershell
.\easyspyserv.exe -d extio --dll 'C:\SDR\ExtIO_radio.dll' --extio-host '.\bin\easyspyserv-extio32.exe' -f 100000000 -r 2400000
```

Use trusted DLLs and helpers only. They execute with your user permissions.
The callback interface is experimental. See [ExtIO setup and limitations](extio/README.md).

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
Run `python3 tests/smoke.py bin/easyspyserv` on Linux, or
`python tests/smoke.py bin/easyspyserv.exe` on Windows, for loopback tests
covering external drivers, rtl_tcp, combined mode and simultaneous listeners.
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

## Measuring processing cost

Run `go test ./internal/server -run '^$' -bench . -benchmem` for synthetic
4096-pair blocks and audio startup. For full-rate integer WAV playback, select the matching
8-, 16- or 24-bit IQ format to skip conversion. Normalized float32 can also
pass through after a range check. Playback still follows the
recorded sample rate. See [benchmark results](docs/release.md).

### Five simultaneous skimmer and digital-mode clients

Run `make && python3 -B tests/skimmer.py bin/easyspyserv` for a 30-second
measurement at each of 1 and 5 MS/s. The test serves synthetic IQ over
loopback, with one signed 16-bit IQ listener and four 48 kHz mono signed
16-bit USB listeners. Use `--seconds 120` for longer runs.

With legacy controls, a 70 kHz CW span needs stage 3 at 1 MS/s (125 kS/s) or stage 6 at 5 MS/s
(78.125 kS/s). The client can select the central 70 kHz. Each USB passband
covers 300–3300 Hz above its dial. The test checks marker tones, sample
rates and frame sequences. It does not decode CW, FT8, FT4 or WSPR.

For a full 70 kHz CW span, use `python3 -B tests/skimmer.py bin/easyspyserv --iq-rate 80000`.
This leaves 5 kHz on each side for the anti-alias filter. The test measures
±35 kHz. For exactly 70 kS/s use `--iq-rate 70000`. The probes then move
to ±30 kHz because ±35 kHz coincide at the Nyquist limit.

### DSP acceleration

The default amd64 build uses AVX automatically when the processor and OS
support it. Build with `go build -tags purego -o bin/easyspyserv-go ./cmd/easyspyserv`
to compare with the portable implementation. Run
`go test ./internal/server -run '^$' -bench Skimmer -benchmem` to measure
just the five listeners' DSP.
For the exact 1 MS/s input, 70 kS/s IQ, and four USB audio streams with
3 kHz bandwidth, run
`go test ./internal/server -run '^$' -bench '^BenchmarkSkimmer70k$' -benchmem -benchtime=2s -count=3`.
This measures DSP without TCP or hardware I/O.

For shared U8 receivers, place nearby USB channels close to the capture
center to share filtering. At 1 MS/s each complete passband must fit within
±31.25 kHz of center. At 5 MS/s the limit is ±39.0625 kHz. Channels outside
that region remain available with independent filtering. IQ tuning and
the 70 kHz CW span are unaffected.

## Optional receiver control

Set EASYSPYSERV_CONTROL_TOKEN to a randomly generated secret supplied by the station operator. Start with `easyspyserv --listen 127.0.0.1:5555 --control-addr 127.0.0.1:5556 --max-clients 16 --device tone --freq 14100000 --rate 1000000`. Cleartext control is restricted to literal loopback. For remote control provide --control-cert and --control-key for TLS. Keep the data port on a trusted network.

The control listener is off by default. Enabling it selects shared acquisition even with one slot. A retune affects all listeners and closes their data connections. Read-only sources and recordings reject frequency changes. See [receiver control](docs/protocol.md#receiver-control).
