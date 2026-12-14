# Release qualification — development snapshot

**Hold release.** Checked items have local evidence. Re-run on each candidate
and attach commit, commands, logs and versions. Unchecked items block a feature-complete
claim. Record any unsupported reference features explicitly with trace evidence.

## Build and test
- [x] Linux go test, go vet and race detector pass.
- [x] Windows amd64 and macOS arm64 cross-build.
- [x] Validate help, version, backend listing and usage errors.
- [x] Lint both manuals and stage installation under DESTDIR.
- [x] Test net.Pipe session, invalid lengths, conversion vectors, rtl_tcp command bytes and external Python sample producer.
- [x] Linux loopback TCP smoke tests passed for exec and simulated rtl_tcp, including rate, tuning and exact IQ payload.
- [ ] Run TCP smoke test in CI and native tests on all target operating systems.
- [ ] Verify reproducible artifacts, checksums, GPL source distribution and third-party notices.

## Interoperability
- [ ] Record reference server/client versions and sanitized wire fixtures for SDR# and SDR++.
- [ ] Compare hello, status fields, version mismatch, ping, sequencing, start/stop, retune and reconnect.
- [x] Independent Python decoder checked 4096 tone samples per U8, I16, I24 and F32 format, including level and polarity.
- [ ] Compare gain flags and scaling with independent clients.
- [x] Test decimation stages 1–6 and signed, unsigned and float output. Single-stage synthetic tones at 0.30 and 0.40 times input rate measured −78.40 and −97.94 dB.
- [x] Linux loopback combined mode returned the expected +10 kHz peak at bin 544 of 1024 and quarter-rate IQ.
- [ ] Implement hardware and digital gain. Sweep alias rejection and passband across rates.
- [ ] Verify U8 and DINT4 FFT, width and dB controls, combined mode and low-bandwidth operation.
- [x] Verify AF controls are absent from server help and rejected on the server CLI.
- [x] Linux TCP exercised all eight masks, per-stream sequences, GET replies, U8/I16/I24/F32 mono AF and a live bandwidth change.
- [x] Recover 1 kHz USB and LSB audio at 44.1 kHz. Check wanted, opposite-side and out-of-band tones at 100, 1800, 2700 and 6000 Hz widths using synthetic 96 kS/s IQ.
- [ ] Verify private AF and GET conventions with an independently developed client. Compare any available reference behavior.
- [x] Race-enabled Linux loopback with two listeners verified independent tuning and continued service after disconnect. Unit test covers slow subscriber removal.
- [ ] Verify controller transitions, session limits and read-only operation with independent clients.
- [ ] Review directory opt-in, station metadata, serial selection and compression policy.

## Receivers and operations
- [ ] Complete the [hardware matrix](receivers.md) for each advertised device and firmware.
- [ ] Probe actual rate, limits and precision. Test hot unplug, driver crash and recovery.
- [x] Fuzz bounded frame reader for 15 seconds, 1,316,366 executions without failure.
- [x] Test idle slot release, read-only control field, active lifetime expiry and per-session restart budget.
- [ ] Fuzz session command sequences and invalid settings. Test rapid reconnects across sessions.
- [ ] Test slow readers, cancellation, SIGTERM and child cleanup under load.
- [x] Linux synthetic U8 loopback at 20 MS/s delivered 20,001,090 samples per second over 30 seconds with zero sequence gaps, 10,711,040 bytes server RSS at final report and 9.9% server CPU.
- [ ] Run each maximum advertised rate for one hour. Record drops, RSS, CPU and throughput.
- [ ] Verify install, upgrade and removal on clean hosts and review exposed network defaults.

## Recording and ExtIO qualification
- [x] Linux TCP playback checked PCM8/16/24/32, float32/64, RF64, extensible PCM, auxi, looping, truncation and EOF.
- [x] Parse a sparse RF64 with 4 GiB + 4096 bytes of IQ. Fuzz parser for ten seconds (929,202 executions).
- [x] Cross-compile Windows x86 and x64 helpers and mock DLLs. Verify Go transport with a stand-in process on Linux.
- [ ] Run the mock DLL end to end on Windows for each bitness. Test actual receivers and driver versions, rate selection, retuning and shutdown.
- [ ] Check independent real-world recorder files and sustained large-file playback.

