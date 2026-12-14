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
   Airspy HF and RTL-SDR. We use a synthetic RTL-like device ID. Resolution
   reports input container width (32 for the ExtIO float transport), not measured ADC precision.
   Rate and bandwidth are equal and serial, gain stage count and forced format are zero. Six decimation stages are advertised.
3. Client sync (type 1, 36 bytes) reports control permission, gain, hardware center,
   IQ and FFT centers, then lower/upper limits for IQ followed by FFT.
   Single mode reports identical centers. Shared mode clears control, reports separate centers and updates limits after decimation changes.
4. SET (2) carries two words, setting and value. PING (3) produces PONG (2)
   with echoed bytes here. Status type 3 is labeled read-setting in the header.
   EasySpyServ defines GET (command 1) with a four-byte setting ID and
   replies with status message 3 containing the ID and value as two words.
   Unknown IDs receive no reply. This request convention needs independent verification.
5. Enable streaming after configuration. Each stream has its own sequence starting at zero
   here. Confirm sequence resets, rollover, ping payload and error behavior against reference captures.

## Settings and payloads

| Setting | Meaning | EasySpyServ behavior |
|---|---|---|
| 0 | Stream mask: IQ 1, audio 2, FFT 4 | All masks 0–7. Zero selects status only. Masks 3 and 7 are extensions |
| 1 | Stream enabled | 0 stops, 1 starts |
| 2 | Hardware gain index | Ignored |
| 100 | IQ encoding | 1 through 4 supported |
| 101 | IQ center Hz | Reopen in single mode or digitally tune in shared mode |
| 102 | IQ decimation stage | 0–6, output rate divided by 2^stage |
| 103 | Digital gain | Ignored, zero gain flags |
| 200–202 | Spectrum encoding, center and decimation | U8 only, tuning as for IQ, stages 0–6 |
| 203–205 | Spectrum dB offset, range and display width | Signed offset ±100, span 10–150, width 100–32768 |

Unknown settings are ignored. Invalid modes, unsupported formats, out-of-range tuning
and excessive decimation close the session. This policy needs client compatibility tests.

IQ stream 1 uses messages 100–103. Formats 1–4 correspond to offset binary U8,
signed I16, packed signed I24 and IEEE F32. Pairs are I then Q. The server subtracts
128 for signed conversion, shifts by 8 or 16 bits, or divides by 128 for float.
Wider containers cannot recover input precision. SDR++ applies a gain correction
from message flags and explicitly rejects I24 in the linked client.
At 2.4 MS/s payload alone costs 38.4, 76.8, 115.2 or 153.6 Mbit/s respectively.

Spectrum frames use stream 4, message 301, one byte per pixel. The experimental
mapping clips 255 × (1 + (dBFS + offset)/span) to 0–255. A full-scale bin-centered
tone reaches 255 at zero offset. The default is 1024 pixels over 100 dB.
Reference server scaling and client compatibility remain unverified.

FFT stream 4 defines
300 for DINT4 (format 5) and 301 for U8. The header specifies 100–32768 pixels,
10–150 dB span and maximum offset 100. Validate signed offset semantics,
bin ordering, DINT4 prediction and reset rules before implementing these paths.

## Variable-rate DDC

These private EasySpyServ SET and GET keys independently control IQ and
the samples feeding the FFT. The advertised six standard stages are unchanged.

| Key | Selects | Nonzero value |
|---|---|---|
| `0x45530101` | IQ target rate | Complex pairs/s |
| `0x45530102` | IQ divisor | Integer 1–4096 |
| `0x45530103` | FFT input target rate | Complex pairs/s |
| `0x45530104` | FFT input divisor | Integer 1–4096 |

For capture rate F, a target rate R must satisfy F/4096 ≤ R ≤ F and be
a whole number. Divisor D selects exactly F/D even if this is fractional.
Invalid values close the session. Setting either key to zero selects full
rate for that stream. The last SET wins among rate, divisor and legacy
stage (102 or 202). GET returns the selected value and zero for inactive
selectors. Setting a legacy stage clears the corresponding private keys.
A DDC SET sends client sync, resets only that channel's DSP history and
clamps its digital center to the new tuning range. Sequence numbers continue.
In shared mode the allowed offset is at most floor((F − output rate)/2).
Set the rate before the center. FFT width and the 20 Hz refresh cap still apply.

