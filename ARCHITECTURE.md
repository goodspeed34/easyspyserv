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

For IQ and spectrum, dsp.go mixes requested offsets to baseband before cascaded 63-tap half-band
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
The audio path mixes the sideband midpoint to DC, decimates through up to
twelve half-band stages and resamples with 257-tap Blackman-windowed sinc filters.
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

The half-band filter separates odd and even samples in 256-output tiles.
The odd branch retains 31 samples for symmetric pairs. The even branch
delays the center tap by 15 pairs. On amd64, CPUID and XGETBV check AVX
and OS register support before enabling vector U8 expansion, sample
separation, 16-output FIR batches and 3–6 audio phases per history window.
Each accumulator retains scalar tap order. Other CPUs, builds with the
purego tag and short tails use Go code.

During spectrum refresh gaps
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

## Variable-rate downconversion

IQ and spectrum each own a ddcConfig. Exact powers of two reuse the
half-band cascade. Other ratios use enough half-band stages to leave at
least 1.25 times the output rate when an initial stage is possible. The
remaining ratio is below 2.5. A 257-tap Blackman-windowed sinc at 94% of
output Nyquist applies the final low-pass and fractional delay in one pass.
The phase table uses the reduced ratio for up to 128 phases and linear
interpolation between 129 endpoints for larger phase counts.

The integer clock advances in original input units. A partial coarse group
is retained across calls. Each output timestamp indexes a window of coarse
history, including for a short final WAV block. AVX evaluates four windows
at a time. The Go path handles tails and other CPUs. During FFT refresh
gaps the converter updates history and clock without evaluating output FIRs.

## Shared audio filtering

For shared U8 capture at 480 kS/s or higher, band.go selects up to five
stages while keeping the common rate at or above 120 kS/s. A session
uses this path only when its entire sideband lies within ±¼ of the common
rate around capture center. An atomic count gates the hub's FIR work.
The hub attaches one immutable complex slice per block while requested.
Clients copy that slice into private mixer storage. IQ and spectrum keep
the original input. Other audio tunings use the full-rate mixer.

For decimation factor G, the cascade selects index G−1 with delay
31 × (G−1). Moving the mixer after these stages therefore starts its
oscillator at the phase for input index −30 × (G−1). The fractional
resampler still uses the original clock and total depth. The common
filter can slightly change audio levels and stopband leakage.

Each full block has 4096 pairs. At depth five, 1984 prior pairs suffice
to initialize the cascade. The hub withholds its first block of filtered
output after idle. New and retuned listeners start from zero history.
For queued blocks missing shared output, the session replays a suffix
of the preceding raw block. A short final WAV block is followed by EOF.

## Shared receiver workload test

tests/skimmer.py creates a temporary stereo U8 WAV with seven coherent
tones. The looped recording feeds one shared capture through five independent
TCP sessions. Three probes measure the center and edges of a 70 kHz CW span.
Four separate USB tuners recover different audio markers. All clients count
frames over the same wall-clock interval after a one-second warmup. The test
uses tests/qualify.py for wire sequence checks and Linux server CPU and RSS.

## Controlled shared acquisition

The optional control service serializes receiver epochs. Each epoch owns a cancellable shared hub and a joined set of TCP sessions. Before changing hardware it cancels the epoch, closes sockets and waits for capture and sessions. A replacement hub reopens the source and confirms its first block before acknowledgment. A failed transition tries the previous center with a fresh generation. Data clients must reconnect. The process, listeners and credential survive. Never allow ordinary IQ or FFT tuning to move the shared hardware center.
