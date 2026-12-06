use axum::Router;
use axum_frontend::{DevConfig, DevServer, RustEmbed, embed_router};
use owo_colors::OwoColorize;
use std::{
    io,
    net::{IpAddr, Ipv4Addr, SocketAddr},
    path::PathBuf,
    str::FromStr,
    time::Duration,
};

#[derive(RustEmbed)]
#[folder = "../../devmode/fonts"]
struct BannerFonts;

fn print_banner_art() {
    let names: Vec<_> = BannerFonts::iter()
        .filter(|name| name.ends_with(".tdf"))
        .collect();
    if let Some(name) = fastrand::choice(names)
        && let Some(file) = BannerFonts::get(&name)
        && let Ok(font) = tdfiglet::Font::from_bytes(&file.data)
    {
        print!("\n{}\n", font.render("devmode"));
    }
}

#[derive(clap::Args, Clone, Debug)]
pub struct Args {
    /// Start Vite in the given working directory and proxy it through Axum.
    #[arg(
        long,
        require_equals = true,
        num_args = 0..=1,
        default_missing_value = ".:4001",
        value_name = "cwd:vite-port",
    )]
    dev_mode: Option<Config>,
}

impl Args {
    /// Set up the frontend, using Bun to launch Vite when dev mode is enabled.
    pub async fn start<A: RustEmbed + 'static>(
        &self,
        app_addr: SocketAddr,
    ) -> io::Result<Frontend> {
        self.start_with_command::<A>(app_addr, ["bunx", "vite", "--clearScreen=false"])
            .await
    }

    /// Set up the frontend with a custom Vite executable and arguments.
    ///
    /// Pass the app listener's bound address. When dev mode is enabled, this
    /// waits for Vite to accept connections and prints a banner with both URLs.
    /// Otherwise the frontend serves embedded assets and ignores the command.
    pub async fn start_with_command<A: RustEmbed + 'static>(
        &self,
        app_addr: SocketAddr,
        command: impl IntoIterator<Item = impl Into<String>>,
    ) -> io::Result<Frontend> {
        let Some(config) = &self.dev_mode else {
            return Ok(Frontend {
                router: embed_router::<A>(),
                _dev_server: None,
            });
        };

        if config.port == app_addr.port()
            && matches!(
                app_addr.ip(),
                IpAddr::V4(Ipv4Addr::LOCALHOST | Ipv4Addr::UNSPECIFIED)
            )
        {
            return Err(io::Error::new(
                io::ErrorKind::AddrInUse,
                format!("Vite port conflicts with Axum listener at {app_addr}"),
            ));
        }

        let dev_server = DevConfig::vite()
            .command(command)
            .cwd(&config.cwd)
            .host("127.0.0.1")
            .port(config.port)
            .ready_timeout(Duration::from_secs(15))
            .spawn()
            .await?;
        let router = dev_server.router(["/"]);
        let app_url = if app_addr.ip().is_unspecified() || app_addr.ip().is_loopback() {
            format!("http://localhost:{}/", app_addr.port())
        } else {
            format!("http://{app_addr}/")
        };
        let vite_url = format!("http://localhost:{}/", dev_server.port());
        print_banner_art();
        println!(" App: {}", app_url.cyan());
        println!("Vite: {}", vite_url.cyan());

        Ok(Frontend {
            router,
            _dev_server: Some(dev_server),
        })
    }
}

/// The frontend router and its optional Vite process.
///
/// Keep this handle alive while serving the router. Dropping it shuts down Vite.
pub struct Frontend {
    router: Router,
    _dev_server: Option<DevServer>,
}

impl Frontend {
    /// Clone the frontend router for use in the application.
    pub fn router(&self) -> Router {
        self.router.clone()
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
struct Config {
    cwd: PathBuf,
    port: u16,
}

impl FromStr for Config {
    type Err = String;

    fn from_str(value: &str) -> Result<Self, Self::Err> {
        let (cwd, port) = value
            .rsplit_once(':')
            .ok_or_else(|| "expected <cwd>:<vite-port>".to_string())?;
        let cwd = PathBuf::from(cwd);
        if !cwd.is_dir() {
            return Err(format!("working directory does not exist: {cwd:?}"));
        }
        let port: u16 = port
            .parse()
            .map_err(|_| "port must be in 1..=65535".to_string())?;
        if port == 0 {
            return Err("port must be in 1..=65535".to_string());
        }
        Ok(Self { cwd, port })
    }
}
