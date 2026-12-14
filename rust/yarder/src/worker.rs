use std::{
    collections::VecDeque,
    io,
    sync::{Arc, Mutex, atomic::Ordering, mpsc},
    thread::JoinHandle,
};

use tokio::sync::Notify;
use tokio_util::sync::CancellationToken;

use crate::{
    Client, ConnectError, Delivery, ErrorCode, Record, SinkConfig, Statistics, proto::LogReq,
};

struct Queue {
    records: VecDeque<LogReq>,
    sequence: u64,
    closed: bool,
}

struct State {
    queue: Mutex<Queue>,
    wake: Notify,
    cancel: CancellationToken,
    statistics: Statistics,
}

/// Bounded, best-effort delivery on a dedicated thread and Tokio runtime.
///
/// Enqueue never waits for HTTP. Overflow discards the oldest pending record;
/// the in-flight record is retained. Retries preserve writer identity and order.
/// Worker tracing is disabled so transport diagnostics cannot feed this sink.
/// Dropping a worker cancels it without waiting; explicit shutdown drains it.
pub struct Worker {
    state: Arc<State>,
    options: SinkConfig,
    writer_key: [u8; 16],
    completed: Mutex<mpsc::Receiver<()>>,
    thread: Mutex<Option<JoinHandle<()>>>,
}

trait Transport: Send + 'static {
    async fn log(&self, request: LogReq) -> Result<(), ConnectError>;
}

impl Transport for Client {
    async fn log(&self, request: LogReq) -> Result<(), ConnectError> {
        self.log(request).await
    }
}

impl Worker {
    /// Validate configuration and start the worker without contacting Yarder.
    /// No service runtime is required, including during synchronous shutdown.
    pub fn new(options: &SinkConfig) -> io::Result<Self> {
        options
            .validate()
            .map_err(|err| io::Error::new(io::ErrorKind::InvalidInput, err))?;
        let runtime = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()?;
        let client = {
            let _guard = runtime.enter();
            Client::new(options)?
        };
        Self::spawn(options.clone(), runtime, client)
    }

    fn spawn(
        options: SinkConfig,
        runtime: tokio::runtime::Runtime,
        client: impl Transport,
    ) -> io::Result<Self> {
        let mut writer_key = [0; 16];
        getrandom::fill(&mut writer_key).map_err(io::Error::other)?;
        let state = Arc::new(State {
            queue: Mutex::new(Queue {
                records: VecDeque::new(),
                sequence: 0,
                closed: false,
            }),
            wake: Notify::new(),
            cancel: CancellationToken::new(),
            statistics: Statistics::default(),
        });
        let (done, completed) = mpsc::channel();
        let thread_state = state.clone();
        let thread_options = options.clone();
        let thread = std::thread::Builder::new()
            .name("yarder".into())
            .spawn(move || {
                tracing::subscriber::with_default(
                    tracing::subscriber::NoSubscriber::default(),
                    || {
                        runtime.block_on(run(&thread_state, &thread_options, client));
                        // Do not wait indefinitely for uncancellable blocking DNS.
                        runtime.shutdown_background();
                    },
                );
                let _ = done.send(());
            })?;
        Ok(Self {
            state,
            options,
            writer_key,
            completed: Mutex::new(completed),
            thread: Mutex::new(Some(thread)),
        })
    }

    pub fn statistics(&self) -> Statistics {
        self.state.statistics.clone()
    }
}

impl Delivery for Worker {
    fn enqueue(&self, record: Record) {
        let counts = &self.state.statistics.0;
        if record.data.len() > self.options.config.max_record_bytes {
            counts.dropped_oversized.fetch_add(1, Ordering::Relaxed);
            return;
        }
        let mut queue = self
            .state
            .queue
            .lock()
            .unwrap_or_else(|err| err.into_inner());
        if queue.closed {
            counts.dropped_shutdown.fetch_add(1, Ordering::Relaxed);
            return;
        }
        let Some(sequence) = queue.sequence.checked_add(1) else {
            counts.failed.fetch_add(1, Ordering::Relaxed);
            return;
        };
        queue.sequence = sequence;
        if queue.records.len() == self.options.queue_size {
            queue.records.pop_front();
            counts.dropped_overflow.fetch_add(1, Ordering::Relaxed);
        }
        queue.records.push_back(LogReq {
            app: record.app,
            writer_key: self.writer_key.to_vec(),
            writer_seq: sequence,
            data: record.data,
            ..Default::default()
        });
        counts.enqueued.fetch_add(1, Ordering::Relaxed);
        drop(queue);
        self.state.wake.notify_one();
    }