For example, after HELLO on a shared receiver, send SET words
`(0x45530101, 80000)`, `(101, 14035000)`, `(100, 2)`, then `(1, 1)` to
receive signed 16-bit IQ centered on 14.035 MHz if in range. Confirm the
rate via GET before enabling when server support is uncertain.

After N input pairs from reset the output count is floor(N × R/F) or
floor(N/D). Read the header length for every IQ packet. Empty blocks
produce no IQ packet. At 1 MS/s and 70 kS/s the 4096-pair input blocks
produce 286 or 287 pairs. Allow guard space for the filter transition.
For a 70 kHz usable span choose 80 kS/s.

## Single-sideband audio

The public header assigns AF stream 2 and messages 200–203. The following
controls and mono PCM convention are EasySpyServ extensions. No reference
implementation compatibility is assumed. All fields are little-endian words.

| ID | Control | Values | Default |
|---|---|---|---|
| 0x45530001 | AF encoding | 1 U8, 2 I16, 3 packed I24, 4 F32 | 2 |
| 0x45530002 | Audio samples per second | 8000–48000 | 48000 |
| 0x45530003 | Sideband | 1 USB, 2 LSB | 1 |
| 0x45530004 | Carrier offset Hz | Signed two’s complement relative to receiver center | 0 |
| 0x45530005 | Passband width Hz | 100–6000 | 2700 |

Each connection starts with the defaults above. AF controls are TCP-only.
Send SET commands before enabling. For example, set mask 6 for AF plus FFT,
select sideband 2 and width 2400, then set enabled to 1. GET reads the
current values. Status updates do not consume AF sequence numbers. AF-only
uses mask 2. IQ plus AF uses 3. All three data streams use 7.

For width W and carrier C, USB selects C+300 through C+300+W Hz. LSB selects
C−300−W through C−300 Hz. The selected band must fit inside the capture.
Input must be at least 8000 complex samples/s and 300+W must be strictly
below audio Nyquist. Parameters are validated together on activation and
after each live AF change. An invalid active combination ends the session.
Stop streaming before changing several interdependent limits.

Each AF packet carries floor(rate/100) mono samples except a possible shorter
last packet on file EOF. U8 centers on 128, signed integers use two’s complement,
and floats are normalized to ±1. Message type is 199 plus the format ID.
Changing a control resets audio filter history and discards partial packets.
No unsolicited extension messages are sent to clients using the default IQ mode.

Shared U8 capture can apply common half-band filters before individual AF
mixers for passbands near capture center. AF samples can differ slightly
from independent full-rate mixing. The input clock, requested passband,
packet sizes, settings and sequence rules stay the same.

## Operating behavior beyond framing

Airspy describes a full-band IQ path and a bandwidth-saving spectrum plus narrow
IQ path. The latter needs frequency translation, anti-alias filtering and independent
per-client decimation. A shared receiver needs control arbitration when listeners
join or leave, with client passbands constrained to the captured spectrum.
Shared mode keeps the hardware fixed even when only one listener remains.
The IQ and spectrum mixers accept offsets up to half the difference between
input and output rates. Single mode retains hardware control except for recordings and --read-only.
Stopped sessions expire after two minutes of inactivity by default.
Active hardware retunes and starts share a per-session restart budget. Dynamic controller handoff is pending.

A [distributed configuration example](https://github.com/hoseake/RTL-SDR/blob/main/SDRSharp/SDRSharp/spyserver.config)
also highlights deployment features: directory listing, station metadata, session
duration, client count, control permission, receiver selection and forced compression.
Treat these as separate operational features. No directory registration is performed.

## Receiver control

Opt in with --control-addr. Send Authorization with the Bearer scheme and the value of EASYSPYSERV_CONTROL_TOKEN. GET /v1/receiver and GET /v1/health report frequency_hz, sample_rate, generation, blocks, state, retunable, min_hz, max_hz and max_clients. Ready indicates that the requested configuration is available. Observe increasing blocks when streaming. The initial capture starts on demand.

POST /v1/retune accepts up to 1024 bytes with exactly one object such as `{"frequency_hz":7100000,"expected_generation":1}`. Check the returned generation before using new data sessions. HTTP 401 indicates authentication failure, 409 contention or stale generation, 422 unsupported tuning, and 503 unsuccessful capture verification. Re-read status after a failure. Control does not alter the binary protocol. AF settings remain per connection.
