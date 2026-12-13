# SpyServer v2 compatibility survey

Scope: the public [SDR++ wire definitions](https://github.com/AlexandreRouma/SDRPlusPlus/blob/master/source_modules/spyserver_source/src/spyserver_protocol.h)
and [client implementation](https://github.com/AlexandreRouma/SDRPlusPlus/blob/master/source_modules/spyserver_source/src/spyserver_client.cpp),
plus [Airspy's operating guide](https://airspy.com/quickstart/).
This is a working interoperability profile. Enumerated values alone do not establish
which features a particular version of the reference server implements.

## Wire and session

TCP is a byte stream. Read the entire header, validate length, then read exactly the body.
This implementation uses little-endian 32-bit words, with lengths in bytes excluding headers.
Client frames carry command and length, capped at 256 payload bytes.
Server headers carry protocol, type with flags, stream, sequence and length.
The public message body limit is 1 MiB. Our largest block is 32768 bytes.

1. Send HELLO (0) with version 0x020006a4 (2.0.1700) and optional application name bytes.
   Example without a name: `00 00 00 00 04 00 00 00 a4 06 00 02`.
   We accept major version 2 and return the fixed version above.
2. Server sends status stream 0 device information (type 0, 48 bytes).
   Words describe model family, serial, maximum rate and bandwidth, decimation and
   gain stage counts, highest gain index, lower and upper tuning limits, resolution,
   minimum IQ decimation and forced format. Device IDs 1/2/3 represent Airspy One,
   Airspy HF and RTL-SDR. We use a synthetic RTL-like 8-bit profile for every input.
   Rate and bandwidth are equal and serial, stage counts and forced format are zero.
3. Client sync (type 1, 36 bytes) reports control permission, gain, hardware center,
   IQ and FFT centers, then lower/upper limits for IQ followed by FFT.
   Our single controller gets identical centers and ranges. Sync follows retuning.
4. SET (2) carries two words, setting and value. PING (3) produces PONG (2)
   with echoed bytes here. Status type 3 is labeled read-setting in the header.
   Its request, payload and actual availability need independent traces.
5. Enable streaming after configuration. Each stream has its own sequence starting at zero
   here. Confirm sequence resets, rollover, ping payload and error behavior against reference captures.

## Settings and payloads

| Setting | Meaning | EasySpyServ behavior |
|---|---|---|
| 0 | Stream mask: IQ 1, audio 2, FFT 4, FFT with IQ 5 or audio 6 | Only 1 accepted |
| 1 | Stream enabled | 0 stops, 1 starts |
| 2 | Hardware gain index | Ignored |
| 100 | IQ encoding | 1 through 4 supported |
| 101 | IQ center Hz | Retune by reopening the input |
| 102 | IQ decimation stage | Only zero accepted |
| 103 | Digital gain | Ignored, zero gain flags |
| 200–202 | Spectrum encoding, center and decimation | Ignored |
| 203–205 | Spectrum dB offset, range and display width | Ignored |

Unknown settings are ignored. Invalid modes, unsupported formats, out-of-range tuning
and nonzero decimation close the session. This policy needs client compatibility tests.

IQ stream 1 uses messages 100–103. Formats 1–4 correspond to offset binary U8,
signed I16, packed signed I24 and IEEE F32. Pairs are I then Q. The server subtracts
128 for signed conversion, shifts by 8 or 16 bits, or divides by 128 for float.
Wider containers cannot recover input precision. SDR++ applies a gain correction
from message flags and explicitly rejects I24 in the linked client.
At 2.4 MS/s payload alone costs 38.4, 76.8, 115.2 or 153.6 Mbit/s respectively.

Audio stream 2 reserves 200–203 in the same format order. FFT stream 4 defines
300 for DINT4 (format 5) and 301 for U8. The header specifies 100–32768 pixels,
10–150 dB span and maximum offset 100. Validate signed offset semantics,
bin ordering, DINT4 prediction and reset rules before implementing these paths.

## Operating behavior beyond framing

Airspy describes a full-band IQ path and a bandwidth-saving spectrum plus narrow
IQ path. The latter needs frequency translation, anti-alias filtering and independent
per-client decimation. A shared receiver needs control arbitration when listeners
join or leave, with client passbands constrained to the captured spectrum.
Our server currently serializes sessions. An idle connected client can block others.

A [distributed configuration example](https://github.com/hoseake/RTL-SDR/blob/main/SDRSharp/SDRSharp/spyserver.config)
also highlights deployment features: directory listing, station metadata, session
duration, client count, control permission, receiver selection and forced compression.
Treat these as separate operational features. No directory registration is performed.
