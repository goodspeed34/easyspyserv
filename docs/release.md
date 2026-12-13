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
