use crate::Statistics;
use std::{io, sync::Mutex};

/// One complete formatted event, before transport-specific writer identity and
/// sequence numbers are assigned.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Record {
    pub app: String,
    pub data: Vec<u8>,
}

/// Delivery boundary used by the tracing adapter.
///
/// Implementations must enqueue quickly without waiting for network I/O. They
/// own queue limits, overflow policy, transport identity, retries, and failure
/// reporting. Report failures outside this sink to avoid recursive logging.
pub trait Delivery: Send + 'static {
    fn enqueue(&self, record: Record);

    /// Drain accepted records and release delivery resources. Implementations
    /// must bound the time spent here and report drain failures to the caller.
    fn shutdown(&self) -> io::Result<()>;

    /// Shared diagnostics for the writer and delivery implementation.
    fn statistics(&self) -> Statistics {
        Statistics::default()
    }
}

pub(crate) struct Shared {
    pub(crate) delivery: Mutex<Option<Box<dyn Delivery>>>,
    pub(crate) statistics: Statistics,
}

impl Shared {
    pub(crate) fn enqueue(&self, record: Record) {
        // Serialize enqueue with closing admission, so shutdown cannot overtake
        // an accepted event. No network operation may occur under this lock.
        let delivery = self.delivery.lock().unwrap_or_else(|err| err.into_inner());
        if let Some(delivery) = delivery.as_ref() {
            delivery.enqueue(record);
        } else {
            self.statistics
                .0
                .dropped_shutdown
                .fetch_add(1, std::sync::atomic::Ordering::Relaxed);
        }
    }
}

/// Explicit lifecycle handle for a sink. Keep it until service shutdown.
#[must_use = "keep this handle and call shutdown after logging has stopped"]
pub struct Shutdown {
    pub(crate) shared: std::sync::Arc<Shared>,
}

impl Shutdown {
    pub fn statistics(&self) -> Statistics {
        self.shared.statistics.clone()
    }

    /// Drain without blocking the async executor. The built-in worker also
    /// supports synchronous shutdown independently of the service's runtime.
    pub async fn shutdown_async(self) -> io::Result<()> {
        tokio::task::spawn_blocking(move || self.shutdown())
            .await
            .map_err(io::Error::other)?
    }

    /// Stop accepting records, then ask delivery to drain. Records formatted
    /// after admission closes are discarded, including outstanding writers.
    ///
    /// This is synchronous; async services should run it on a blocking thread
    /// if their delivery implementation waits for outstanding work.
    pub fn shutdown(self) -> io::Result<()> {
        let delivery = self
            .shared
            .delivery
            .lock()
            .unwrap_or_else(|err| err.into_inner())
            .take();
        match delivery {
            Some(delivery) => delivery.shutdown(),
            None => Ok(()),
        }
    }
}
