//! Composable logging output for Yarder.
//!
//! This crate provides configuration, a tracing writer, and bounded background
//! delivery to the existing Yarder RPC. Use [`connect`] for optional remote
//! output, or [`writer`] with a custom [`Delivery`] implementation.
//! Services own subscriber installation and can keep their existing console
//! layer alongside a JSON layer using [`Writer`].
//!
//! ```no_run
//! use tracing_subscriber::prelude::*;
//! use yarder::SinkConfig;
//!
//! fn configure(config: Option<&SinkConfig>) -> std::io::Result<Option<yarder::Shutdown>> {
//!     let (writer, shutdown) = yarder::connect(config)?;
//!     let remote = writer.map(|writer| tracing_subscriber::fmt::layer().json().with_writer(writer));
//!     tracing_subscriber::registry()
//!         .with(tracing_subscriber::fmt::layer())
//!         .with(remote)
//!         .init();
//!     Ok(shutdown)
//! }
//! ```
//!
//! Call [`Shutdown::shutdown`] or [`Shutdown::shutdown_async`] after the service
//! stops producing events. Dropping the shutdown handle does not drain it. No
//! global subscriber is installed by this crate. [`connect`] starts a worker
//! only when a sink is configured; it makes no network connection until an event
//! is queued. Delivery is best effort: overflow and outages can lose records,
//! and retries can duplicate records at the server.
//!
//! Parse optional remote output with [`SinkConfig`], which accepts URLs such as
//! `yarder+https://logs.example.com?app=my-service`. [`optional_writer`] invokes
//! a delivery factory only when a configuration is supplied. With the optional
//! `clap` feature, flatten `yarder::Args` into a service's parser to add
//! `--log-sink URL`. The flag is absent by default, preserving local logging.

#[cfg(feature = "clap")]
mod args;
mod client;
mod config;
mod delivery;
mod logging_sink;
mod record;
mod statistics;
mod worker;
mod writer;

#[cfg(feature = "clap")]
pub use args::Args;
pub use client::Client;
pub use config::{Config, ConfigError, SinkConfig};
pub use connectrpc::{ConnectError, ErrorCode, rustls};
pub use delivery::{Delivery, Record, Shutdown};
pub use logging_sink::register;
pub use statistics::{Snapshot, Statistics};
pub use worker::Worker;
pub use writer::{EventWriter, Writer, optional_writer, writer};

/// Start optional remote logging. `None` creates no worker or network resources.
/// Add a JSON formatting layer using the returned optional writer, alongside
/// the service's existing console layer. Retain the shutdown handle.
pub fn connect(config: Option<&SinkConfig>) -> std::io::Result<(Option<Writer>, Option<Shutdown>)> {
    optional_writer(config, Worker::new)
}

/// Messages and service client generated from `logging/yarder/yarder.proto`.
pub mod proto {
    mod generated {
        connectrpc::include_generated!();
    }
    pub use generated::yarder::*;
}
