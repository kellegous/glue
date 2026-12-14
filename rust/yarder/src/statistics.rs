use std::sync::{
    Arc, Mutex,
    atomic::{AtomicU64, Ordering},
};

/// Counters remain available after a sink has shut down. Reading a snapshot
/// does not emit log events and can be used by a service's metrics endpoint.
#[derive(Clone, Default)]
pub struct Statistics(pub(crate) Arc<Counters>);

#[derive(Default)]
pub(crate) struct Counters {
    pub last_error: Mutex<Option<String>>,
    pub enqueued: AtomicU64,
    pub delivered: AtomicU64,
    pub failed: AtomicU64,
    pub dropped_overflow: AtomicU64,
    pub dropped_oversized: AtomicU64,
    pub dropped_shutdown: AtomicU64,
}

/// Cumulative record counts. Concurrent updates may occur during a snapshot.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Snapshot {
    pub enqueued: u64,
    pub delivered: u64,
    /// Records discarded for invalid JSON metadata, a terminal RPC error, or
    /// exhausted retries.
    pub failed: u64,
    pub dropped_overflow: u64,
    pub dropped_oversized: u64,
    pub dropped_shutdown: u64,
}

impl Statistics {
    /// Most recent formatting or RPC error, including its source chain. Retained
    /// after shutdown and after a subsequent successful retry; reading it never
    /// emits a log event through the sink.
    pub fn last_error(&self) -> Option<String> {
        self.0
            .last_error
            .lock()
            .unwrap_or_else(|err| err.into_inner())
            .clone()
    }

    pub(crate) fn record_error(&self, error: &dyn std::error::Error) {
        let mut message = error.to_string();
        let mut source = error.source();
        while let Some(error) = source {
            message.push_str(": ");
            message.push_str(&error.to_string());
            source = error.source();
        }
        *self
            .0
            .last_error
            .lock()
            .unwrap_or_else(|err| err.into_inner()) = Some(message);
    }

    pub fn snapshot(&self) -> Snapshot {
        let c = &self.0;
        Snapshot {
            enqueued: c.enqueued.load(Ordering::Relaxed),
            delivered: c.delivered.load(Ordering::Relaxed),
            failed: c.failed.load(Ordering::Relaxed),
            dropped_overflow: c.dropped_overflow.load(Ordering::Relaxed),
            dropped_oversized: c.dropped_oversized.load(Ordering::Relaxed),
            dropped_shutdown: c.dropped_shutdown.load(Ordering::Relaxed),
        }
    }
}
