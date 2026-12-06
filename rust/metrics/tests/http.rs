use axum::{
    Router,
    body::{Body, to_bytes},
    http::{Request, StatusCode, header},
    routing::get,
};
use metrics::{HttpOptions, Metrics, MetricsError, prometheus::IntCounter};
use tower::ServiceExt;

#[tokio::test]
async fn scrapes_standard_and_custom_metrics_with_bearer_auth() {
    let metrics = Metrics::new().unwrap();
    let custom = IntCounter::new("custom_total", "Custom events").unwrap();
    metrics
        .registry()
        .register(Box::new(custom.clone()))
        .unwrap();
    custom.inc();

    let app = metrics
        .for_http(
            Router::new().route("/health", get(|| async { StatusCode::NO_CONTENT })),
            HttpOptions::default()
                .with_path("/internal/metrics")
                .with_auth_token("secret"),
        )
        .unwrap();

    for (path, status) in [
        ("/health", StatusCode::NO_CONTENT),
        ("/missing", StatusCode::NOT_FOUND),
        ("/metrics", StatusCode::NOT_FOUND),
        ("/internal/metrics?secret", StatusCode::FORBIDDEN),
    ] {
        let response = app
            .clone()
            .oneshot(Request::builder().uri(path).body(Body::empty()).unwrap())
            .await
            .unwrap();
        assert_eq!(response.status(), status);
    }

    let response = app
        .oneshot(
            Request::builder()
                .uri("/internal/metrics")
                .header(header::AUTHORIZATION, "Bearer secret")
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(response.status(), StatusCode::OK);
    assert!(
        response.headers()[header::CONTENT_TYPE]
            .to_str()
            .unwrap()
            .starts_with("text/plain")
    );
    let text = to_bytes(response.into_body(), usize::MAX).await.unwrap();
    let text = std::str::from_utf8(&text).unwrap();
    for sample in [
        "custom_total 1",
        "http_requests_total{code=\"204\",method=\"get\"} 1",
        "http_requests_total{code=\"403\",method=\"get\"} 1",
        "http_requests_total{code=\"404\",method=\"get\"} 2",
        "http_request_duration_seconds_count{code=\"204\",method=\"get\"} 1",
    ] {
        assert!(
            text.lines().any(|line| line == sample),
            "{sample} missing from scrape"
        );
    }
}

#[tokio::test]
async fn default_scrape_path_works_on_empty_router() {
    let app = Metrics::new()
        .unwrap()
        .for_http(Router::new(), HttpOptions::default())
        .unwrap();
    let response = app
        .oneshot(
            Request::builder()
                .uri("/metrics")
                .body(Body::empty())
                .unwrap(),
        )
        .await
        .unwrap();
    assert_eq!(response.status(), StatusCode::OK);
}

#[test]
fn rejects_non_path_configuration() {
    let metrics = Metrics::new().unwrap();
    for path in ["", "metrics", "/metrics?query", "/metrics#fragment"] {
        assert!(matches!(
            metrics.for_http(Router::<()>::new(), HttpOptions::default().with_path(path)),
            Err(MetricsError::InvalidPath)
        ));
    }
}
