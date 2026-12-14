use std::{collections::HashSet, fmt, str::FromStr, time::Duration};
use url::Url;

/// Configuration shared by records from one sink.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Config {
    /// Application name sent to Yarder.
    pub app: String,
    /// Maximum formatted event size. Oversized events are discarded whole.
    pub max_record_bytes: usize,
}

impl Config {
    pub fn new(app: impl Into<String>) -> Self {
        Self {
            app: app.into(),
            max_record_bytes: 1024 * 1024,
        }
    }
}

/// Parsed remote sink configuration. Parsing does not start delivery.
///
/// Accepts `yarder+http://` and `yarder+https://` URLs. Query parameters use the
/// same names and defaults as the Go Zap sink. Empty values retain defaults.
/// Unknown and repeated parameters are rejected to catch configuration errors.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SinkConfig {
    endpoint: Url,
    pub config: Config,
    pub queue_size: usize,
    pub drain_timeout: Duration,
    /// Total attempts per record, including the initial request.
    pub retry_limit: u32,
    pub base_retry_delay: Duration,
    pub max_retry_delay: Duration,
    pub request_timeout: Duration,
}

impl SinkConfig {
    /// Parse a sink URL with a fallback application name. A nonempty `app`
    /// query parameter overrides the fallback.
    pub fn parse_with_app(value: &str, app: impl Into<String>) -> Result<Self, ConfigError> {
        let http_url = value
            .strip_prefix("yarder+")
            .filter(|url| url.starts_with("http://") || url.starts_with("https://"))
            .ok_or_else(|| ConfigError::new("expected yarder+http:// or yarder+https://"))?;
        // Reject missing authorities instead of letting the URL parser repair them.
        let authority = http_url.split_once("://").unwrap().1;
        if authority.is_empty() || authority.starts_with(['/', '?', '#', '\\']) {
            return Err(ConfigError::new("Yarder endpoint must have a host"));
        }
        let mut endpoint =
            Url::parse(http_url).map_err(|_| ConfigError::new("invalid Yarder endpoint URL"))?;
        if endpoint.host_str().is_none() {
            return Err(ConfigError::new("Yarder endpoint must have a host"));
        }
        if !endpoint.username().is_empty() || endpoint.password().is_some() {
            return Err(ConfigError::new(
                "Yarder endpoint must not contain credentials",
            ));
        }
        if endpoint.fragment().is_some() {
            return Err(ConfigError::new(
                "Yarder endpoint must not contain a fragment",
            ));
        }

        let mut result = Self {
            endpoint: endpoint.clone(),
            config: Config::new(app),
            queue_size: 100,
            drain_timeout: Duration::from_secs(60),
            retry_limit: 5,
            base_retry_delay: Duration::from_millis(100),
            max_retry_delay: Duration::from_secs(10),
            request_timeout: Duration::from_secs(30),
        };
        let mut seen = HashSet::new();
        for (name, value) in endpoint.query_pairs() {
            if !seen.insert(name.clone()) {
                return Err(ConfigError::new(format!("duplicate sink option: {name}")));
            }
            match name.as_ref() {
                "app" => {
                    if !value.is_empty() {
                        result.config.app = value.into_owned();
                    }
                }
                "queue-size" => parse_number(&name, &value, &mut result.queue_size)?,
                "max-record-bytes" => {
                    parse_number(&name, &value, &mut result.config.max_record_bytes)?
                }
                "retry-limit" => parse_number(&name, &value, &mut result.retry_limit)?,
                "drain-timeout" => parse_duration(&name, &value, &mut result.drain_timeout)?,
                "base-retry-delay" => parse_duration(&name, &value, &mut result.base_retry_delay)?,
                "max-retry-delay" => parse_duration(&name, &value, &mut result.max_retry_delay)?,
                "request-timeout" => parse_duration(&name, &value, &mut result.request_timeout)?,
                _ => return Err(ConfigError::new(format!("unknown sink option: {name}"))),
            }
        }
        result.validate()?;
        endpoint.set_query(None);
        result.endpoint = endpoint;
        Ok(result)
    }

    /// Validate options, including values changed programmatically after parsing.
    pub fn validate(&self) -> Result<(), ConfigError> {
        if self.queue_size == 0 || self.retry_limit == 0 || self.config.max_record_bytes == 0 {
            return Err(ConfigError::new(
                "queue-size, retry-limit, and max-record-bytes must be greater than zero",
            ));
        }
        if [
            self.drain_timeout,
            self.base_retry_delay,
            self.max_retry_delay,
            self.request_timeout,
        ]
        .iter()
        .any(Duration::is_zero)
        {
            return Err(ConfigError::new(
                "timeouts and retry delays must be greater than zero",
            ));
        }
        if self.base_retry_delay > self.max_retry_delay {
            return Err(ConfigError::new(
                "base-retry-delay must not exceed max-retry-delay",
            ));
        }
        Ok(())
    }

    /// HTTP(S) base URL, including its path prefix, with sink options removed.
    pub fn endpoint(&self) -> &Url {
        &self.endpoint
    }
}

impl FromStr for SinkConfig {
    type Err = ConfigError;

    fn from_str(value: &str) -> Result<Self, Self::Err> {
        Self::parse_with_app(value, "")
    }
}

/// Invalid sink URL or delivery option. Errors do not echo the input URL.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ConfigError(String);

impl ConfigError {
    fn new(message: impl Into<String>) -> Self {
        Self(message.into())
    }
}

impl fmt::Display for ConfigError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for ConfigError {}

fn parse_number<T: FromStr>(name: &str, value: &str, target: &mut T) -> Result<(), ConfigError> {
    if !value.is_empty() {
        *target = value.parse().map_err(|_| {
            ConfigError::new(format!("invalid {name}: expected an unsigned integer"))
        })?;
    }
    Ok(())
}

fn parse_duration(name: &str, value: &str, target: &mut Duration) -> Result<(), ConfigError> {
    if !value.is_empty() {
        let duration = humantime::parse_duration(value).map_err(|_| {
            ConfigError::new(format!(
                "invalid {name}: expected a duration such as 100ms or 30s"
            ))
        })?;
        if duration.is_zero() {
            return Err(ConfigError::new(format!(
                "{name} must be greater than zero"
            )));
        }
        *target = duration;
    }
    Ok(())
}
