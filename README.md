# EasySpyServ

An experimental Go receiver server for the SpyServer v2 full-rate IQ mode.
GPL-3.0-only. One client at a time. No authentication or encryption.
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
On Linux, run `make && python3 tests/smoke.py bin/easyspyserv` for external-driver and simulated rtl_tcp loopback sessions.
Use `make install PREFIX="$HOME/.local"` with GNU install, then
`man easyspyserv` and `man 7 easyspyserv-driver`. Use the same prefix with make uninstall.

[Architecture](ARCHITECTURE.md) · [Protocol survey](docs/protocol.md) ·
[Release gates](docs/release.md) · [Contributing](CONTRIBUTING.md) · [License](LICENSE)
