use std::{
    future::Future,
    pin::Pin,
    task::{Context, Poll, ready},
    time::Instant,
};

use axum::http::{HeaderMap, Request, Response};
use http_body::{Body as HttpBody, Frame, SizeHint};
use tonic::{
    Code, Request as TonicRequest, Status, body::Body, metadata::AsciiMetadataValue,
    service::Interceptor,
};
use tower::{Layer, Service};

use crate::{Metrics, MetricsError};

const SOURCE_HEADER: &str = "x-rpc-source";

fn valid_source(source: &str) -> bool {
    !source.is_empty()
        && source
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'_' | b'-'))
}

/// A Tonic client interceptor that sets the RPC source for each call.
#[derive(Clone)]
pub struct RpcSourceInterceptor {
    source: AsciiMetadataValue,
}

/// Builds a client interceptor for unary and streaming calls.
pub fn with_source(source: &str) -> Result<RpcSourceInterceptor, MetricsError> {
    if !valid_source(source) {
        return Err(MetricsError::InvalidSource);
    }
    Ok(RpcSourceInterceptor {
        source: source.parse().map_err(|_| MetricsError::InvalidSource)?,
    })
}

impl Interceptor for RpcSourceInterceptor {
    fn call(&mut self, mut request: TonicRequest<()>) -> Result<TonicRequest<()>, Status> {
        request
            .metadata_mut()
            .insert(SOURCE_HEADER, self.source.clone());
        Ok(request)
    }
}

/// A Tower layer for a Tonic server that records unary and streaming RPC metrics.
#[derive(Clone)]
pub struct RpcMetricsLayer {
    metrics: Metrics,
}

impl Metrics {
    /// Returns a layer to install with `tonic::transport::Server::layer`.
    pub fn for_rpc(&self) -> RpcMetricsLayer {
        RpcMetricsLayer {
            metrics: self.clone(),
        }
    }
}

impl<S> Layer<S> for RpcMetricsLayer {
    type Service = RpcMetricsService<S>;

    fn layer(&self, inner: S) -> Self::Service {
        RpcMetricsService {
            inner,
            metrics: self.metrics.clone(),
        }
    }
}

/// The service produced by [`RpcMetricsLayer`].
#[derive(Clone)]
pub struct RpcMetricsService<S> {
    inner: S,
    metrics: Metrics,
}

impl<S, B> Service<Request<B>> for RpcMetricsService<S>
where
    S: Service<Request<B>, Response = Response<Body>>,
    S::Future: Send + 'static,
{
    type Response = Response<Body>;
    type Error = S::Error;
    type Future = Pin<Box<dyn Future<Output = Result<Self::Response, Self::Error>> + Send>>;

    fn poll_ready(&mut self, cx: &mut Context<'_>) -> Poll<Result<(), Self::Error>> {
        self.inner.poll_ready(cx)
    }

    fn call(&mut self, request: Request<B>) -> Self::Future {
        let mut observation = Observation {
            metrics: self.metrics.clone(),
            started: Instant::now(),
            method: request.uri().path().to_owned(),
            source: request
                .headers()
                .get(SOURCE_HEADER)
                .and_then(|value| value.to_str().ok())
                .filter(|source| valid_source(source))
                .unwrap_or("unknown")
                .to_owned(),
            finished: false,
        };
        let response = self.inner.call(request);
        Box::pin(async move {
            let mut response = match response.await {
                Ok(response) => response,
                Err(error) => {
                    observation.finish(Code::Unknown);
                    return Err(error);
                }
            };
            if let Some(code) = status(response.headers()) {
                observation.finish(code);
                return Ok(response);
            }
            if response.body().is_end_stream() {
                observation.finish(Code::Unknown);
                return Ok(response);
            }
            let inner = std::mem::take(response.body_mut());
            *response.body_mut() = Body::new(ObservedBody { inner, observation });
            Ok(response)
        })
    }
}

fn status(headers: &HeaderMap) -> Option<Code> {
    headers
        .get(Status::GRPC_STATUS)
        .map(|value| Code::from_bytes(value.as_bytes()))
}

struct Observation {
    metrics: Metrics,
    started: Instant,
    method: String,
    source: String,
    finished: bool,
}

impl Observation {
    fn finish(&mut self, code: Code) {
        if self.finished {
            return;
        }
        self.finished = true;
        let code = match code {
            Code::Ok => "ok",
            Code::Cancelled => "canceled",
            Code::Unknown => "unknown",
            Code::InvalidArgument => "invalid_argument",
            Code::DeadlineExceeded => "deadline_exceeded",
            Code::NotFound => "not_found",
            Code::AlreadyExists => "already_exists",
            Code::PermissionDenied => "permission_denied",
            Code::ResourceExhausted => "resource_exhausted",
            Code::FailedPrecondition => "failed_precondition",
            Code::Aborted => "aborted",
            Code::OutOfRange => "out_of_range",
            Code::Unimplemented => "unimplemented",
            Code::Internal => "internal",
            Code::Unavailable => "unavailable",
            Code::DataLoss => "data_loss",
            Code::Unauthenticated => "unauthenticated",
        };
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
        self.finish(Code::Cancelled);
    }
}

struct ObservedBody {
    inner: Body,
    observation: Observation,
}

impl HttpBody for ObservedBody {
    type Data = <Body as HttpBody>::Data;
    type Error = Status;

    fn poll_frame(
        mut self: Pin<&mut Self>,
        cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        let frame = ready!(Pin::new(&mut self.inner).poll_frame(cx));
        match &frame {
            Some(Ok(frame)) => {
                if let Some(trailers) = frame.trailers_ref() {
                    self.observation
                        .finish(status(trailers).unwrap_or(Code::Unknown));
                } else if self.inner.is_end_stream() {
                    self.observation.finish(Code::Unknown);
                }
            }
            Some(Err(error)) => self.observation.finish(error.code()),
            None => self.observation.finish(Code::Unknown),
        }
        Poll::Ready(frame)
    }

    fn is_end_stream(&self) -> bool {
        self.inner.is_end_stream()
    }

    fn size_hint(&self) -> SizeHint {
        self.inner.size_hint()
    }
}
