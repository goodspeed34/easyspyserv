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
- [ ] Verify every IQ encoding with independent decoding, tone polarity, level and gain flags.
- [x] Test decimation stages 1–6 and signed, unsigned and float output. Single-stage synthetic tones at 0.30 and 0.40 times input rate measured −78.40 and −97.94 dB.
- [x] Linux loopback combined mode returned the expected +10 kHz peak at bin 544 of 1024 and quarter-rate IQ.
- [ ] Implement hardware and digital gain. Sweep alias rejection and passband across rates.
- [ ] Verify U8 and DINT4 FFT, width and dB controls, combined mode and low-bandwidth operation.
- [ ] Resolve audio and read-setting support from traces. Document unsupported combinations.
- [x] Race-enabled Linux loopback with two listeners verified independent tuning and continued service after disconnect. Unit test covers slow subscriber removal.
- [ ] Verify controller transitions, session limits and read-only operation with independent clients.
- [ ] Review directory opt-in, station metadata, serial selection and compression policy.

## Receivers and operations
- [ ] Complete the [hardware matrix](receivers.md) for each advertised device and firmware.
- [ ] Probe actual rate, limits and precision. Test hot unplug, driver crash and recovery.
- [x] Fuzz bounded frame reader for 15 seconds, 1,316,366 executions without failure.
- [ ] Fuzz session command sequences and invalid settings. Bound idle sessions and retune churn.
- [ ] Test slow readers, cancellation, SIGTERM and child cleanup under load.
- [ ] Run each maximum advertised rate for one hour. Record drops, RSS, CPU and throughput.
- [ ] Verify install, upgrade and removal on clean hosts and review exposed network defaults.
