//! Prometheus request metrics for Axum, Tonic, and ConnectRPC.
//!
//! Assemble the router before installing instrumentation.
//!
//! ```
//! use axum::{Router, routing::get};
//! use metrics::{HttpOptions, Metrics};
//!
//! # fn main() -> Result<(), metrics::MetricsError> {
//! let metrics = Metrics::new()?;
//! let app = Router::<()>::new().route("/health", get(|| async { "ok" }));
//! let app = metrics.for_http(app, HttpOptions::default())?;
//! # Ok(())
//! # }
//! ```
//!
//! The default scrape path is `/metrics`. Use [`Metrics::registry`] to register
//! custom collectors for that endpoint. With Tonic, pass
//! `metrics.for_rpc()` to `tonic::transport::Server::layer` and use
//! `metrics::with_source` to build an interceptor for generated clients. With the
//! `connectrpc` feature, install `metrics.for_connectrpc()` with
//! `ConnectRpcService::with_interceptor` to record unary RPC metrics.

#[cfg(feature = "connectrpc")]
mod connect;
mod http;
#[cfg(feature = "tonic")]
mod rpc;
#[cfg(any(feature = "tonic", feature = "connectrpc"))]
mod rpc_metrics;

pub use http::HttpOptions;
pub use prometheus;
#[cfg(feature = "tonic")]
pub use rpc::{RpcMetricsLayer, RpcMetricsService, RpcSourceInterceptor, with_source};

use prometheus::{HistogramOpts, HistogramVec, IntCounterVec, Opts, Registry};

/// An error while creating collectors or configuring instrumentation.
#[derive(Debug)]
#[non_exhaustive]
pub enum MetricsError {
    Prometheus(prometheus::Error),
    InvalidPath,
    #[cfg(feature = "tonic")]
    InvalidSource,
}

impl std::fmt::Display for MetricsError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Prometheus(err) => err.fmt(f),
            Self::InvalidPath => f.write_str("metrics path must be an absolute URL path"),
            #[cfg(feature = "tonic")]
            Self::InvalidSource => f.write_str(
                "RPC source must contain only ASCII letters, digits, underscores, or hyphens",
            ),
        }
    }
}

impl std::error::Error for MetricsError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Prometheus(err) => Some(err),
            _ => None,
        }
    }
}

impl From<prometheus::Error> for MetricsError {
    fn from(err: prometheus::Error) -> Self {
        Self::Prometheus(err)
    }
}

/// A registry shared by the HTTP and RPC adapters made from this instance.
#[derive(Clone)]
pub struct Metrics {
    registry: Registry,
    http_counts: IntCounterVec,
    http_durations: HistogramVec,
    #[cfg(any(feature = "tonic", feature = "connectrpc"))]
    rpc_counts: IntCounterVec,
    #[cfg(any(feature = "tonic", feature = "connectrpc"))]
    rpc_durations: HistogramVec,
}

impl Metrics {
    /// Creates a registry with the standard request collectors.
    pub fn new() -> Result<Self, MetricsError> {
        let registry = Registry::new();
        let http_counts = IntCounterVec::new(
            Opts::new("http_requests_total", "Total number of HTTP requests."),
            &["code", "method"],
        )?;
        let http_durations = HistogramVec::new(
            HistogramOpts::new(
                "http_request_duration_seconds",
                "Duration of HTTP requests.",
            ),
            &["code", "method"],
        )?;
        registry.register(Box::new(http_counts.clone()))?;
        registry.register(Box::new(http_durations.clone()))?;

        #[cfg(any(feature = "tonic", feature = "connectrpc"))]
        let (rpc_counts, rpc_durations) = {
            let counts = IntCounterVec::new(
                Opts::new("rpc_requests_total", "Total number of RPC requests"),
                &["method", "code", "source"],
            )?;
            let durations = HistogramVec::new(
                HistogramOpts::new(
                    "rpc_request_duration_seconds",
                    "RPC request duration in seconds",
                ),
                &["method", "source"],
            )?;
            registry.register(Box::new(counts.clone()))?;
            registry.register(Box::new(durations.clone()))?;
            (counts, durations)
        };

        Ok(Self {
            registry,
            http_counts,
            http_durations,
            #[cfg(any(feature = "tonic", feature = "connectrpc"))]
            rpc_counts,
            #[cfg(any(feature = "tonic", feature = "connectrpc"))]
            rpc_durations,
        })
    }

    /// Returns the registry used by the scrape endpoint for custom collectors.
    pub fn registry(&self) -> &Registry {
        &self.registry
    }
}
