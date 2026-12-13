//! chatlog-embed: reads request lines on stdin, answers one line each on stdout.
//! Pipe: stdin NDJSON -> proto::parse -> Backend (embed | rerank) -> proto::encode -> stdout NDJSON, flushed per line.

mod backend;
#[cfg(feature = "candle")]
mod candle_backend;
#[cfg(feature = "mlx")]
mod mlx_backend;
#[cfg(feature = "ort")]
mod ort_backend;
mod proto;

use std::io::{self, BufRead, Write};
use std::process::ExitCode;
use std::time::Instant;

use backend::{Backend, Opts};
use proto::{Request, Response};

const USAGE: &str = r#"usage: chatlog-embed --backend candle|ort|mlx [--device cpu|metal|coreml|cuda|gpu] [--max-tokens N] [--batch-tokens N]
                     [--embed-model REPO] [--rerank-model REPO]
  --backend       candle, ort or mlx (required; each is a cargo feature: cargo build --features candle|ort|mlx)
  --device        cpu (default), metal (candle), coreml (ort), cuda (candle: feature cuda; ort: feature ort-cuda), gpu (mlx, the only one it has)
  --max-tokens    tokens kept per text or per query+doc pair, longer input truncated (default 8192)
  --batch-tokens  a request is cut into sub-batches with batch_len * longest_len <= N (default 8192)
  --embed-model, --rerank-model  Hugging Face repo; empty (default) = the backend's own default
protocol: one JSON request per stdin line, one JSON response per stdout line, flushed after each line
  {"op":"embed","texts":[..]} -> {"vecs":[[..],..]}   {"op":"rerank","query":"..","docs":[..]} -> {"scores":[..]}
  a bad line or a failed call -> {"error":".."} and the loop goes on; stderr "ready load_s=S" after load; EOF = exit 0"#;

/// Flags is the parsed command line.
struct Flags {
    backend: String,
    opts: Opts,
}

/// parse_flags reads the arguments after the program name. Ok(None) = --help.
fn parse_flags(args: &[String]) -> Result<Option<Flags>, String> {
    let mut backend = String::new();
    let mut opts = Opts {
        device: "cpu".to_string(),
        max_tokens: 8192,
        batch_tokens: 8192,
        embed_model: String::new(),
        rerank_model: String::new(),
    };
    let mut it = args.iter();
    while let Some(flag) = it.next() {
        if flag == "--help" || flag == "-h" {
            return Ok(None);
        }
        let value = it
            .next()
            .ok_or_else(|| format!("{flag} needs a value"))?
            .clone();
        match flag.as_str() {
            "--backend" => backend = value,
            "--device" => opts.device = value,
            "--max-tokens" => opts.max_tokens = count(flag, &value)?,
            "--batch-tokens" => opts.batch_tokens = count(flag, &value)?,
            "--embed-model" => opts.embed_model = value,
            "--rerank-model" => opts.rerank_model = value,
            _ => return Err(format!("unknown flag {flag}")),
        }
    }
    match backend.as_str() {
        "candle" | "ort" | "mlx" => {}
        "" => return Err("--backend is required".to_string()),
        other => return Err(format!("--backend {other}: want candle, ort or mlx")),
    }
    match opts.device.as_str() {
        "cpu" | "metal" | "coreml" | "cuda" | "gpu" => {}
        other => return Err(format!("--device {other}: want cpu, metal, coreml, cuda or gpu")),
    }
    Ok(Some(Flags { backend, opts }))
}

/// count reads a positive whole number for flag.
fn count(flag: &str, value: &str) -> Result<usize, String> {
    match value.parse::<usize>() {
        Ok(n) if n > 0 => Ok(n),
        _ => Err(format!("{flag} {value}: want a whole number above 0")),
    }
}

/// load picks the backend by name; None = its cargo feature is off in this build.
#[allow(unused_variables)]
fn load(name: &str, o: &Opts) -> Option<anyhow::Result<Box<dyn Backend>>> {
    match name {
        #[cfg(feature = "candle")]
        "candle" => Some(candle_backend::load(o)),
        #[cfg(feature = "ort")]
        "ort" => Some(ort_backend::load(o)),
        #[cfg(feature = "mlx")]
        "mlx" => Some(mlx_backend::load(o)),
        _ => None,
    }
}

/// answer runs one request line through parse, the backend and back to a Response.
fn answer(b: &mut dyn Backend, line: &str) -> Response {
    let out = match proto::parse(line) {
        Err(e) => return Response::Error(e),
        Ok(Request::Embed { texts }) => b.embed(&texts).map(Response::Vecs),
        Ok(Request::Rerank { query, docs }) => b.rerank(&query, &docs).map(Response::Scores),
    };
    out.unwrap_or_else(|e| Response::Error(format!("{e:#}")))
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if args.is_empty() {
        eprintln!("{USAGE}");
        return ExitCode::from(2);
    }
    let flags = match parse_flags(&args) {
        Ok(Some(f)) => f,
        Ok(None) => {
            println!("{USAGE}");
            return ExitCode::SUCCESS;
        }
        Err(e) => {
            eprintln!("chatlog-embed: {e}\n{USAGE}");
            return ExitCode::from(2);
        }
    };

    let start = Instant::now();
    let mut b = match load(&flags.backend, &flags.opts) {
        None => {
            let name = &flags.backend;
            eprintln!("chatlog-embed: backend {name} not built in (cargo build --features {name})");
            return ExitCode::from(2);
        }
        Some(Err(e)) => {
            eprintln!("chatlog-embed: load {}: {e:#}", flags.backend);
            return ExitCode::from(1);
        }
        Some(Ok(b)) => b,
    };
    eprintln!("ready load_s={:.3}", start.elapsed().as_secs_f64());

    let mut input = io::stdin().lock();
    let mut out = io::stdout().lock();
    let mut buf = Vec::new();
    loop {
        buf.clear();
        match input.read_until(b'\n', &mut buf) {
            Ok(0) => return ExitCode::SUCCESS,
            Ok(_) => {}
            Err(e) => {
                eprintln!("chatlog-embed: read stdin: {e}");
                return ExitCode::from(1);
            }
        }
        let r = match std::str::from_utf8(&buf) {
            Err(e) => Response::Error(format!("not UTF-8: {e}")),
            Ok(line) if line.trim().is_empty() => continue,
            Ok(line) => answer(b.as_mut(), line.trim()),
        };
        let written = writeln!(out, "{}", proto::encode(&r)).and_then(|_| out.flush());
        if let Err(e) = written {
            eprintln!("chatlog-embed: write stdout: {e}");
            return ExitCode::from(1);
        }
    }
}
