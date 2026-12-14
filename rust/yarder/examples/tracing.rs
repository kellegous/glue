use clap::Parser;
use tracing_subscriber::prelude::*;

#[derive(Parser)]
struct Args {
    #[command(flatten)]
    logging: yarder::Args,
}

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let mut args = Args::parse();
    if let Some(config) = &mut args.logging.log_sink
        && config.config.app.is_empty()
    {
        config.config.app = "tracing-example".into();
    }
    let (writer, shutdown) = yarder::connect(args.logging.log_sink.as_ref())?;
    let remote = writer.map(|writer| tracing_subscriber::fmt::layer().json().with_writer(writer));
    tracing_subscriber::registry()
        .with(tracing_subscriber::filter::LevelFilter::INFO)
        .with(tracing_subscriber::fmt::layer().json())
        .with(remote)
        .try_init()?;
    {
        let span = tracing::info_span!("request", request_id = 42);
        let _entered = span.enter();
        tracing::info!(answer = 7, "hello from Rust");
    }
    if let Some(shutdown) = shutdown {
        let statistics = shutdown.statistics();
        let result = shutdown.shutdown();
        eprintln!("Yarder: {:?}", statistics.snapshot());
        result?;
    }
    Ok(())
}