    fn shutdown(&self) -> io::Result<()> {
        self.state
            .queue
            .lock()
            .unwrap_or_else(|err| err.into_inner())
            .closed = true;
        self.state.wake.notify_one();
        let mut thread = self.thread.lock().unwrap_or_else(|err| err.into_inner());
        if thread.is_some() {
            let result = self
                .completed
                .lock()
                .unwrap_or_else(|err| err.into_inner())
                .recv_timeout(self.options.drain_timeout);
            match result {
                Ok(()) => {
                    if thread.take().unwrap().join().is_err() {
                        return Err(io::Error::other("Yarder worker panicked"));
                    }
                }
                Err(mpsc::RecvTimeoutError::Timeout) => {
                    self.state.cancel.cancel();
                    // Detach instead of waiting beyond the drain deadline.
                    thread.take();
                    return Err(io::Error::new(
                        io::ErrorKind::TimedOut,
                        "Yarder drain timeout",
                    ));
                }
                Err(mpsc::RecvTimeoutError::Disconnected) => {
                    let _ = thread.take().unwrap().join();
                    return Err(io::Error::other("Yarder worker stopped unexpectedly"));
                }
            }
        }
        let failed = self.statistics().snapshot().failed;
        if failed != 0 {
            let error = self
                .statistics()
                .last_error()
                .unwrap_or_else(|| "unknown delivery error".into());
            return Err(io::Error::other(format!(
                "Yarder failed to deliver {failed} records: {error}"
            )));
        }
        Ok(())
    }

    fn statistics(&self) -> Statistics {
        self.statistics()
    }
}

impl Drop for Worker {
    fn drop(&mut self) {
        self.state
            .queue
            .lock()
            .unwrap_or_else(|err| err.into_inner())
            .closed = true;
        self.state.cancel.cancel();
        self.state.wake.notify_one();
    }
}

async fn run(state: &State, options: &SinkConfig, client: impl Transport) {
    loop {
        let notified = state.wake.notified();
        let (record, closed) = {
            let mut queue = state.queue.lock().unwrap_or_else(|err| err.into_inner());
            (queue.records.pop_front(), queue.closed)
        };
        if let Some(record) = record {
            let record = match crate::record::prepare(record) {
                Ok(record) => record,
                Err(error) => {
                    state.statistics.record_error(&error);
                    state.statistics.0.failed.fetch_add(1, Ordering::Relaxed);
                    continue;
                }
            };
            if record.data.len() > options.config.max_record_bytes {
                state
                    .statistics
                    .0
                    .dropped_oversized
                    .fetch_add(1, Ordering::Relaxed);
                continue;
            }
            let result = tokio::select! {
                biased;
                _ = state.cancel.cancelled() => None,
                result = deliver(&client, record, options, &state.statistics) => Some(result),
            };
            match result {
                Some(Ok(())) => {
                    state.statistics.0.delivered.fetch_add(1, Ordering::Relaxed);
                }
                Some(Err(_)) => {
                    state.statistics.0.failed.fetch_add(1, Ordering::Relaxed);
                }
                None => {
                    state
                        .statistics
                        .0
                        .dropped_shutdown
                        .fetch_add(1, Ordering::Relaxed);
                    break;
                }
            }
        } else if closed {
            break;
        } else {
            tokio::select! {
                _ = state.cancel.cancelled() => break,
                _ = notified => {},
            }
        }
    }
    let mut queue = state.queue.lock().unwrap_or_else(|err| err.into_inner());
    state
        .statistics
        .0
        .dropped_shutdown
        .fetch_add(queue.records.len() as u64, Ordering::Relaxed);
    queue.records.clear();
}

