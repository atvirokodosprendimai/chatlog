//! One proof run of the candle backend: loads both models, embeds 3 made-up texts and reranks one
//! made-up query against 5 made-up docs, then prints JSON (texts, vectors, scores, timings) on stdout
//! for a parity check against TEI. Run: cargo run --release --features candle --example candle_smoke

#[cfg(feature = "candle")]
#[path = "../src/backend.rs"]
mod backend;
#[cfg(feature = "candle")]
#[path = "../src/candle_backend.rs"]
mod candle_backend;

#[cfg(not(feature = "candle"))]
fn main() {
    eprintln!("candle_smoke needs --features candle");
}

#[cfg(feature = "candle")]
fn main() -> anyhow::Result<()> {
    use std::time::Instant;

    let opts = backend::Opts {
        device: std::env::var("SMOKE_DEVICE").unwrap_or_else(|_| "cpu".to_string()),
        max_tokens: 8192,
        batch_tokens: 16384,
        embed_model: String::new(),
        rerank_model: String::new(),
    };
    let started = Instant::now();
    let mut b = candle_backend::load(&opts)?;
    let load_s = started.elapsed().as_secs_f64();

    // A long made-up text: syllables glued into nonsense words, about 3000 tokens.
    let syl = [
        "ka", "lo", "mir", "tes", "van", "du", "ros", "pel", "ni", "gat", "zu",
    ];
    let long: Vec<String> = (0..1200)
        .map(|i| {
            format!(
                "{}{}{}",
                syl[i % 11],
                syl[(i * 7 + 3) % 11],
                syl[(i * 5 + 1) % 11]
            )
        })
        .collect();
    let texts = vec![
        "The small robot painted the fence blue before the rain came.".to_string(),
        "Žąsiukė Ėglytė šlavė čiužinį ir ūžė per kęsčių ąžuolyną.".to_string(),
        long.join(" "),
    ];
    let t = Instant::now();
    let vecs = b.embed(&texts)?;
    let embed_s = t.elapsed().as_secs_f64();

    let query = "how do plants turn sunlight into food".to_string();
    let docs = vec![
        "Leaves catch light and make sugar from air and water.".to_string(),
        "The train left the station ten minutes late.".to_string(),
        "Green plants use chlorophyll to capture the energy of the sun.".to_string(),
        "A recipe for bread needs flour, yeast and salt.".to_string(),
        "Roots pull water from the soil into the stem.".to_string(),
    ];
    let t = Instant::now();
    let scores = b.rerank(&query, &docs)?;
    let rerank_s = t.elapsed().as_secs_f64();

    let out = serde_json::json!({
        "load_s": load_s,
        "embed_s": embed_s,
        "rerank_s": rerank_s,
        "texts": texts,
        "vecs": vecs,
        "query": query,
        "docs": docs,
        "scores": scores,
    });
    println!("{out}");
    Ok(())
}
