use std::time::Instant;

use axum::http::HeaderMap;

use crate::Metrics;

pub(crate) const SOURCE_HEADER: &str = "x-rpc-source";

pub(crate) fn valid_source(source: &str) -> bool {
    !source.is_empty()
        && source
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
}

pub(crate) struct Observation {
    metrics: Metrics,
    started: Instant,
    method: String,
    source: String,
    finished: bool,
}

impl Observation {
    pub(crate) fn new(metrics: Metrics, method: &str, headers: &HeaderMap) -> Self {
        Self {
            metrics,
            started: Instant::now(),
            method: method.to_owned(),
            source: headers
                .get(SOURCE_HEADER)
                .and_then(|value| value.to_str().ok())
                .filter(|source| valid_source(source))
                .unwrap_or("unknown")
                .to_owned(),
            finished: false,
        }
    }

    pub(crate) fn finish(&mut self, code: &str) {
        if self.finished {
            return;
        }
        self.finished = true;
        self.metrics
            .rpc_counts
            .with_label_values(&[&self.method, code, &self.source])
            .inc();
        self.metrics
            .rpc_durations
            .with_label_values(&[&self.method, &self.source])
            .observe(self.started.elapsed().as_secs_f64());
    }
}

impl Drop for Observation {
    fn drop(&mut self) {
        self.finish("canceled");
    }
}
