use std::{sync::Arc, time::Instant};

use axum::{
    Router,
    extract::{Request, State},
    http::{StatusCode, header, uri::PathAndQuery},
    middleware::{self, Next},
    response::{IntoResponse, Response},
};
use prometheus::{Encoder, TextEncoder};
use subtle::ConstantTimeEq;

use crate::{Metrics, MetricsError};

/// Configures the scrape endpoint installed by [`Metrics::for_http`].
#[derive(Clone)]
pub struct HttpOptions {
    path: String,
    auth_token: String,
}

impl Default for HttpOptions {
    fn default() -> Self {
        Self {
            path: "/metrics".into(),
            auth_token: String::new(),
        }
    }
}

impl HttpOptions {
    /// Sets the exact URL path used for scrapes.
    pub fn with_path(mut self, path: impl Into<String>) -> Self {
        self.path = path.into();
        self
    }

    /// Requires this bearer token for scrapes. An empty token disables authentication.
    pub fn with_auth_token(mut self, token: impl Into<String>) -> Self {
        self.auth_token = token.into();
        self
    }
}

impl Metrics {
    /// Instruments an assembled Axum router and serves metrics at the configured path.
    pub fn for_http<S>(
        &self,
        router: Router<S>,
        options: HttpOptions,
    ) -> Result<Router<S>, MetricsError>
    where
        S: Clone + Send + Sync + 'static,
    {
        let path = options
            .path
            .parse::<PathAndQuery>()
            .map_err(|_| MetricsError::InvalidPath)?;
        if !options.path.starts_with('/') || path.path() != options.path {
            return Err(MetricsError::InvalidPath);
        }

        Ok(router.layer(middleware::from_fn_with_state(
            (self.clone(), Arc::new(options)),
            instrument,
        )))
    }
}

async fn instrument(
    State((metrics, options)): State<(Metrics, Arc<HttpOptions>)>,
    request: Request,
    next: Next,
) -> Response {
    let start = Instant::now();
    let method = match request.method().as_str() {
        "GET" | "get" => "get",
        "PUT" | "put" => "put",
        "HEAD" | "head" => "head",
        "POST" | "post" => "post",
        "DELETE" | "delete" => "delete",
        "CONNECT" | "connect" => "connect",
        "OPTIONS" | "options" => "options",
        "NOTIFY" | "notify" => "notify",
        "TRACE" | "trace" => "trace",
        "PATCH" | "patch" => "patch",
        _ => "unknown",
    };
    let response = if request.uri().path() == options.path {
        let authorized = options.auth_token.is_empty()
            || request
                .headers()
                .get(header::AUTHORIZATION)
                .is_some_and(|value| {
                    value
                        .as_bytes()
                        .strip_prefix(b"Bearer ")
                        .is_some_and(|token| bool::from(token.ct_eq(options.auth_token.as_bytes())))
                });
        if authorized {
            scrape(&metrics)
        } else {
            (StatusCode::FORBIDDEN, "Forbidden").into_response()
        }
    } else {
        next.run(request).await
    };

    let status = response.status();
    let labels = [status.as_str(), method];
    metrics.http_counts.with_label_values(&labels).inc();
    metrics
        .http_durations
        .with_label_values(&labels)
        .observe(start.elapsed().as_secs_f64());
    response
}

fn scrape(metrics: &Metrics) -> Response {
    let encoder = TextEncoder::new();
    let mut body = Vec::new();
    match encoder.encode(&metrics.registry().gather(), &mut body) {
        Ok(()) => ([(header::CONTENT_TYPE, encoder.format_type())], body).into_response(),
        Err(_) => StatusCode::INTERNAL_SERVER_ERROR.into_response(),
    }
}
