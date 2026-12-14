use std::{io, sync::Arc};
use tracing_subscriber::fmt::MakeWriter;

use crate::{Config, Delivery, Record, Shutdown, SinkConfig, delivery::Shared};

/// Create a writer only when remote logging is configured.
///
/// The delivery factory receives the parsed endpoint and transport options. It
/// is never called for `None`, so the default path creates no delivery resources.
/// Map the optional writer into an optional JSON formatting layer; retain the
/// service's normal console layer regardless of this option.
pub fn optional_writer<D: Delivery, E>(
    config: Option<&SinkConfig>,
    delivery: impl FnOnce(&SinkConfig) -> Result<D, E>,
) -> Result<(Option<Writer>, Option<Shutdown>), E> {
    match config {
        Some(config) => {
            let delivery = delivery(config)?;
            let (writer, shutdown) = writer(config.config.clone(), delivery);
            Ok((Some(writer), Some(shutdown)))
        }
        None => Ok((None, None)),
    }
}

/// Create a tracing writer and its explicit shutdown handle.
pub fn writer(config: Config, delivery: impl Delivery) -> (Writer, Shutdown) {
    let statistics = delivery.statistics();
    let shared = Arc::new(Shared {
        delivery: std::sync::Mutex::new(Some(Box::new(delivery))),
        statistics,
    });
    (
        Writer {
            config: Arc::new(config),
            shared: shared.clone(),
        },
        Shutdown { shared },
    )
}

/// A cloneable [`MakeWriter`] for a `tracing_subscriber::fmt::Layer`.
/// Configure that layer with `.json()` for Yarder records.
#[derive(Clone)]
pub struct Writer {
    config: Arc<Config>,
    shared: Arc<Shared>,
}

impl Writer {
    pub fn statistics(&self) -> crate::Statistics {
        self.shared.statistics.clone()
    }
}

impl<'a> MakeWriter<'a> for Writer {
    type Writer = EventWriter;

    fn make_writer(&'a self) -> Self::Writer {
        EventWriter {
            writer: self.clone(),
            data: Vec::new(),
            oversized: false,
        }
    }
}

/// Buffers one formatting operation and enqueues it on drop. Multiple writes
/// and flushes stay together as one record; an empty buffer is ignored.
pub struct EventWriter {
    writer: Writer,
    data: Vec<u8>,
    oversized: bool,
}

impl io::Write for EventWriter {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        if !self.oversized {
            if buf.len()
                > self
                    .writer
                    .config
                    .max_record_bytes
                    .saturating_sub(self.data.len())
            {
                self.data = Vec::new();
                self.oversized = true;
            } else {
                self.data.extend_from_slice(buf);
            }
        }
        Ok(buf.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl Drop for EventWriter {
    fn drop(&mut self) {
        if self.oversized {
            self.writer
                .shared
                .statistics
                .0
                .dropped_oversized
                .fetch_add(1, std::sync::atomic::Ordering::Relaxed);
            return;
        }
        if !self.data.is_empty() {
            self.writer.shared.enqueue(Record {
                app: self.writer.config.app.clone(),
                data: std::mem::take(&mut self.data),
            });
        }
    }
}
