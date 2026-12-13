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
