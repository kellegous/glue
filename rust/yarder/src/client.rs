use std::{io, sync::Arc};

use connectrpc::{
    ConnectError,
    client::{ClientConfig, HttpClient},
    rustls,
};

use crate::{
    SinkConfig,
    proto::{LogReq, YarderClient},
};

/// Async Connect-protocol client for the existing Go Yarder service.
///
/// Construction does not contact the endpoint. Calls require a Tokio runtime.
/// This client sends one request per call; queueing, retry, writer identity,
/// and sequence assignment belong to the delivery worker, not this transport.
///
/// ```no_run
/// use yarder::{Client, SinkConfig, proto::LogReq};
///
/// async fn send(
///     config: &SinkConfig,
///     writer_key: [u8; 16],
///     writer_seq: u64,
///     json_event: Vec<u8>,
/// ) -> Result<(), Box<dyn std::error::Error>> {
///     let client = Client::new(config)?;
///     client.log(LogReq {
///         app: config.config.app.clone(),
///         writer_key: writer_key.to_vec(),
///         writer_seq,
///         data: json_event,
///         ..Default::default()
///     }).await?;
///     Ok(())
/// }
/// ```
#[derive(Clone)]
pub struct Client {
    inner: YarderClient<HttpClient>,
}

impl Client {
    /// Construct an HTTP or HTTPS client. HTTPS validates certificates against
    /// the bundled Mozilla root certificates. Use [`Self::with_tls_config`] for
    /// a private CA or mutual TLS.
    pub fn new(config: &SinkConfig) -> io::Result<Self> {
        let transport = if config.endpoint().scheme() == "https" {
            let roots =
                rustls::RootCertStore::from_iter(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
            let tls = rustls::ClientConfig::builder_with_provider(Arc::new(
                rustls::crypto::aws_lc_rs::default_provider(),
            ))
            .with_safe_default_protocol_versions()
            .map_err(io::Error::other)?
            .with_root_certificates(roots)
            .with_no_client_auth();
            HttpClient::with_tls(Arc::new(tls))
        } else {
            HttpClient::plaintext()
        };
        Self::with_transport(config, transport)
    }

    /// Construct an HTTPS client with caller-supplied TLS settings.
    pub fn with_tls_config(
        config: &SinkConfig,
        tls: Arc<rustls::ClientConfig>,
    ) -> io::Result<Self> {
        if config.endpoint().scheme() != "https" {
            return Err(io::Error::new(
                io::ErrorKind::InvalidInput,
                "TLS configuration requires an HTTPS endpoint",
            ));
        }
        Self::with_transport(config, HttpClient::with_tls(tls))
    }

    fn with_transport(config: &SinkConfig, transport: HttpClient) -> io::Result<Self> {
        if config.request_timeout.is_zero() {
            return Err(io::Error::new(
                io::ErrorKind::InvalidInput,
                "request-timeout must be greater than zero",
            ));
        }
        let uri = config
            .endpoint()
            .as_str()
            .parse()
            .map_err(|error| io::Error::new(io::ErrorKind::InvalidInput, error))?;
        let rpc_config = ClientConfig::new(uri).with_default_timeout(config.request_timeout);
        Ok(Self {
            inner: YarderClient::new(transport, rpc_config),
        })
    }

    /// Send an existing request unchanged, allowing callers to preserve its
    /// writer key and sequence on retries. The configured request timeout bounds
    /// the complete call; RPC errors retain their Connect status code.
    pub async fn log(&self, request: LogReq) -> Result<(), ConnectError> {
        self.inner.log(request).await?;
        Ok(())
    }
}
