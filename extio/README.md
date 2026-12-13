# Optional Windows ExtIO host

The Go server launches one host per active hardware capture. Use the executable
matching the plugin's architecture. Install any vendor runtimes and USB drivers.
On a machine with MinGW-w64 cross compilers, run `make extio`. For a native
MinGW shell use the compiler matching your DLL:

```sh
gcc -std=c11 -O2 -municode -o host.exe extio/host.c
gcc -shared -o mock.dll tests/extio_mock.c
go build -o easyspyserv.exe ./cmd/easyspyserv
python tests/playback.py ./easyspyserv.exe ./host.exe ./mock.dll
```

Run the server with `-d extio --dll PATH --extio-host PATH -r RATE -f HZ`.
A helper path must include the directory or resolve on PATH. No DLL search or
automatic plugin discovery occurs in the server. Process separation allows
mixed bitness but does not sandbox the driver.

The [ExtIO interface declarations](https://github.com/myriadrf/ExtIO_LimeSDR/blob/master/src/LC_ExtIO_Types.h)
describe the callback ABI. This helper supports types 3, 5, 6, 7, 9 and 10
(signed 16/24/32, float32, unsigned 8 and signed 8). It uses the classic
StartHW interface with frequencies through 2147483647 Hz. GetHWSR must match
the requested rate before starting. When available, ExtIoGetSrates and
ExtIoSetSrate are used to request a matching rate.

Sound-card-only plugins, vendor setup dialogs, gain controls, IQ swap requests,
64-bit tuning extensions and live format changes are outside this implementation.
The helper stops on a reported mid-stream sample rate or format change. DLLs
must deliver interleaved IQ via callback and keep stdout clear. Diagnostics go
to stderr. Native Windows and physical-device qualification is pending.
