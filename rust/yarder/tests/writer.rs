use std::{
    io,
    io::Write,
    sync::{Arc, Mutex},
};
use tracing_subscriber::{fmt::MakeWriter, prelude::*};
use yarder::{Config, Delivery, Record};

#[derive(Clone, Default)]
struct Recording {
    records: Arc<Mutex<Vec<Record>>>,
    closed: Arc<Mutex<bool>>,
}

impl Delivery for Recording {
    fn enqueue(&self, record: Record) {
        assert!(!*self.closed.lock().unwrap());
        self.records.lock().unwrap().push(record);
    }

    fn shutdown(&self) -> io::Result<()> {
        *self.closed.lock().unwrap() = true;
        Ok(())
    }
}

#[test]
fn oversized_formatting_is_discarded_whole_and_counted() {
    let delivery = Recording::default();
    let mut config = Config::new("service");
    config.max_record_bytes = 5;
    let (writer, shutdown) = yarder::writer(config, delivery.clone());
    let statistics = shutdown.statistics();
    let mut event = writer.make_writer();
    event.write_all(b"1234").unwrap();
    event.write_all(b"56").unwrap();
    event.write_all(b"trailing data").unwrap();
    drop(event);
    let mut valid = writer.make_writer();
    valid.write_all(b"12345").unwrap();
    drop(valid);
    shutdown.shutdown().unwrap();
    let records = delivery.records.lock().unwrap();
    assert_eq!(records.len(), 1);
    assert_eq!(records[0].data, b"12345");
    assert_eq!(statistics.snapshot().dropped_oversized, 1);
}

#[test]
fn absent_sink_keeps_local_logging_and_never_creates_delivery() {
    let (remote, shutdown) = yarder::optional_writer::<Recording, io::Error>(None, |_| {
        panic!("disabled sink must not construct delivery")
    })
    .unwrap();
    assert!(shutdown.is_none());
    let local = Recording::default();
    let (local_writer, local_shutdown) = yarder::writer(Config::new("local"), local.clone());
    let subscriber = tracing_subscriber::registry()
        .with(
            tracing_subscriber::fmt::layer()
                .json()
                .with_writer(local_writer),
        )
        .with(remote.map(|writer| tracing_subscriber::fmt::layer().json().with_writer(writer)));
    tracing::subscriber::with_default(subscriber, || tracing::info!("still local"));
    local_shutdown.shutdown().unwrap();
    assert_eq!(local.records.lock().unwrap().len(), 1);
}

#[test]
fn configured_sink_passes_transport_options_and_propagates_startup_errors() {
    let config = "yarder+https://example.com/logs?app=remote&queue-size=2"
        .parse::<yarder::SinkConfig>()
        .unwrap();
    let recording = Recording::default();
    let (writer, shutdown) = yarder::optional_writer(Some(&config), |options| {
        assert_eq!(options.endpoint().as_str(), "https://example.com/logs");
        assert_eq!(options.queue_size, 2);
        Ok::<_, io::Error>(recording.clone())
    })
    .unwrap();
    let mut event = writer.unwrap().make_writer();
    event.write_all(b"event").unwrap();
    drop(event);
    shutdown.unwrap().shutdown().unwrap();
    assert_eq!(recording.records.lock().unwrap()[0].app, "remote");

    let result = yarder::optional_writer::<Recording, _>(Some(&config), |_| Err("startup failed"));
    assert!(matches!(result, Err("startup failed")));
}

#[test]
fn composes_with_another_layer_and_preserves_structured_events() {
    let remote = Recording::default();
    let local = Recording::default();
    let (remote_writer, shutdown) = yarder::writer(Config::new("service"), remote.clone());
    let (local_writer, local_shutdown) = yarder::writer(Config::new("local"), local.clone());
    let subscriber = tracing_subscriber::registry()
        .with(
            tracing_subscriber::fmt::layer()
                .json()
                .with_writer(local_writer),
        )
        .with(
            tracing_subscriber::fmt::layer()
                .json()
                .with_writer(remote_writer),
        );
    tracing::subscriber::with_default(subscriber, || {
        let span = tracing::info_span!("request", request_id = 42);
        let _entered = span.enter();
        tracing::info!(answer = 7, "hello");
    });
    shutdown.shutdown().unwrap();
    local_shutdown.shutdown().unwrap();
    for recording in [&remote, &local] {
        let records = recording.records.lock().unwrap();
        assert_eq!(records.len(), 1);
        let data: serde_json::Value = serde_json::from_slice(&records[0].data).unwrap();
        assert_eq!(data["fields"]["message"], "hello");
        assert_eq!(data["fields"]["answer"], 7);
        assert_eq!(data["span"]["request_id"], 42);
    }
    assert_eq!(remote.records.lock().unwrap()[0].app, "service");
}

#[test]
fn buffers_writes_until_drop_and_closes_admission_before_shutdown() {
    let delivery = Recording::default();
    let (writer, shutdown) = yarder::writer(Config::new("service"), delivery.clone());
    let mut event = writer.make_writer();
    event.write_all(b"first ").unwrap();
    event.flush().unwrap();
    event.write_all(b"second").unwrap();
    assert!(delivery.records.lock().unwrap().is_empty());
    drop(event);
    assert_eq!(delivery.records.lock().unwrap()[0].data, b"first second");
    let mut pending = writer.make_writer();
    pending.write_all(b"late").unwrap();
    shutdown.shutdown().unwrap();
    drop(pending);
    assert!(*delivery.closed.lock().unwrap());
    assert_eq!(delivery.records.lock().unwrap().len(), 1);
}
