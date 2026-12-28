# Yarder

Composable Yarder logging for `tracing_subscriber`. The crate currently provides
configuration, optional Clap arguments, a formatting writer, a bounded background
worker, and an async ConnectRPC client. Services retain control of subscriber
installation and console formatting.

For a repeatable sink list shared with Go services, call `yarder::register`
with a registry from the sibling [`logging` crate](../logging). Run the
example from the workspace with the `clap` feature enabled.

```sh
cargo run -p yarder --example yarder-sinks --features clap -- \
  --log.to 'stderr?level=debug&format=text' \
  --log.to 'yarder?url=https://logs.example.com&app=my-service&level=info'
```

Each sink has its own level filter. An explicit list selects all destinations.
With no flags, the example uses text on stderr at INFO.

Enable CLI support with `yarder = { path = "../yarder", features = ["clap"] }`
and flatten `yarder::Args` into your service's Clap parser. It adds this optional
flag:

```text
--log-sink 'yarder+https://logs.example.com?app=my-service'
```

`Args::log_sink` is `None` when the flag is omitted. Use `connect` to start
delivery only when configured and map the returned writer into an optional layer:

```rust,ignore
use tracing_subscriber::prelude::*;

let (writer, shutdown) = yarder::connect(args.logging.log_sink.as_ref())?;
let remote = writer.map(|writer| {
    tracing_subscriber::fmt::layer().json().with_writer(writer)
});
tracing_subscriber::registry()
    .with(console_layer)
    .with(remote)
    .try_init()?;
```

With no flag, no worker, runtime, or network resources are created and the console
layer continues to work. Each formatting operation becomes one JSON record,
including event fields and span context. The built-in worker converts remote
records to Squelch's required metadata: `timestamp` becomes `ts` and `level` is
lowercase. `TRACE` maps to Zap's `debug` level. The remaining fields, including
`fields`, `target`, `span`, and `spans`, are preserved. Existing `ts` values are
retained. Console output keeps its original tracing-subscriber JSON format.

Retain the optional shutdown handle until HTTP handling and other log producers
have stopped. Call `shutdown.shutdown()` synchronously or
`shutdown.shutdown_async().await` in a Tokio service. Capture
`shutdown.statistics()` beforehand to retain delivery counters after shutdown.
Dropping a handle does not drain; dropping the last writer/handle cancels delivery.

Without Clap, parse a URL with `value.parse::<yarder::SinkConfig>()`, or use
`SinkConfig::parse_with_app(value, "my-service")` to supply a fallback application
name. A nonempty URL `app` overrides the fallback. Plain parsing defaults to an
empty application name, as the Go sink does.

Both `yarder+http` and `yarder+https` are supported. The parsed endpoint uses
HTTP(S), retains any path prefix, and excludes configuration query parameters.

| Query parameter | Default |
| --- | --- |
| `app` | empty, or the supplied fallback |
| `queue-size` | `100` |
| `max-record-bytes` | `1048576` (Rust extension) |
| `drain-timeout` | `1m` |
| `retry-limit` | `5` total attempts |
| `base-retry-delay` | `100ms` |
| `max-retry-delay` | `10s` |
| `request-timeout` | `30s` |

Empty values retain defaults. Durations accept units such as `ms`, `s`, `m`,
`h`, and compound values such as `1m30s`. Counts and durations must be positive;
the base retry delay must not exceed the maximum. Unknown or repeated options,
credentials, fragments, and invalid endpoints are rejected at parse time.
Programmatic changes are validated again before starting a worker.

## Delivery behavior

The dedicated worker thread owns a Tokio runtime, so services can use the sink
with synchronous startup/shutdown or with their own async runtime. Logging calls
only buffer and enqueue; they never wait for HTTP. Network activity starts on the
first record. Worker tracing is disabled to prevent transport diagnostics from
recursively entering its own queue.

The queue holds at most `queue-size` pending records, plus one in-flight record.
Overflow drops the oldest pending record. Formatted records larger than
`max-record-bytes` are discarded whole, without sending truncated JSON. The writer
stops buffering as soon as the limit is exceeded.

