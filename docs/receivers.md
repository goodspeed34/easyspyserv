# Receiver and firmware qualification

Every physical row is unverified. A backend name indicates an integration path.
Record one row per tested combination of model, board revision, tuner, firmware,
FPGA image if relevant, USB or network transport, driver/module versions, OS,
architecture, rate, gain, center and client build. Never infer support from a sibling model.

| Family | Path | Key variations and tests |
|---|---|---|
| RTL2832U dongles | rtl_sdr or rtl_tcp | R820T/R820T2, R828D, E4000, Blog V3/V4 driver differences, direct sampling and tuning boundaries |
| Network RTL | rtl_tcp | Simulated RTL0 greeting and payload passed locally. Check real hardware,, reconnect, network stalls, reject incompatible extensions |
| HackRF One and variants | hackrf_transfer | Host tool and firmware pairing, signed I/Q polarity, sustained USB rate |
| Airspy R0/R2/Mini | Soapy via exec | Probe available discrete rates and serial selection for each board |
| Airspy HF+ and Discovery | Soapy via exec | Separate HF module, band gaps, native rates and gain modes |
| SDRplay RSP, LimeSDR, bladeRF, PlutoSDR, USRP | Candidate Soapy or custom exec | Vendor runtime, firmware and FPGA pairing, channel mapping and scaling |
| Windows ExtIO DLLs | Matching x86 or x64 helper | Check callback type, reported rate, frequency, DLL dependencies, stop and reopen |
| RIFF WAV and RF64 recordings | wav | Stereo PCM and IEEE float, explicit center or auxi, paced one-shot and loop |
| Other USB, network, FPGA or file receivers | Custom exec | Validate tuning and pacing inside the program |

The [rtl_tcp implementation](https://github.com/steve-m/librtlsdr/blob/master/src/rtl_tcp.c)
uses a different protocol from SpyServer. Our adapter consumes a 12-byte RTL0 greeting,
then sends command 2 for rate and 1 for frequency with big-endian arguments.
Check stale samples after reconnect. Exec drivers currently advertise the full uint32
frequency range and supply 8-bit samples. Device discovery, native high precision,
gain and capability negotiation are open requirements. No firmware is bundled or flashed.
