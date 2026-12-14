use crate::SinkConfig;

/// Optional CLI integration. Flatten this into the service's Clap parser.
///
/// ```
/// use clap::Parser;
/// #[derive(Parser)]
/// struct Args {
///     #[command(flatten)]
///     logging: yarder::Args,
/// }
/// let args = Args::parse_from(["service"]);
/// assert!(args.logging.log_sink.is_none());
/// ```
#[derive(clap::Args, Clone, Debug, Default)]
#[group(id = "yarder_logging")]
pub struct Args {
    /// Add a Yarder logging sink, e.g. yarder+https://logs.example.com?app=my-service.
    #[arg(long, value_name = "URL")]
    pub log_sink: Option<SinkConfig>,
}
