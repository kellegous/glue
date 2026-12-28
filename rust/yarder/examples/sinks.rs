use clap::Parser;
use tracing_subscriber::prelude::*;

#[derive(Parser)]
struct Args {
    #[command(flatten)]
    logging: logging::Args,
}

fn main() -> Result<(), logging::BoxError> {
    let args = Args::parse();
    let mut registry = logging::SinkRegistry::new();
    yarder::register(&mut registry, "tracing-example");
    let (layers, shutdown) = registry.build(&args.logging.sinks)?;
    if let Err(error) = tracing_subscriber::registry().with(layers).try_init() {
        shutdown.shutdown()?;
        return Err(error.into());
    }

    tracing::debug!("debug message");
    tracing::info!(answer = 42, "hello from Rust");
    shutdown.shutdown()?;
    Ok(())
}
