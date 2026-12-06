#![cfg(feature = "tonic")]

use std::{
    convert::Infallible,
    future::poll_fn,
    pin::Pin,
    task::{Context, Poll},
};

use axum::http::{HeaderMap, Request, Response};
use http_body::{Body as HttpBody, Frame};
use metrics::{Metrics, with_source};
use tonic::{Request as TonicRequest, Status, body::Body, service::Interceptor};
use tower::{Layer, ServiceExt, service_fn};

struct Frames(std::vec::IntoIter<Frame<axum::body::Bytes>>);

impl HttpBody for Frames {
    type Data = axum::body::Bytes;
    type Error = Infallible;

    fn poll_frame(
        mut self: Pin<&mut Self>,
        _: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        Poll::Ready(self.0.next().map(Ok))
    }
}

#[tokio::test]
async fn records_stream_status_once_when_trailers_arrive() {
    let metrics = Metrics::new().unwrap();
    let service = metrics.for_rpc().layer(service_fn(|_: Request<()>| async {
        let mut trailers = HeaderMap::new();
        trailers.insert(Status::GRPC_STATUS, "7".parse().unwrap());
        let frames = vec![Frame::data("message".into()), Frame::trailers(trailers)];
        Ok::<_, Infallible>(Response::new(Body::new(Frames(frames.into_iter()))))
    }));
    let mut body = service
        .oneshot(
            Request::builder()
                .uri("/test.Echo/Stream")
                .header("x-rpc-source", "worker")
                .body(())
                .unwrap(),
        )
        .await
        .unwrap()
        .into_body();
    assert!(metrics.registry().gather().is_empty());

    let frame = poll_fn(|cx| Pin::new(&mut body).poll_frame(cx))
        .await
        .unwrap()
        .unwrap();
    assert_eq!(frame.data_ref().unwrap().as_ref(), b"message");
    assert!(metrics.registry().gather().is_empty());

    let frame = poll_fn(|cx| Pin::new(&mut body).poll_frame(cx))
        .await
        .unwrap()
        .unwrap();
    assert!(frame.is_trailers());
    drop(body);

    let samples = metrics.registry().gather();
    let counter = samples
        .iter()
        .find(|sample| sample.name() == "rpc_requests_total")
        .unwrap();
    assert_eq!(counter.get_metric().len(), 1);
    let metric = &counter.get_metric()[0];
    assert_eq!(metric.get_counter().get_value(), 1.0);
    for (name, value) in [
        ("code", "permission_denied"),
        ("method", "/test.Echo/Stream"),
        ("source", "worker"),
    ] {
        assert!(
            metric
                .get_label()
                .iter()
                .any(|label| label.name() == name && label.value() == value)
        );
    }
    let histogram = samples
        .iter()
        .find(|sample| sample.name() == "rpc_request_duration_seconds")
        .unwrap();
    assert_eq!(
        histogram.get_metric()[0].get_histogram().get_sample_count(),
        1
    );
}

#[test]
fn client_interceptor_sets_valid_source() {
    let request = with_source("worker_1")
        .unwrap()
        .call(TonicRequest::new(()))
        .unwrap();
    assert_eq!(request.metadata().get("x-rpc-source").unwrap(), "worker_1");
    assert!(with_source("invalid source").is_err());
}
