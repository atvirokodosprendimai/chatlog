//! ort_smoke: loads the ort backend, prints both models' inputs and outputs, embeds three made-up texts
//! and reranks one made-up query against five made-up docs; prints one JSON object on stdout.
//!
//! cargo run --release --features ort --example ort_smoke -- [cpu|coreml] > smoke.json

#[cfg(feature = "ort")]
#[path = "../src/backend.rs"]
mod backend;
#[cfg(feature = "ort")]
#[path = "../src/ort_backend.rs"]
mod ort_backend;

#[cfg(not(feature = "ort"))]
fn main() {
    eprintln!("ort_smoke needs --features ort");
    std::process::exit(2);
}

#[cfg(feature = "ort")]
fn main() -> anyhow::Result<()> {
    use backend::{Backend, Opts};
    use ort_backend::{load_ort, Pool};
    use std::time::Instant;

    let o = Opts {
        device: std::env::args().nth(1).unwrap_or_else(|| "cpu".into()),
        max_tokens: 8192,
        embed_model: String::new(),
        rerank_model: String::new(),
        batch_tokens: 16384,
    };
    let t = Instant::now();
    let mut b = load_ort(&o)?;
    let load_total_s = t.elapsed().as_secs_f64();
    let io = b.io();
    eprintln!("{io}");

    let texts = vec![
        "The frobnic valve keeps the quillet chamber cool.".to_string(),
        "Gružbėla šnypščiokas ąvėlino čiūžtą ėglyną prie žvėrūno.".to_string(),
        long_text(1000),
    ];
    let t = Instant::now();
    let cls = b.embed(&texts)?;
    let embed_ms = t.elapsed().as_secs_f64() * 1000.0;
    let pooled = b.embed_with(&texts, Pool::Pooled)?;
    let cls_vs_pooled: Vec<f32> = cls.iter().zip(&pooled).map(|(a, p)| dot(a, p)).collect();

    let query = "how does the frobnic valve stay cool".to_string();
    let docs = vec![
        "The frobnic valve is cooled by a marvane loop around the quillet chamber.".to_string(),
        "Tolbris bakers fold zendrik dough twice before noon.".to_string(),
        "A quillet chamber without a frobnic valve overheats within minutes.".to_string(),
        "The zendrik festival moved to the harbor this year.".to_string(),
        "Marvane coolant must be replaced every spring in frobnic engines.".to_string(),
    ];
    let t = Instant::now();
    let scores = b.rerank(&query, &docs)?;
    let rerank_ms = t.elapsed().as_secs_f64() * 1000.0;

    let out = serde_json::json!({
        "device": o.device,
        "io": io,
        "load_s": {"total_with_fetch": load_total_s, "embed_session": b.load_s[0], "rerank_session": b.load_s[1]},
        "embed_ms": embed_ms,
        "rerank_ms": rerank_ms,
        "texts": texts,
        "embed": cls,
        "cls_vs_pooled_cos": cls_vs_pooled,
        "query": query,
        "docs": docs,
        "scores": scores,
    });
    println!("{out}");
    Ok(())
}

/// A made-up text of `words` words from a small made-up vocabulary, a period every twelve words.
#[cfg(feature = "ort")]
fn long_text(words: usize) -> String {
    const W: [&str; 13] = [
        "frobnic", "quillet", "marvane", "tolbris", "zendrik", "valve", "chamber", "loop",
        "harbor", "spring", "dough", "engine", "coolant",
    ];
    let mut s = String::new();
    for i in 0..words {
        s.push_str(W[(i * 7 + i / 13) % W.len()]);
        s.push_str(if i % 12 == 11 { ". " } else { " " });
    }
    s
}

#[cfg(feature = "ort")]
fn dot(a: &[f32], b: &[f32]) -> f32 {
    a.iter().zip(b).map(|(x, y)| x * y).sum()
}