async fn deliver(
    client: &impl Transport,
    record: LogReq,
    options: &SinkConfig,
    statistics: &Statistics,
) -> Result<(), ConnectError> {
    let mut delay = options.base_retry_delay;
    for attempt in 1..=options.retry_limit {
        // Enforce deadlines here too, so every transport obeys the same bound.
        let result = tokio::time::timeout(options.request_timeout, client.log(record.clone()))
            .await
            .unwrap_or_else(|_| Err(ConnectError::deadline_exceeded("Yarder request timeout")));
        if let Err(error) = &result {
            statistics.record_error(error);
        }
        match result {
            Ok(()) => return Ok(()),
            Err(error) if attempt == options.retry_limit || !retryable(error.code) => {
                return Err(error);
            }
            Err(_) => {
                tokio::time::sleep(delay).await;
                delay = delay.saturating_mul(2).min(options.max_retry_delay);
            }
        }
    }
    unreachable!("retry-limit is validated as positive")
}

fn retryable(code: ErrorCode) -> bool {
    matches!(
        code,
        ErrorCode::Unavailable
            | ErrorCode::DeadlineExceeded
            | ErrorCode::ResourceExhausted
            | ErrorCode::Aborted
            | ErrorCode::Internal
            | ErrorCode::Unknown
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{
        sync::atomic::AtomicBool,
        time::{Duration, Instant},
    };

    struct Mock {
        calls: mpsc::Sender<LogReq>,
        failures: Mutex<u64>,
        permanent: bool,
        gate: Option<Arc<Notify>>,
        first: AtomicBool,
        hang: bool,
    }

    impl Transport for Mock {
        async fn log(&self, request: LogReq) -> Result<(), ConnectError> {
            self.calls.send(request).unwrap();
            if self.hang {
                std::future::pending::<()>().await;
            }
            if self.first.swap(false, Ordering::Relaxed)
                && let Some(gate) = &self.gate
            {
                gate.notified().await;
            }
            if self.permanent {
                return Err(ConnectError::invalid_argument("bad record"));
            }
            let mut failures = self.failures.lock().unwrap();
            if *failures > 0 {
                *failures -= 1;
                return Err(ConnectError::unavailable("offline"));
            }
            Ok(())
        }
    }

    fn options() -> SinkConfig {
        "yarder+http://localhost?app=test&queue-size=2&retry-limit=3&base-retry-delay=1ms&max-retry-delay=2ms&drain-timeout=2s"
            .parse().unwrap()
    }

    fn start(
        options: SinkConfig,
        failures: u64,
        permanent: bool,
        gate: Option<Arc<Notify>>,
        hang: bool,
    ) -> (Worker, mpsc::Receiver<LogReq>) {
        options.validate().unwrap();
        let runtime = tokio::runtime::Builder::new_current_thread()
            .enable_all()
            .build()
            .unwrap();
        let (calls, receiver) = mpsc::channel();
        let client = Mock {
            calls,
            failures: Mutex::new(failures),
            permanent,
            gate,
            first: AtomicBool::new(true),
            hang,
        };
        (Worker::spawn(options, runtime, client).unwrap(), receiver)
    }

    fn record(data: &[u8]) -> Record {
        Record {
            app: "test".into(),
            data: serde_json::to_vec(&serde_json::json!({
                "timestamp": "2026-12-14T12:00:00Z", "level": "INFO",
                "fields": { "message": String::from_utf8_lossy(data) },
            }))
            .unwrap(),
        }
    }

    fn next(calls: &mpsc::Receiver<LogReq>) -> LogReq {
        calls.recv_timeout(Duration::from_secs(2)).unwrap()
    }

    #[test]
    fn retries_preserve_identity_and_sequence_order() {
        let (worker, calls) = start(options(), 2, false, None, false);
        worker.enqueue(record(b"one"));
        // Wait until the first record is in flight before filling the queue.
        let first = next(&calls);
        worker.enqueue(record(b"two"));
        worker.shutdown().unwrap();
        assert_eq!(first.writer_key.len(), 16);
        assert_eq!(first.writer_seq, 1);
        for _ in 0..2 {
            let retry = next(&calls);
            assert_eq!(retry.writer_key, first.writer_key);
            assert_eq!(retry.writer_seq, first.writer_seq);
            assert_eq!(retry.data, first.data);
        }
        let second = next(&calls);
        assert_eq!(second.writer_key, first.writer_key);
        assert_eq!(second.writer_seq, 2);
        assert_eq!(worker.statistics().snapshot().delivered, 2);
    }

    #[test]
    fn overflow_drops_oldest_pending_without_blocking_producer() {
        let gate = Arc::new(Notify::new());
        let (worker, calls) = start(options(), 0, false, Some(gate.clone()), false);
        worker.enqueue(record(b"one"));
        assert_eq!(next(&calls).writer_seq, 1);
        worker.enqueue(record(b"two"));
        worker.enqueue(record(b"three"));
        worker.enqueue(record(b"four"));
        assert_eq!(worker.statistics().snapshot().dropped_overflow, 1);
        gate.notify_one();
        worker.shutdown().unwrap();
        assert_eq!(next(&calls).writer_seq, 3);
        assert_eq!(next(&calls).writer_seq, 4);
        let stats = worker.statistics().snapshot();
        assert_eq!(stats.enqueued, 4);
        assert_eq!(stats.delivered, 3);
    }

    #[test]
    fn failed_records_are_counted_and_reported_at_shutdown() {
        for (permanent, attempts) in [(false, 3), (true, 1)] {
            let (worker, calls) = start(options(), 10, permanent, None, false);
            worker.enqueue(record(b"one"));
            let error = worker.shutdown().unwrap_err().to_string();
            assert!(
                error.contains(if permanent { "bad record" } else { "offline" }),
                "{error}"
            );
            assert!(worker.statistics().last_error().is_some());
            assert_eq!(calls.try_iter().count(), attempts);
            assert_eq!(worker.statistics().snapshot().failed, 1);
        }
    }

    #[test]
    fn invalid_json_metadata_is_reported_without_sending_a_request() {
        let (worker, calls) = start(options(), 0, false, None, false);
        worker.enqueue(Record {
            app: "test".into(),
            data: br#"{"level":"INFO","fields":{"message":"missing timestamp"}}"#.to_vec(),
        });
        let error = worker.shutdown().unwrap_err().to_string();
        assert!(
            error.contains("requires a string timestamp or ts"),
            "{error}"
        );
        assert!(calls.try_recv().is_err());
        assert_eq!(worker.statistics().snapshot().failed, 1);
        assert!(
            worker
                .statistics()
                .last_error()
                .unwrap()
                .contains("requires a string timestamp or ts")
        );
    }

    #[test]
    fn drain_timeout_cancels_inflight_and_pending_records() {
        let mut config = options();
        config.drain_timeout = Duration::from_millis(20);
        let (worker, calls) = start(config, 0, false, None, true);
        let statistics = worker.statistics();
        worker.enqueue(record(b"one"));
        next(&calls);
        worker.enqueue(record(b"two"));
        let started = Instant::now();
        assert_eq!(
            worker.shutdown().unwrap_err().kind(),
            io::ErrorKind::TimedOut
        );
        assert!(started.elapsed() < Duration::from_secs(1));
        worker
            .completed
            .lock()
            .unwrap()
            .recv_timeout(Duration::from_secs(1))
            .unwrap();
        assert_eq!(statistics.snapshot().dropped_shutdown, 2);
    }

    #[test]
    fn drop_cancels_without_draining_and_record_size_is_bounded() {
        let mut config = options();
        config.config.max_record_bytes = record(b"one").data.len();
        let (worker, calls) = start(config, 0, false, None, true);
        worker.enqueue(record(b"oversized"));
        assert_eq!(worker.statistics().snapshot().dropped_oversized, 1);
        worker.enqueue(record(b"one"));
        next(&calls);
        let state = worker.state.clone();
        // Take the completion channel so the cancellation can be observed after drop.
        let (_, empty) = mpsc::channel();
        let completed = std::mem::replace(&mut *worker.completed.lock().unwrap(), empty);
        drop(worker);
        completed.recv_timeout(Duration::from_secs(1)).unwrap();
        assert_eq!(state.statistics.snapshot().dropped_shutdown, 1);
    }
}
