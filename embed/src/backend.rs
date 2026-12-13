//! The one port every backend answers: texts in, vectors or scores out, in order.

use anyhow::Result;

/// Backend is a loaded model pair: bge-m3 for embed, bge-reranker-v2-m3 for rerank.
pub trait Backend {
    /// One L2-normalized 1024-float vector per text, in the order given.
    fn embed(&mut self, texts: &[String]) -> Result<Vec<Vec<f32>>>;
    /// One score in [0, 1] (sigmoid of the logit) per doc, in the order given.
    fn rerank(&mut self, query: &str, docs: &[String]) -> Result<Vec<f32>>;
}

/// Opts is what main passes to a backend's load.
#[derive(Debug, Clone)]
pub struct Opts {
    /// cpu | metal (candle) | coreml (ort) | gpu (mlx)
    pub device: String,
    /// Tokens kept per text (and per query+doc pair); longer input is truncated, as TEI does.
    pub max_tokens: usize,
    /// Tokens per sub-batch: a request is split so that batch_len * longest_len stays at or under it.
    pub batch_tokens: usize,
    /// The embedder repo on the Hugging Face hub.
    pub embed_model: String,
    /// The reranker repo on the Hugging Face hub.
    pub rerank_model: String,
}
