use std::time::Duration;
use yarder::SinkConfig;

#[test]
fn parses_schemes_paths_defaults_and_app_fallback() {
    for (scheme, http) in [("yarder+http", "http"), ("yarder+https", "https")] {
        let config = SinkConfig::parse_with_app(
            &format!("{scheme}://example.com:8080/logs?app="),
            "service",
        )
        .unwrap();
        assert_eq!(
            config.endpoint().as_str(),
            format!("{http}://example.com:8080/logs")
        );
        assert_eq!(config.config.app, "service");
        assert_eq!(config.queue_size, 100);
        assert_eq!(config.retry_limit, 5);
        assert_eq!(config.drain_timeout, Duration::from_secs(60));
        assert_eq!(config.request_timeout, Duration::from_secs(30));
        assert_eq!(config.base_retry_delay, Duration::from_millis(100));
        assert_eq!(config.max_retry_delay, Duration::from_secs(10));
    }
}

#[test]
fn parses_all_go_options_and_decodes_query_values() {
    let config = SinkConfig::parse_with_app(
        "yarder+https://example.com/logs?app=my%20service&queue-size=2&drain-timeout=1m30s&retry-limit=7&base-retry-delay=4ms&max-retry-delay=5s&request-timeout=6s",
        "fallback",
    ).unwrap();
    assert_eq!(config.config.app, "my service");
    assert_eq!(config.queue_size, 2);
    assert_eq!(config.retry_limit, 7);
    assert_eq!(config.drain_timeout, Duration::from_secs(90));
    assert_eq!(config.base_retry_delay, Duration::from_millis(4));
    assert_eq!(config.max_retry_delay, Duration::from_secs(5));
    assert_eq!(config.request_timeout, Duration::from_secs(6));
    assert_eq!(config.endpoint().as_str(), "https://example.com/logs");
}

#[test]
fn rejects_invalid_urls_and_options() {
    for input in [
        "",
        "https://example.com",
        "yarder+ftp://example.com",
        "yarder+http://",
        "yarder+http:///logs",
        "yarder+https://?app=test",
        "yarder+http://example.com:99999",
        "yarder+https://user:password@example.com",
        "yarder+http://example.com#fragment",
        "yarder+http://example.com?queue-size=0",
        "yarder+http://example.com?max-record-bytes=0",
        "yarder+http://example.com?queue-size=-1",
        "yarder+http://example.com?retry-limit=0",
        "yarder+http://example.com?retry-limit=4294967296",
        "yarder+http://example.com?request-timeout=0s",
        "yarder+http://example.com?drain-timeout=-1s",
        "yarder+http://example.com?base-retry-delay=forever",
        "yarder+http://example.com?base-retry-delay=11s",
        "yarder+http://example.com?queue-size=2&queue-size=3",
        "yarder+http://example.com?typo=1",
    ] {
        assert!(input.parse::<SinkConfig>().is_err(), "accepted {input}");
    }
}

#[cfg(feature = "clap")]
mod cli {
    use clap::Parser;

    #[derive(Parser)]
    struct Args {
        #[command(flatten)]
        logging: yarder::Args,
    }

    #[test]
    fn flag_is_optional_and_validated() {
        assert!(
            Args::try_parse_from(["service"])
                .unwrap()
                .logging
                .log_sink
                .is_none()
        );
        let args = Args::try_parse_from([
            "service",
            "--log-sink",
            "yarder+https://example.com?app=service",
        ])
        .unwrap();
        assert_eq!(args.logging.log_sink.unwrap().config.app, "service");
        assert!(Args::try_parse_from(["service", "--log-sink", "invalid"]).is_err());
        assert!(Args::try_parse_from(["service", "--log-sink"]).is_err());
    }
}
