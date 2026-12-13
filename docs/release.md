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
- [ ] Implement gain, filtered decimation and independent client tuning. Measure alias rejection.
- [ ] Verify U8 and DINT4 FFT, width and dB controls, combined mode and low-bandwidth operation.
- [ ] Resolve audio and read-setting support from traces. Document unsupported combinations.
- [ ] Test simultaneous listeners, controller transitions, session limits and read-only operation.
- [ ] Review directory opt-in, station metadata, serial selection and compression policy.

## Receivers and operations
- [ ] Complete the [hardware matrix](receivers.md) for each advertised device and firmware.
- [ ] Probe actual rate, limits and precision. Test hot unplug, driver crash and recovery.
- [ ] Fuzz fragmented commands and invalid settings. Bound idle sessions and retune churn.
- [ ] Test slow readers, cancellation, SIGTERM and child cleanup under load.
- [ ] Run each maximum advertised rate for one hour. Record drops, RSS, CPU and throughput.
- [ ] Verify install, upgrade and removal on clean hosts and review exposed network defaults.
