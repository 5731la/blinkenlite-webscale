use anyhow::{Context, anyhow};
use blinkenlite_types::PIXEL_COUNT;
use clap::{Parser, Subcommand};
use itertools::Itertools;
use rand::rngs::SmallRng;
use rand::seq::SliceRandom;
use std::fs::File;
use std::io::{BufReader, ErrorKind, Read, Write};
use std::net::{SocketAddr, TcpStream};
use std::path::PathBuf;
use std::time::Duration;

mod anarchy;

/// CLI tool for managing foamer configs.
#[derive(Parser, Debug)]
#[command(version, about, long_about = None)]
struct Args {
    #[command(subcommand)]
    command: Command,
}

#[derive(Subcommand, Debug)]
enum Command {
    /// Send over the network
    Send {
        /// Address of device
        device: SocketAddr,
        #[command(subcommand)]
        mode: Mode,
    },
}

#[derive(Subcommand, Debug)]
enum Mode {
    /// Send one animation and exit
    Single { file: PathBuf },
    /// Shuffle through animations in `dir`
    Shuffle { dir: PathBuf },
}

fn main() -> anyhow::Result<()> {
    let args = Args::parse();
    match args.command {
        Command::Send { device, mode } => handle_network(device, mode),
    }
}

struct Sender<'a> {
    socket: &'a mut TcpStream,
}

const FRAME_LENGTH: usize = 3 * PIXEL_COUNT;

impl<'a> Sender<'a> {
    fn send<E>(
        &mut self,
        frames: impl IntoIterator<Item = impl IntoIterator<Item = Result<u8, E>>>,
    ) -> anyhow::Result<()>
    where
        anyhow::Error: From<E>,
    {
        let mut result_buf = [0u8; 1];
        frames.into_iter().try_for_each(|frame| {
            let frame = frame.into_iter().collect::<Result<Vec<u8>, E>>()?;
            if frame.len() != FRAME_LENGTH {
                return Err(anyhow!(
                    "Number of elements in frame was not {} (3 bytes per pixel in strand). Frame length was: {}",
                    FRAME_LENGTH,
                    frame.len()
                ));
            }
            self.socket.write_all(&frame).context("Write frame to socket")?;
            self.socket.read_exact(&mut result_buf).context("Read response code")?;
            if result_buf[0] != 0 {
                    return Err(anyhow!("Bad response code {}", result_buf[0]));
            }
            Ok(())
        })
    }
}

fn send(socket: &mut TcpStream, path: PathBuf) -> anyhow::Result<()> {
    println!("Sending {}", path.display());
    let mut response = [0u8];
    let mut sender = Sender { socket };

    let animation_file = BufReader::new(File::open(&path).context("Open animation file")?);
    match path.extension().and_then(|extension| extension.to_str()) {
        Some("anarchy") => {
            sender.send(&anarchy::run_anarchy(animation_file)?)?;
        }
        _ => sender.send(&animation_file.bytes().chunks(FRAME_LENGTH))?,
    }

    let mut animation_file = File::open(&path).context("Failed to read animation file")?;
    let mut frame = [0u8; PIXEL_COUNT * 3];
    loop {
        match animation_file.read_exact(&mut frame) {
            Ok(()) => {
                socket.write_all(&frame).context("Send frame")?;
                socket.read_exact(&mut response)?;
                if response[0] != 0 {
                    return Err(anyhow!("Bad response code {}", response[0]));
                }
            }
            Err(err) if err.kind() == ErrorKind::UnexpectedEof => break,
            Err(err) => {
                return Err(err).context("Failed to read animation file");
            }
        }
    }
    Ok(())
}

fn shuffle(mut socket: TcpStream, dir: PathBuf) -> anyhow::Result<()> {
    let mut rng: SmallRng = rand::make_rng();
    let mut animations = dir
        .read_dir()
        .context("Read dir")?
        .filter_ok(|animation| {
            matches!(
                animation.path().extension().and_then(|ext| ext.to_str()),
                Some("ani" | "anarchy"),
            )
        })
        .collect::<Result<Vec<_>, _>>()
        .context("Read dir entry")?;
    loop {
        animations.shuffle(&mut rng);
        for animation in animations.iter() {
            send(&mut socket, animation.path())
                .with_context(|| format!("Send single {}", animation.path().display()))?;
        }
    }
}

fn handle_network(device: SocketAddr, mode: Mode) -> anyhow::Result<()> {
    println!("Connecting to {device}");
    let mut socket = TcpStream::connect_timeout(&device, Duration::from_secs(10))
        .context("Connect to device")?;
    match mode {
        Mode::Single { file } => {
            send(&mut socket, file.clone()).with_context(|| format!("Send {}", file.display()))?
        }
        Mode::Shuffle { dir } => shuffle(socket, dir)?,
    }

    Ok(())
}
