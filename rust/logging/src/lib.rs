//! Build independently filtered tracing layers from a list of log destinations.

use std::{
    collections::BTreeMap,
    env,
    error::Error,
    fmt,
    io::{self, IsTerminal},
    str::FromStr,
};

use tracing_subscriber::{Layer, Registry, filter::LevelFilter};

pub type BoxError = Box<dyn Error + Send + Sync + 'static>;
pub type SinkLayer = Box<dyn Layer<Registry> + Send + Sync + 'static>;
type Close = Box<dyn FnOnce() -> Result<(), BoxError> + Send>;
type Factory = Box<dyn Fn(&SinkSpec) -> Result<Sink, BoxError> + Send + Sync>;

/// A destination in the form `name?key=value&...`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct SinkSpec {
    name: String,
    options: BTreeMap<String, String>,
}

impl SinkSpec {
    pub fn name(&self) -> &str {
        &self.name
    }

    pub fn options(&self) -> &BTreeMap<String, String> {
        &self.options
    }
}

impl FromStr for SinkSpec {
    type Err = BoxError;

    fn from_str(value: &str) -> Result<Self, Self::Err> {
        let (name, query) = value.split_once('?').unwrap_or((value, ""));
        if name.is_empty() {
            return Err("sink name must not be empty".into());
        }
        let query = query.as_bytes();
        for escape in query.split(|&byte| byte == b'%').skip(1) {
            if !matches!(escape, [first, second, ..] if first.is_ascii_hexdigit() && second.is_ascii_hexdigit())
            {
                return Err("invalid percent escape in sink query".into());
            }
        }
        let mut options = BTreeMap::new();
        for (key, value) in url::form_urlencoded::parse(query) {
            if options
                .insert(key.to_string(), value.into_owned())
                .is_some()
            {
                return Err(format!("duplicate sink option: {key}").into());
            }
        }
        Ok(Self {
            name: name.into(),
            options,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::SinkSpec;

    #[test]
    fn rejects_malformed_percent_escapes_in_sink_queries() {
        for spec in [
            "yarder?app=svc%ZZ",
            "yarder?app=svc%",
            "yarder?app=svc%2",
            "yarder?ap%G0=svc",
        ] {
            assert_eq!(
                spec.parse::<SinkSpec>().unwrap_err().to_string(),
                "invalid percent escape in sink query",
                "{spec}"
            );
        }

        let spec: SinkSpec = "yarder?a%70p=svc%25%2f%2F".parse().unwrap();
        assert_eq!(spec.options()["app"], "svc%//");
    }
}

/// Flatten into a Clap parser to collect one sink per occurrence of `--log.to`.
#[cfg(feature = "clap")]
#[derive(clap::Args, Clone, Debug, Default)]
#[group(id = "logging")]
pub struct Args {
    /// Log destination, e.g. stderr?level=debug or stdout?format=json. Repeatable.
    #[arg(long = "log.to", value_name = "SINK")]
    pub sinks: Vec<SinkSpec>,
}

/// A tracing layer and its optional shutdown action.
pub struct Sink {
    layer: SinkLayer,
    close: Option<Close>,
}

impl Sink {
    pub fn new(layer: impl Layer<Registry> + Send + Sync + 'static) -> Self {
        Self {
            layer: layer.boxed(),
            close: None,
        }
    }

    pub fn with_shutdown(
        mut self,
        close: impl FnOnce() -> Result<(), BoxError> + Send + 'static,
    ) -> Self {
        self.close = Some(Box::new(close));
        self
    }
}

/// Factories for console and service-specific sinks.
pub struct SinkRegistry {
    factories: BTreeMap<String, Factory>,
}

impl SinkRegistry {
    pub fn new() -> Self {
        let mut registry = Self {
            factories: BTreeMap::new(),
        };
        registry.register("stdout", |spec| {
            console(spec, io::stdout, io::stdout().is_terminal())
        });
        registry.register("stderr", |spec| {
            console(spec, io::stderr, io::stderr().is_terminal())
        });
        registry
    }

    /// Register a factory, replacing any factory with the same name.
    pub fn register(
        &mut self,
        name: impl Into<String>,
        factory: impl Fn(&SinkSpec) -> Result<Sink, BoxError> + Send + Sync + 'static,
    ) -> &mut Self {
        self.factories.insert(name.into(), Box::new(factory));
        self
    }

    /// Build layers without installing a global subscriber. An empty list uses text stderr.
    pub fn build(&self, sinks: &[SinkSpec]) -> Result<(Vec<SinkLayer>, Shutdown), BuildError> {
        let defaults = [SinkSpec {
            name: "stderr".into(),
            options: BTreeMap::new(),
        }];
        self.build_with_defaults(sinks, &defaults)
    }

    /// Use the service's defaults only when the explicit sink list is empty.
    pub fn build_with_defaults(
        &self,
        sinks: &[SinkSpec],
        defaults: &[SinkSpec],
    ) -> Result<(Vec<SinkLayer>, Shutdown), BuildError> {
        let sinks = if sinks.is_empty() { defaults } else { sinks };
        let mut layers = Vec::with_capacity(sinks.len());
        let mut shutdown = Shutdown {
            actions: Vec::new(),
        };
        for (index, spec) in sinks.iter().enumerate() {
            let create = self
                .factories
                .get(spec.name())
                .ok_or_else(|| BoxError::from("unknown sink"))
                .and_then(|factory| factory(spec));
            match create {
                Ok(sink) => {
                    layers.push(sink.layer);
                    if let Some(close) = sink.close {
                        shutdown.actions.push((index, spec.name.clone(), close));
                    }
                }
                Err(source) => {
                    return Err(BuildError {
                        failure: SinkError {
                            index,
                            name: spec.name.clone(),
                            source,
                        },
                        cleanup: shutdown.shutdown().err(),
                    });
                }
            }
        }
        Ok((layers, shutdown))
    }
}

impl Default for SinkRegistry {
    fn default() -> Self {
        Self::new()
    }
}

fn console<W: io::Write>(
    spec: &SinkSpec,
    writer: impl Fn() -> W + Send + Sync + 'static,
    terminal: bool,
) -> Result<Sink, BoxError> {
    let mut options = spec.options.clone();
    let level = take_alias(&mut options, "level", "lvl")?;
    let level = match level.as_deref().filter(|value| !value.is_empty()) {
        Some(value) => value.parse()?,
        None => LevelFilter::INFO,
    };
    let format = take_alias(&mut options, "format", "fmt")?;
    let ansi = match options.remove("color").as_deref() {
        None | Some("" | "auto") => {
            terminal
                && env::var_os("NO_COLOR").is_none_or(|value| value.is_empty())
                && env::var_os("TERM").as_deref() != Some("dumb".as_ref())
        }
        Some("always") => true,
        Some("never") => false,
        Some(value) => return Err(format!("invalid color: {value}").into()),
    };
    if let Some(key) = options.keys().next() {
        return Err(format!("unknown console sink option: {key}").into());
    }

    let layer = tracing_subscriber::fmt::layer().with_writer(writer);
    match format.as_deref() {
        None | Some("" | "text") => Ok(Sink::new(layer.with_ansi(ansi).with_filter(level))),
        Some("json") => Ok(Sink::new(layer.json().with_ansi(false).with_filter(level))),
        Some(value) => Err(format!("invalid format: {value}").into()),
    }
}

fn take_alias(
    options: &mut BTreeMap<String, String>,
    key: &str,
    alias: &str,
) -> Result<Option<String>, BoxError> {
    match (options.remove(key), options.remove(alias)) {
        (Some(_), Some(_)) => Err(format!("specify only one of {key} and {alias}").into()),
        (primary, alternative) => Ok(primary.or(alternative)),
    }
}

/// Drains every sink after log producers have stopped.
#[must_use = "call shutdown after logging has stopped"]
pub struct Shutdown {
    actions: Vec<(usize, String, Close)>,
}

impl Shutdown {
    /// Run all shutdown actions and collect their errors. May block.
    pub fn shutdown(self) -> Result<(), ShutdownError> {
        let failures: Vec<_> = self
            .actions
            .into_iter()
            .filter_map(|(index, name, close)| {
                close().err().map(|source| SinkError {
                    index,
                    name,
                    source,
                })
            })
            .collect();
        if failures.is_empty() {
            Ok(())
        } else {
            Err(ShutdownError { failures })
        }
    }
}

#[derive(Debug)]
pub struct SinkError {
    /// Zero-based position in the effective sink list.
    pub index: usize,
    pub name: String,
    pub source: BoxError,
}

impl fmt::Display for SinkError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "sink #{} ({}): {}",
            self.index + 1,
            self.name,
            self.source
        )
    }
}

impl Error for SinkError {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        Some(self.source.as_ref())
    }
}

#[derive(Debug)]
pub struct BuildError {
    pub failure: SinkError,
    pub cleanup: Option<ShutdownError>,
}

impl fmt::Display for BuildError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "could not build {}", self.failure)?;
        if let Some(cleanup) = &self.cleanup {
            write!(f, "; cleanup failed: {cleanup}")?;
        }
        Ok(())
    }
}

impl Error for BuildError {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        Some(&self.failure)
    }
}

#[derive(Debug)]
pub struct ShutdownError {
    pub failures: Vec<SinkError>,
}

impl fmt::Display for ShutdownError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        for (index, failure) in self.failures.iter().enumerate() {
            if index > 0 {
                write!(f, "; ")?;
            }
            write!(f, "{failure}")?;
        }
        Ok(())
    }
}

impl Error for ShutdownError {}
