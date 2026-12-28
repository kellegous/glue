//! Run from the workspace with `cargo run -p logging --example sinks --features clap`.
//! Pass `-- --log.to 'stderr?level=debug&format=text' --log.to 'stdout?level=warn&format=json'`
//! to send independently filtered output to stderr and stdout.

use clap::Parser;
use tracing_subscriber::prelude::*;

#[derive(Parser)]
struct Args {
    #[command(flatten)]
    logging: logging::Args,
}

fn main() -> Result<(), logging::BoxError> {
    let args = Args::parse();
    let registry = logging::SinkRegistry::new();
    let (layers, shutdown) = registry.build(&args.logging.sinks)?;

    tracing::subscriber::with_default(tracing_subscriber::registry().with(layers), || {
        tracing::debug!(seq = 1, delay_ms = 1000, "debug message");
        tracing::info!(seq = 2, user = "alice", "info message");
        tracing::warn!(seq = 3, retries = 2, "warn message");
        let error = std::io::Error::other("something went wrong");
        tracing::error!(seq = 4, err = %error, "error message");
    });

    shutdown.shutdown()?;
    Ok(())
}
