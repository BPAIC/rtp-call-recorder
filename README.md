# RTP Call Recorder

SPDX-License-Identifier: Apache-2.0

RTP Call Recorder is an independent service for SIP phones that can send call recording audio as RTP streams over a TCP-controlled recording flow.

The recorder listens for a TCP control connection, allocates a UDP RTP port for each call, receives audio packets, writes PCM WAV files, and can optionally deliver finished recordings to a configured HTTP ingest endpoint with retry/backoff.

## What It Does

- listens on a TCP control port, for example `:10000`
- allocates a separate even-numbered UDP RTP port per call
- returns the configured server address and allocated RTP port to the phone
- receives RTP media and stores a mono PCM16 WAV file
- supports limited packet reordering with a small jitter buffer
- inserts short silence spans when packets are missing
- closes recordings after an idle timeout or a stop command
- optionally queues finished recordings to a local outbox and uploads them to an HTTP ingest endpoint

## Compatibility

Tested with some Fanvil SIP phone models that support RTP recording over a TCP control channel.

Other SIP phones may work if they use the same TCP control and RTP media behavior. Compatibility depends on the phone firmware and recording settings.

## Supported Codecs

- `PCMU` / G.711 u-law
- `PCMA` / G.711 A-law
- `G722`

G.722 recordings are saved as PCM16 WAV at 16000 Hz mono.

## Installation

```bash
go build -o rtp-call-recorder ./cmd/rtp-call-recorder
```

Cross-build a Linux AMD64 binary:

```bash
GOOS=linux GOARCH=amd64 go build -o rtp-call-recorder ./cmd/rtp-call-recorder
```

## Configuration

```bash
./rtp-call-recorder \
  -listen :10000 \
  -server-addr 203.0.113.10 \
  -output /var/lib/rtp-call-recorder/recordings \
  -outbox /var/lib/rtp-call-recorder/outbox \
  -idle-timeout 12s \
  -jitter-buffer 4 \
  -media-start-port 10100 \
  -media-end-port 10998
```

When the recorder is behind NAT and the externally exposed UDP ports differ from internal ports, configure the advertised range:

```bash
./rtp-call-recorder \
  -listen :10000 \
  -server-addr 203.0.113.10 \
  -media-start-port 10100 \
  -media-end-port 10102 \
  -advertise-media-start-port 45100 \
  -advertise-media-end-port 45102
```

Optional HTTP ingest delivery:

```bash
./rtp-call-recorder \
  -listen :10000 \
  -server-addr 203.0.113.10 \
  -output /var/lib/rtp-call-recorder/recordings \
  -ingest-url http://127.0.0.1:8000/internal/v1/recordings \
  -ingest-token change-me
```

## Running As A Service

A sample systemd unit is available at `deploy/rtp-call-recorder.service`.

Create the service user and directories before enabling the unit:

```bash
sudo useradd --system --home-dir /var/lib/rtp-call-recorder --shell /usr/sbin/nologin rtp-call-recorder
sudo install -d -o rtp-call-recorder -g rtp-call-recorder /opt/rtp-call-recorder
sudo install -d -o rtp-call-recorder -g rtp-call-recorder /var/lib/rtp-call-recorder/recordings
sudo install -d -o rtp-call-recorder -g rtp-call-recorder /var/lib/rtp-call-recorder/outbox
```

## Storage Layout

Recordings are stored under the configured output directory in date-based subdirectories. Each call produces one WAV file.

If `-ingest-url` is configured, failed uploads stay in the outbox directory as JSON metadata files and are retried with backoff.

## Security Considerations

- Bind the TCP control port and UDP media range only where needed.
- Use firewall rules to restrict which phones can reach the recorder.
- Treat recordings as sensitive data.
- Protect the output and outbox directories with appropriate filesystem permissions.
- Use HTTPS and a strong bearer token for the ingest endpoint when it is not local-only.

## Compliance Notice

This software can record telephone calls. Users are responsible for complying with all applicable consent, privacy, retention, labor, and monitoring laws in their jurisdiction.

## Disclaimer

This project is an independent open-source RTP call recording tool. It is not affiliated with, endorsed by, sponsored by, or approved by Fanvil.

Fanvil and related product names are trademarks of their respective owners. They are mentioned only to describe compatibility.

This repository does not include vendor binaries, firmware, proprietary tools, configuration dumps, internal traces, copyrighted vendor documentation, or call recordings.

## License

Apache-2.0. See `LICENSE`.