## IQ, spectrum and audio benchmarks

Linux amd64, i7-1165G7, Go 1.26.8. The same performance_test.go ran on
cf8cc37 and the optimized tree. Values are median nanoseconds per 4096 IQ
pairs, except AudioStart which measures one 48 kHz initialization.
Run `go test ./internal/server -run '^$' -bench . -benchmem -benchtime=250ms -count=3`.

| Benchmark | Before (ns) | After (ns) | Speedup |
| --- | ---: | ---: | ---: |
| IQ/PCM16 | 63,115 | 3.55 | 17,773.87× |
| IQ/PCM24 | 68,822 | 3.52 | 19,523.97× |
| IQ/U8toS16 | 7,286 | 2,974.00 | 2.45× |
| IQ/TunedU8 | 129,960 | 77,057.00 | 1.69× |
| IQ/PCM16toFloat | 34,074 | 7,742.00 | 4.40× |
| IQ/PCM16toU8 | 65,878 | 13,857.00 | 4.75× |
| IQ/U8toFloat | 11,829 | 5,694.00 | 2.08× |
| Spectrum | 24,920 | 1,120.00 | 22.25× |
| Audio/48000 | 1,294,295 | 1,030,234.00 | 1.26× |
| Audio/2400000 | 165,995 | 101,918.00 | 1.63× |
| TunedSpectrum | 117,710 | 13,591.00 | 8.66× |
| AudioStart | 422,883 | 28,788.00 | 14.69× |
| FloatIQ | 45,376 | 5,418.00 | 8.38× |

Matching PCM timings measure returning a slice without reading the payload.
Spectrum uses 1024 columns at simulated 2.4 MS/s with a 20 Hz refresh limit.
Tuned IQ and tuned spectrum use stage 2. Timings exclude file and socket I/O.
A separate synthetic comparison against cf8cc37 produced identical SHA-256
digests for IQ, spectrum and audio across six input representations, all
IQ decimation depths and four output formats.

### Synthetic TCP delivery

Ran `python3 tests/qualify.py bin/easyspyserv --seconds 30 --rate 20000000`
on loopback before and after the second pass, which introduced scatter/gather
writes. Both builds verified all four IQ formats and had zero U8 sequence gaps.

| Build | IQ pairs/s | CPU (% of one core) | Final RSS (bytes) |
| --- | ---: | ---: | ---: |
| First pass | 20,001,333 | 9.80 | 10,592,256 |
| Second pass | 20,001,176 | 8.13 | 5,967,872 |

These are single runs with a paced synthetic source. They do not establish
maximum throughput or hardware compatibility. Linux vet, tests, race detector,
build, smoke.py, streams.py and playback.py passed. Cross-builds succeeded for
Windows 386 and amd64, Darwin arm64 and Linux arm64.

### Five-client CW and USB simulation

Server 81a4f4c, Linux amd64, i7-1165G7. Ran
`python3 -B tests/skimmer.py bin/easyspyserv` for 30 seconds per rate.
All five loopback sessions remained connected with no sequence gaps.
Each 3 kHz USB listener received 3000 frames at 48 kHz. The audio markers
at 900, 1300, 2100 and 1500 Hz were at least 64 dB above the other marker
frequencies in their respective outputs. This measures synthetic tones
without RF noise, hardware or digital-mode decoding.

| Capture | CW IQ pairs/s | Edges at ±35 kHz relative to center | Server CPU (one core) | Final RSS bytes | SpyServer Mbit/s |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 MS/s | 124,996.3 | 0.00 dB | 27.3% | 11,550,720 | 7.175 |
| 5 MS/s | 78,124.8 | −0.33 dB | 89.6% | 12,181,504 | 5.831 |

