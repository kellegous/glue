use std::time::Instant;

use axum::http::HeaderMap;
use connectrpc::{Interceptor, unary_interceptor};

use crate::Metrics;

impl Metrics {
    /// Returns a unary interceptor to install with `ConnectRpcService::with_interceptor`.
    pub fn for_rpc(&self) -> impl Interceptor + use<> {
        let metrics = self.clone();
        unary_interceptor(move |request, next| {
            let method = request.ctx.spec().map_or("unknown", |spec| spec.procedure);
            let mut observation = Observation {
                metrics: metrics.clone(),
                started: Instant::now(),
                method,
                source: source(request.ctx.headers()).to_owned(),
                code: "canceled",
            };
            Box::pin(async move {
                let result = next.run(request).await;
                observation.code = result.as_ref().err().map_or("ok", |err| err.code.as_str());
                drop(observation);
                result
            })
        })
    }
}

fn source(headers: &HeaderMap) -> &str {
    headers
        .get("x-rpc-source")
        .and_then(|value| value.to_str().ok())
        .filter(|source| {
            !source.is_empty()
                && source
                    .bytes()
                    .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
        })
        .unwrap_or("unknown")
}

struct Observation {
    metrics: Metrics,
    started: Instant,
    method: &'static str,
    source: String,
    code: &'static str,
}

impl Drop for Observation {
    fn drop(&mut self) {
        self.metrics
            .rpc_counts
            .with_label_values(&[self.method, self.code, &self.source])
            .inc();
        self.metrics
            .rpc_durations
            .with_label_values(&[self.method, &self.source])
            .observe(self.started.elapsed().as_secs_f64());
    }
}