Each worker creates a random 16-byte writer key. Sequence numbers start at one
and are assigned under the queue lock. Retries reuse the exact key, sequence,
and data. Delivery is sequential with exponential backoff capped by
`max-retry-delay`. Transient Connect errors (`unavailable`, `deadline_exceeded`,
`resource_exhausted`, `aborted`, `internal`, and `unknown`) are retried; permanent
errors discard the record immediately. `retry-limit` includes the initial attempt.

Shutdown closes admission and drains accepted records for at most
`drain-timeout`. A timeout cancels the request/backoff and discards pending work.
No disk spool is used. Delivery is best effort: outages and overflow lose records,
and retries may duplicate a record if the server accepted an earlier attempt.
Draining is not a guarantee that all records reached the collector. Shutdown
returns an error on a drain timeout, invalid record metadata, or failed RPC delivery; drop counters report
other losses. Callers choose whether those errors affect the service's exit status.

`Writer::statistics()`, `Shutdown::statistics()`, and `Worker::statistics()` return
a shared counter handle. Snapshots expose enqueued, delivered, failed,
dropped-overflow, dropped-oversized, and dropped-shutdown totals. They can feed
service metrics without emitting recursive log events.
`Statistics::last_error()` retains the latest formatting or RPC error, including
its source chain, and can be read while delivery is retrying or after shutdown.
It remains available if a later retry succeeds. Failed-delivery shutdown errors
include this detail as well as the failed-record count.

For custom backends, `writer` and `optional_writer` still accept a service-supplied
`Delivery` implementation.

## RPC client

`yarder::Client::new(&config)` creates an HTTP or HTTPS client without contacting
the server. Its async `log(LogReq)` method sends a single Connect protobuf request
to `<endpoint>/yarder.Yarder/Log` and decodes the empty response. Calls require
a Tokio runtime. `request-timeout` bounds each call; Connect errors retain their
status code. The worker applies the remaining delivery options.

`yarder::proto` exports messages and the service client generated from the shared
`logging/yarder/yarder.proto`, so the Rust and Go wire contracts have one source.
Building requires `protoc` on `PATH` (or the `PROTOC` environment variable) and
the repository layout containing that shared source. For example, from `rust/`:

```sh
PROTOC=../bin/protoc cargo build -p yarder
```

When using the RPC client directly, the caller supplies `app`, `writer_key`,
`writer_seq`, and `data` in `LogReq`. `data` must already use the collector's JSON
schema, including an RFC 3339 `ts` and a Zap-compatible `level`; the low-level
client sends it unchanged. Keep the
same key and sequence when retrying a record. The built-in worker owns
random writer keys, sequence allocation, queues, retries, and draining.

HTTPS uses bundled Mozilla CA roots and verifies the server's certificate and
hostname. For a private CA or mutual TLS, construct a `yarder::rustls::ClientConfig`
and pass it to `Client::with_tls_config`.

The `intu` service uses ConnectRPC 0.9.1 and JSON tracing output, matching this
client. It uses `connect` to add the optional remote layer alongside its JSON
console layer and drains after the server and scheduler stop. The RPC client
alone should not be called from synchronous tracing callbacks.

Try the small tracing example, with or without remote output:

```sh
cd rust
cargo run -p yarder --example tracing --features clap
cargo run -p yarder --example tracing --features clap -- \
  --log-sink 'yarder+http://localhost:8080?app=example'
```

Run the Rust-to-Go interoperability test explicitly (Go and loopback sockets are
required):

```sh
cd rust
cargo test -p yarder --test interop -- --ignored
```

It builds a fixture using the real generated Go handler and verifies HTTP/HTTPS,
path prefixes, binary fields, full-width sequence numbers, RPC errors, request
deadlines, rejection of untrusted certificates, and trust of a custom test CA. It
also sends an actual tracing event through the worker, verifies its fields and
span context, and checks that transport tracing does not recursively enqueue logs.
The fixture parses `ts` as a Go `time.Time` and `level` as a Zap level, matching
Squelch's store validation. It rejects unconverted tracing JSON and accepts all
five tracing levels after worker normalization, while console JSON stays unchanged.
Unit tests exercise retry identity, queue overflow, size limits, failed delivery,
drop cancellation, and shutdown during an outage.