Traffic includes SpyServer framing and excludes TCP/IP overhead. The 5 MS/s
case uses deeper IQ decimation, so it sends fewer bytes despite processing
more input samples.

### Accelerated five-client DSP

Repeated the workload above after adding AVX and shared central filtering.
At each rate, all four audio clients received 3000 frames in 30 seconds,
with no sequence gaps on any stream. The other audio markers measured at
least 64 dB below the selected tone. CW edge levels matched the baseline.

| Capture | CW IQ pairs/s | Server CPU before → after (% of one core) | Final RSS bytes | SpyServer Mbit/s |
| --- | ---: | ---: | ---: | ---: |
| 1 MS/s | 124,996.3 | 27.30 → 11.13 | 11,452,416 | 7.175 |
| 5 MS/s | 78,124.8 | 89.60 → 21.80 | 12,308,480 | 5.831 |

The following medians cover DSP per 4096 input pairs, excluding TCP and
scheduling. The baseline ran the equivalent five independent tuners on
81a4f4c. The accelerated test includes creation of one immutable shared
buffer per block (8192 bytes at 1 MS/s, 2048 at 5 MS/s).
Run `go test ./internal/server -run '^$' -bench Skimmer -benchmem -benchtime=400ms -count=3`.
The portable run added `-tags purego` and used 300 ms per trial.

| Capture | Baseline µs | Shared Go µs | Shared AVX µs | Baseline / AVX |
| --- | ---: | ---: | ---: | ---: |
| 1 MS/s | 584.121 | 379.255 | 116.933 | 5.00× |
| 5 MS/s | 427.868 | 198.440 | 57.500 | 7.44× |

TestCentralSignal measured 87.6 and 90.8 dB rejection respectively for a
specific synthetic blocker 110 times the wanted amplitude, on USB and LSB.
This does not characterize the entire stopband. Tests also cover vector
tails, local-to-shared handoff, live retuning and subscriber cleanup.
Linux vet, tests, race, pure Go, smoke, streams, playback, qualify and
five-client TCP checks passed. Windows 386/amd64, Darwin arm64 and Linux
arm64 cross-built. Hardware and actual digital-mode decoding remain open.

### Variable-rate DDC

`python3 -B tests/ddc.py bin/easyspyserv` passed with the default amd64 and
pure Go builds. A loopback client used IQ ÷3 and FFT ÷5 concurrently, then
changed to 70 kS/s IQ and 80 kS/s FFT while streaming. The test checked
GET, tuning bounds, FFT peaks, packet lengths, sequence numbers and return
to legacy stages. Unit tests verified exact rational counts across uneven
blocks and rejection of a blocker at 0.70 times output rate by more than
70 dB for the tested 70,000, 73,123 and 80,000 pairs/s from both inputs.

The five-client synthetic test passed at both 1 and 5 MS/s with legacy
stages and with `--iq-rate 70000` and `--iq-rate 80000`. In 10-second
80 kS/s runs, both CW probes at ±35 kHz matched center to 0.01 dB, the
four USB listeners each received 1000 frames and server CPU measured
11.8% and 22.6% of a core respectively. At 70 kS/s the probes were ±30 kHz.
These extensions require client support. Commercial receiver and third-party
client compatibility remain unverified.

## Shared receiver control · Slice 7
- [x] Windows amd64 vet, daemon build, five full race runs and twenty control race runs.
- [x] Synthetic tone retune and stale/concurrent generation tests. Skim Master verified a scheduled center change without replacing the process.
- [x] Local RF64 IQ playback at 21,038,400 Hz and 96 kS/s with simultaneous IQ, two USB channels and FFT. Separate synthetic markers verified individual demodulated frequencies.
- [x] CGO-disabled Windows amd64, Linux amd64/arm64 and macOS arm64 builds.
- [ ] Repeat native Linux and macOS race, process-group and physical receiver retune/rollback checks. Validate remote TLS deployment on the target host.
