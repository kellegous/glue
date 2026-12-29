//! Run explicitly with `cargo test -p yarder --test interop -- --ignored`.
//! Requires Go and permission to bind loopback sockets.
use std::{
    io::{self, BufRead, BufReader, Write},
    path::Path,
    process::{Child, Command, Stdio},
    sync::{Arc, Mutex, mpsc},
    time::Duration,
};

use base64::{Engine, engine::general_purpose::STANDARD};
use serde_json::Value;
use tracing_subscriber::prelude::*;
use yarder::{Client, ErrorCode, SinkConfig, proto::LogReq, rustls};

#[derive(Clone, Default)]
struct LocalOutput(Arc<Mutex<Vec<u8>>>);

impl Write for LocalOutput {
    fn write(&mut self, data: &[u8]) -> io::Result<usize> {
        self.0.lock().unwrap().extend_from_slice(data);
        Ok(data.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

struct Server {
    child: Child,
    lines: mpsc::Receiver<String>,
    info: Value,
}

impl Server {
    fn start(binary: &Path, tls: bool) -> Self {
        let mut command = Command::new(binary);
        if tls {
            command.arg("--tls");
        }
        let mut child = command
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .unwrap();
        let stdout = child.stdout.take().unwrap();
        let (tx, lines) = mpsc::channel();
        std::thread::spawn(move || {
            for line in BufReader::new(stdout).lines() {
                if tx.send(line.unwrap()).is_err() {
                    break;
                }
            }
        });
        let mut server = Self {
            child,
            lines,
            info: Value::Null,
        };
        server.info = server.next();
        server
    }

    fn next(&self) -> Value {
        let line = self
            .lines
            .recv_timeout(Duration::from_secs(15))
            .expect("Go handler did not respond within 15 seconds");
        serde_json::from_str(&line).unwrap()
    }

    fn config(&self) -> SinkConfig {
        format!(
            "yarder+{}?request-timeout=2s",
            self.info["url"].as_str().unwrap()
        )
        .parse()
        .unwrap()
    }
}

impl Drop for Server {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

fn request(app: &str) -> LogReq {
    LogReq {
        app: app.into(),
        writer_key: vec![0, 1, 2, 255, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15],
        writer_seq: u64::MAX,
        data: br#"{"ts":"2026-12-14T12:00:00Z","level":"info","fields":{"message":"hello from Rust","answer":7}}"#.to_vec(),
        ..Default::default()
    }
}

#[tokio::test]
#[ignore = "requires Go and loopback sockets; run with --ignored"]
async fn interoperates_with_go_over_http_and_https() {
    let temp = tempfile::tempdir().unwrap();
    let binary = temp.path().join("yarder-go-server");
    let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("../..");
    let output = Command::new("go")
        .current_dir(root)
        .args(["build", "-o"])
        .arg(&binary)
        .arg("./rust/yarder/tests/fixtures/go-server")
        .output()
        .unwrap();
    assert!(
        output.status.success(),
        "Go fixture build failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );

    let server = Server::start(&binary, false);
    let config = server.config();
    let client = Client::new(&config).unwrap();
    let original = request("interop");
    client.log(original.clone()).await.unwrap();
    let received = server.next();
    assert_eq!(received["app"], original.app.as_str());
    assert_eq!(received["writer_seq"].as_u64(), Some(u64::MAX));
    assert_eq!(
        received["writer_key"],
        STANDARD.encode(&original.writer_key)
    );
    assert_eq!(received["data"], STANDARD.encode(&original.data));
    assert_eq!(received["content_type"], "application/proto");

    let mut incompatible = request("interop");
    incompatible.data = br#"{"timestamp":"2026-12-14T12:00:00Z","level":"INFO"}"#.to_vec();
    let error = client.log(incompatible).await.unwrap_err();
    assert_eq!(error.code, ErrorCode::Internal);
    assert!(error.to_string().contains("log entry is missing time"));
    server.next();

    let error = client.log(request("unavailable")).await.unwrap_err();
    assert_eq!(error.code, ErrorCode::Unavailable);
    assert_eq!(server.next()["app"], "unavailable");

    let mut config = config;
    config.request_timeout = Duration::from_millis(100);
    let client = Client::new(&config).unwrap();
    let error = tokio::time::timeout(Duration::from_secs(3), client.log(request("slow")))
        .await
        .expect("request timeout was not applied")
        .unwrap_err();
    assert_eq!(error.code, ErrorCode::DeadlineExceeded);
    assert_eq!(server.next()["app"], "slow");

    let server = Server::start(&binary, true);
    let config = server.config();
    // The default trust store must reject the fixture's self-signed certificate.
    assert!(
        Client::new(&config)
            .unwrap()
            .log(request("untrusted"))
            .await
            .is_err()
    );
    let cert = STANDARD
        .decode(server.info["certificate"].as_str().unwrap())
        .unwrap();
    let mut roots = rustls::RootCertStore::empty();
    roots
        .add(rustls::pki_types::CertificateDer::from(cert))
        .unwrap();
    let tls = rustls::ClientConfig::builder_with_provider(Arc::new(
        rustls::crypto::aws_lc_rs::default_provider(),
    ))
    .with_safe_default_protocol_versions()
    .unwrap()
    .with_root_certificates(roots)
    .with_no_client_auth();
    let client = Client::with_tls_config(&config, Arc::new(tls)).unwrap();
    client.log(request("tls-interop")).await.unwrap();
    assert_eq!(server.next()["app"], "tls-interop");

    {
        let server = Server::start(&binary, false);
        let endpoint = server.info["url"].as_str().unwrap();
        let spec = format!("yarder?url={endpoint}&level=warn&request-timeout=2s")
            .parse()
            .unwrap();
        let mut registry = logging::SinkRegistry::new();
        yarder::register(&mut registry, "registered-sink");
        let (layers, shutdown) = registry.build(&[spec]).unwrap();
        tracing::subscriber::with_default(tracing_subscriber::registry().with(layers), || {
            tracing::info!("below remote threshold");
            tracing::warn!("accepted by remote sink");
        });
        shutdown.shutdown().unwrap();
        let received = server.next();
        assert_eq!(received["app"], "registered-sink");
        assert_eq!(received["writer_seq"], 1);
        let data = STANDARD.decode(received["data"].as_str().unwrap()).unwrap();
        let event: Value = serde_json::from_slice(&data).unwrap();
        assert_eq!(event["msg"], "accepted by remote sink");
        assert!(event["fields"].get("message").is_none());
        assert_eq!(event["level"], "warn");
    }

    // A real tracing event goes through the formatting writer and worker to Go.
    // TRACE enables transport diagnostics too: the worker must suppress them to
    // avoid feeding HTTP logs recursively into its own queue.
    let server = Server::start(&binary, false);
    let mut config = server.config();
    config.config.app = "tracing-service".into();
    let (writer, shutdown) = yarder::connect(Some(&config)).unwrap();
    let shutdown = shutdown.unwrap();
    let statistics = shutdown.statistics();
    let local = LocalOutput::default();
    let output = local.clone();
    tracing_subscriber::registry()
        .with(tracing_subscriber::filter::LevelFilter::TRACE)
        .with(
            tracing_subscriber::fmt::layer()
                .json()
                .with_writer(move || output.clone()),
        )
        .with(writer.map(|writer| tracing_subscriber::fmt::layer().json().with_writer(writer)))
        .try_init()
        .unwrap();
    {
        let span = tracing::info_span!("request", request_id = 42);
        let _entered = span.enter();
        tracing::info!(answer = 7, "hello from tracing");
        tracing::trace!("trace event");
        tracing::debug!("debug event");
        tracing::warn!("warn event");
        tracing::error!("error event");
    }
    shutdown.shutdown_async().await.unwrap();
    let received = server.next();
    assert_eq!(received["app"], "tracing-service");
    assert_eq!(received["writer_seq"], 1);
    let json = STANDARD.decode(received["data"].as_str().unwrap()).unwrap();
    let event: Value = serde_json::from_slice(&json).unwrap();
    assert_eq!(event["msg"], "hello from tracing");
    assert!(event["fields"].get("message").is_none());
    assert_eq!(event["fields"]["answer"], 7);
    assert_eq!(event["span"]["request_id"], 42);
    assert_eq!(event["level"], "info");
    assert!(event["ts"].is_string());
    assert!(event.get("timestamp").is_none());
    for (sequence, level) in [(2, "debug"), (3, "debug"), (4, "warn"), (5, "error")] {
        let received = server.next();
        assert_eq!(received["writer_seq"], sequence);
        let json = STANDARD.decode(received["data"].as_str().unwrap()).unwrap();
        let event: Value = serde_json::from_slice(&json).unwrap();
        assert_eq!(event["level"], level);
        assert!(event["ts"].is_string());
    }
    let output = local.0.lock().unwrap();
    let console: Vec<Value> = serde_json::Deserializer::from_slice(&output)
        .into_iter()
        .map(Result::unwrap)
        .collect();
    assert_eq!(console.len(), 5);
    assert!(console[0]["timestamp"].is_string());
    assert!(console[0].get("ts").is_none());
    assert_eq!(console[0]["level"], "INFO");
    assert_eq!(console[1]["level"], "TRACE");
    assert_eq!(console[0]["fields"]["message"], "hello from tracing");
    assert_eq!(console[0]["fields"]["answer"], event["fields"]["answer"]);
    let stats = statistics.snapshot();
    assert_eq!(
        stats.enqueued, 5,
        "transport diagnostics recursively entered the sink"
    );
    assert_eq!(stats.delivered, 5);
    assert_eq!(stats.failed, 0);
}
