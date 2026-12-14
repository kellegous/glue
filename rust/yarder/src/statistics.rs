use std::sync::{
    Arc,
    atomic::{AtomicU64, Ordering},
};

/// Counters remain available after a sink has shut down. Reading a snapshot
/// does not emit log events and can be used by a service's metrics endpoint.
#[derive(Clone, Default)]
pub struct Statistics(pub(crate) Arc<Counters>);

#[derive(Default)]
pub(crate) struct Counters {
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
    /// Records discarded after a terminal RPC error or exhausted retries.
    pub failed: u64,
    pub dropped_overflow: u64,
    pub dropped_oversized: u64,
    pub dropped_shutdown: u64,
}

impl Statistics {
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
