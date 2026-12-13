# EasySpyServ architecture

The Go command in cmd/easyspyserv parses options, listens on TCP and serves
a bounded set of connections (one by default). SIGINT or SIGTERM cancels the listener and session.
The executable has no external Go dependencies.

internal/server/server.go owns the [wire state](docs/protocol.md). A reader
goroutine sends bounded commands to the session loop. That loop is the sole
writer and owns sequence numbers, configuration and capture lifetime.
Handshake reads and message writes have five-second deadlines.

internal/server/source.go runs one capture per enabled stream. A 32-block queue bounds each session. A block holds up to 4096 interleaved IQ pairs in the configured sample format.
Cancellation and joining precede a hardware retune. Source errors end the session.
Drivers use a process pipe, a TCP connection or the in-process oscillator.
See [driver contract](man/easyspyserv-driver.7) and examples/ for extensions.
Only trusted operators choose executables. The network supplies numeric tuning.

Tests live beside Go code. tests/smoke.py checks the compiled CLI over TCP with an external driver and a simulated rtl_tcp upstream.
The release matrix in docs/release.md tracks integration gaps.

## Shared capture and DSP

For recordings, read-only mode or multiple clients, shared.go owns one fixed-center capture with a four-block
input queue. It starts on first subscription and stops after the last departure.
A single goroutine serializes joins, departures and immutable block distribution.
Full subscriber queues cause disconnection. Slots count TCP sessions even when
streaming is disabled. Shutdown waits for the capture worker and client handlers.

dsp.go mixes requested offsets to baseband before cascaded 63-tap half-band
filters. Each session has separate IQ and spectrum phase and filter histories.
The FFT uses a periodic Hann window, radix-2 transform, centered bin order
and peak reduction to the requested width. A monotonic deadline caps refresh.
The TCP smoke suite checks both streams and independent tuning of two clients.

The 10 kHz oscillator advances an integer phase modulo the configured rate.
For periods through 65536 samples it serves immutable slices of a repeated
waveform. Longer periods are generated per block. Absolute deadlines with
fractional nanosecond carry compensate for late timer wakeups. A stall over
100 ms resets the deadline to limit bursts. tests/qualify.py independently
decodes each wire representation and measures end-to-end synthetic delivery.

Stopped sessions use renewable read deadlines. Enabling capture clears the
idle deadline. The optional lifetime timer closes the connection regardless of
stream state. A per-session token bucket charges capture starts and active
hardware retunes. It allows a burst of ten, refilling five tokens per second.
This limit does not persist across reconnects.

## Recordings and ExtIO

wave.go inspects RIFF or RF64 using random reads and 64-bit chunk sizes.
The capture worker rechecks metadata, streams only the data section and
paces it by frame count. A nil block orders end of playback after queued
samples. The shared hub detaches subscribers at that marker. A final
partial decimation group is dropped. The DSP reads native integer or
floating-point components into complex128 before filtering and encoding.
NaN and infinities become zero. Floating-point inputs clip to ±1.

extio/host.c isolates Windows DLL loading from Go. The operator specifies
the trusted DLL and helper. The helper outputs interleaved float32 pairs
to a pipe and monitors stdin for shutdown. The Go process closes stdin
on cancellation and allows two seconds for cleanup before forced termination.
The server restarts the helper for single-controller hardware retunes.

## Per-session SSB audio

The stream mask gates IQ, AF and FFT independently. Status remains available
even with mask zero, which releases capture. All data paths consume the same
immutable input block. A single writer maintains separate sequence counters.

Each session initializes its own AF defaults. Only TCP commands change them.
audio.go mixes the selected sideband midpoint to DC, applies up to twelve
half-band stages and resamples with 257-tap Blackman-windowed sinc filters.
The 65 fractional-delay coefficient sets cover one sample interval. An integer
phase accumulator preserves the output clock across blocks. A second oscillator
restores positive or negative audio pitch and the real component becomes mono
PCM. Audio configuration, delay lines and oscillator state belong to one
session. Changing AF parameters discards pending audio and restarts only the
AF pipeline. File EOF sends pending audio without padding the FIR tail.

## Streaming performance

TCP sends use scatter/gather writes for the 20-byte header and payload.
The session finishes each synchronous write before reusing the buffers.
Full-rate IQ borrows the immutable capture block for matching integer
formats or for matching float32 after checking every magnitude. Other
conversions reuse session storage. Direct integer narrowing rounds ties
away from zero and saturates the positive endpoint.

The half-band filter keeps a mirrored history for the symmetric tap pairs
and a separate delay line for the center tap. During spectrum refresh gaps
the mixer still advances once per input. Only a suffix must pass through
the filters. At depth d, keeping 64 inputs per stage requires at most
64 × (2^d − 1) original samples, plus alignment to a whole decimation group.
Full-rate spectrum skips unused input completely. Each session reuses its
Hann window and pixel buffer. FFT stages share immutable twiddle factors
initialized on first use, bounded by the 32768-point transform limit.

The audio resampler builds at most 65 coefficient sets per configuration.
For phase increment N and denominator D, the residual phase after each
output is a multiple of gcd(N, D) below N. Small ratios need only the
corresponding subset of the fractional-delay table.
