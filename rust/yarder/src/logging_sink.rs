use logging::{BoxError, Sink, SinkRegistry, SinkSpec};
use tracing_subscriber::{Layer, filter::LevelFilter};

use crate::{SinkConfig, Worker, writer};

/// Register the `yarder?url=https://...` sink with a fallback application name.
pub fn register(registry: &mut SinkRegistry, app: impl Into<String>) {
    let app = app.into();
    registry.register("yarder", move |spec| {
        let (config, level) = parse_spec(spec, &app)?;
        let delivery = Worker::new(&config)?;
        let (writer, shutdown) = writer(config.config, delivery);
        let layer = tracing_subscriber::fmt::layer()
            .json()
            .with_ansi(false)
            .with_writer(writer)
            .with_filter(level);
        Ok(Sink::new(layer).with_shutdown(move || Ok(shutdown.shutdown()?)))
    });
}

fn parse_spec(spec: &SinkSpec, app: &str) -> Result<(SinkConfig, LevelFilter), BoxError> {
    let mut options = spec.options().clone();
    let endpoint = options
        .remove("url")
        .ok_or("Yarder sink requires a url parameter")?;
    if endpoint.contains(['?', '#']) {
        return Err("Yarder endpoint must not contain a query or fragment".into());
    }
    let level = match options.remove("level").as_deref() {
        None | Some("") => LevelFilter::INFO,
        Some(value) => value.parse()?,
    };
    let query = url::form_urlencoded::Serializer::new(String::new())
        .extend_pairs(options)
        .finish();
    let config = SinkConfig::parse_with_app(&format!("yarder+{endpoint}?{query}"), app)?;
    Ok((config, level))
}
