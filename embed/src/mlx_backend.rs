//! mlx backend (feature `mlx`, macOS on Apple silicon only): bge-m3 dense vectors and bge-reranker-v2-m3 scores
//! through Apple's MLX (the `mlx-rs` crate), on the GPU, in float16.
//!
//! The XLM-RoBERTa encoder is written here with mlx-rs ops: embeddings + LayerNorm, then per layer q/k/v Linear,
//! MLX's fused attention (`mlx_rs::fast::scaled_dot_product_attention`), an output Linear + LayerNorm and a GELU
//! feed-forward + LayerNorm. Weights come from the same hub files as the other backends: candle-core (cpu, only a
//! file reader here) opens model.safetensors or pytorch_model.bin and hands each tensor over as float16.
//!
//! One text runs at a time (batch of one, no padding, so no attention mask); a request builds the lazy graphs of
//! all its texts and evaluates them once. The forward is not `compile`d: its shapes change with every text length.

use std::collections::HashMap;
use std::time::Instant;

use anyhow::{anyhow, bail, Context, Result};
use candle_core::{DType, Device, Tensor};
use half::f16;
use hf_hub::{split_id, HFClientSync, HFError};
use mlx_rs::{fast, nn, transforms::eval, Array};
use serde::Deserialize;
use tokenizers::{
    EncodeInput, Tokenizer, TruncationDirection, TruncationParams, TruncationStrategy,
};

use crate::backend::{Backend, Opts};

const DEFAULT_EMBED_MODEL: &str = "BAAI/bge-m3";
const DEFAULT_RERANK_MODEL: &str = "BAAI/bge-reranker-v2-m3";

/// An mlx-rs error as an anyhow error (its type is not Send + Sync everywhere, so it is rendered).
fn mx<T>(r: mlx_rs::error::Result<T>) -> Result<T> {
    r.map_err(|e| anyhow!("mlx: {e:?}"))
}

/// Loads both models; `o.device` must be gpu (there is no cpu path in this backend).
pub fn load(o: &Opts) -> Result<Box<dyn Backend>> {
    if o.device != "gpu" {
        bail!("mlx: device {:?} is not gpu (this backend runs on the Apple GPU only)", o.device);
    }
    let hub = HFClientSync::new().context("mlx: hf-hub client")?;
    // CHATLOG_ONLY=embed|rerank loads one model only (bench: one model per process).
    let only = std::env::var("CHATLOG_ONLY").unwrap_or_default();
    let embed = if only == "rerank" {
        None
    } else {
        Some(Model::load(&hub, name_or(&o.embed_model, DEFAULT_EMBED_MODEL), false, o.max_tokens)?)
    };
    let rerank = if only == "embed" {
        None
    } else {
        Some(Model::load(&hub, name_or(&o.rerank_model, DEFAULT_RERANK_MODEL), true, o.max_tokens)?)
    };
    Ok(Box::new(MlxBackend { embed, rerank }))
}

fn name_or<'a>(name: &'a str, default: &'a str) -> &'a str {
    if name.is_empty() {
        default
    } else {
        name
    }
}

struct MlxBackend {
    embed: Option<Model>,
    rerank: Option<Model>,
}

impl Backend for MlxBackend {
    fn embed(&mut self, texts: &[String]) -> Result<Vec<Vec<f32>>> {
        let m = self.embed.as_ref().context("embed model not loaded (CHATLOG_ONLY)")?;
        let inputs: Vec<&str> = texts.iter().map(String::as_str).collect();
        let rows = encode(&m.tokenizer, inputs)?;
        // One lazy graph per text, one evaluation for the request.
        let outs = rows
            .iter()
            .map(|ids| mx(m.cls(ids).and_then(|c| l2_normalize(&c))))
            .collect::<Result<Vec<Array>>>()?;
        mx(eval(outs.iter()))?;
        Ok(outs.iter().map(|a| a.as_slice::<f32>().to_vec()).collect())
    }

    fn rerank(&mut self, query: &str, docs: &[String]) -> Result<Vec<f32>> {
        let m = self.rerank.as_ref().context("rerank model not loaded (CHATLOG_ONLY)")?;
        let head = m.head.as_ref().context("mlx: the reranker has no classifier")?;
        let inputs: Vec<(&str, &str)> = docs.iter().map(|d| (query, d.as_str())).collect();
        let rows = encode(&m.tokenizer, inputs)?;
        let outs = rows
            .iter()
            .map(|ids| mx(m.cls(ids).and_then(|c| head.forward(&c)).and_then(|l| l.as_type::<f32>())))
            .collect::<Result<Vec<Array>>>()?;
        mx(eval(outs.iter()))?;
        Ok(outs
            .iter()
            .map(|a| 1.0 / (1.0 + (-a.as_slice::<f32>()[0]).exp()))
            .collect())
    }
}

/// x / ||x|| over the last axis of a (1, hidden) array, in float32.
fn l2_normalize(x: &Array) -> mlx_rs::error::Result<Array> {
    let x = x.as_type::<f32>()?;
    let norm = x.square()?.sum_axis(1, true)?.sqrt()?;
    x.divide(&norm)
}

/// Token ids per input (special tokens added, truncated as the tokenizer was set), unpadded.
fn encode<'s, E>(tokenizer: &Tokenizer, inputs: Vec<E>) -> Result<Vec<Vec<u32>>>
where
    E: Into<EncodeInput<'s>> + Send,
{
    let encodings = tokenizer
        .encode_batch(inputs, true)
        .map_err(|e| anyhow!("mlx: tokenize: {e}"))?;
    Ok(encodings.iter().map(|e| e.get_ids().to_vec()).collect())
}

/// The fields of the model's config.json this encoder needs.
#[derive(Deserialize)]
struct Config {
    hidden_size: usize,
    num_hidden_layers: usize,
    num_attention_heads: usize,
    intermediate_size: usize,
    vocab_size: usize,
    max_position_embeddings: usize,
    pad_token_id: u32,
    #[serde(default = "default_eps")]
    layer_norm_eps: f32,
    #[serde(default = "default_act")]
    hidden_act: String,
}

fn default_eps() -> f32 {
    1e-5
}

fn default_act() -> String {
    "gelu".to_string()
}

/// One loaded model: the encoder, its classifier when it is a reranker, and its tokenizer.
struct Model {
    encoder: Encoder,
    head: Option<Head>,
    tokenizer: Tokenizer,
}

impl Model {
    fn load(hub: &HFClientSync, repo: &str, classifier: bool, max_tokens: usize) -> Result<Self> {
        let started = Instant::now();
        let (owner, name) = split_id(repo);
        let r = hub.model(owner, name);
        let fetch = |file: &str| {
            r.download_file()
                .filename(file)
                .send()
                .with_context(|| format!("mlx: {repo}: download {file}"))
        };
        let cfg: Config = serde_json::from_slice(&std::fs::read(fetch("config.json")?)?)
            .with_context(|| format!("mlx: {repo}: config.json"))?;
        if cfg.hidden_act != "gelu" {
            bail!("mlx: {repo}: hidden_act {:?} is not gelu", cfg.hidden_act);
        }
        let mut tokenizer = Tokenizer::from_file(fetch("tokenizer.json")?)
            .map_err(|e| anyhow!("mlx: {repo}: tokenizer.json: {e}"))?;
        // bge-reranker-v2-m3 ships model.safetensors; bge-m3 ships only pytorch_model.bin.
        let (tensors, weights) = match r.download_file().filename("model.safetensors").send() {
            Ok(p) => (candle_core::safetensors::load(p, &Device::Cpu)?.into_iter().collect::<Vec<_>>(), "model.safetensors"),
            Err(HFError::EntryNotFound { .. }) => (
                candle_core::pickle::read_all(fetch("pytorch_model.bin")?)?,
                "pytorch_model.bin",
            ),
            Err(e) => {
                return Err(e).with_context(|| format!("mlx: {repo}: download model.safetensors"))
            }
        };
        let fetched = started.elapsed().as_secs_f64();

        // A sequence classifier keeps the encoder under `roberta.`, a bare encoder export may not.
        let mut w: HashMap<String, Array> = HashMap::with_capacity(tensors.len());
        for (k, t) in tensors {
            let a = to_f16(&t).with_context(|| format!("mlx: {repo}: tensor {k}"))?;
            w.insert(k, a);
        }
        let prefix = if w.contains_key("roberta.embeddings.word_embeddings.weight") {
            "roberta."
        } else if w.contains_key("embeddings.word_embeddings.weight") {
            ""
        } else {
            bail!("mlx: {repo}: {weights} has no embeddings.word_embeddings.weight, with or without roberta.");
        };
        let encoder = Encoder::load(&cfg, &mut w, prefix, repo)?;
        let head = if classifier {
            Some(Head::load(&mut w, repo)?)
        } else {
            None
        };
        // Everything that is a weight is evaluated now, so the first request pays no upload.
        let mut all: Vec<&Array> = encoder.arrays();
        if let Some(h) = &head {
            all.extend(h.arrays());
        }
        mx(eval(all))?;

        let pad = tokenizer
            .token_to_id("<pad>")
            .with_context(|| format!("mlx: {repo}: tokenizer has no <pad>"))?;
        if pad != cfg.pad_token_id {
            bail!("mlx: {repo}: tokenizer pad {pad} is not config pad_token_id {}", cfg.pad_token_id);
        }
        // Positions run pad+1 ..= max_position_embeddings-1, so that many tokens fit.
        let model_max = cfg.max_position_embeddings - cfg.pad_token_id as usize - 1;
        let max_length = if max_tokens == 0 { model_max } else { max_tokens.min(model_max) };
        tokenizer
            .with_truncation(Some(TruncationParams {
                direction: TruncationDirection::Right,
                max_length,
                strategy: TruncationStrategy::LongestFirst,
                stride: 0,
            }))
            .map_err(|e| anyhow!("mlx: {repo}: truncation: {e}"))?;
        tokenizer.with_padding(None);
        eprintln!(
            "mlx: {repo}: {weights} fetched in {fetched:.1}s, model built in {:.1}s (gpu, f16, max {max_length} tokens)",
            started.elapsed().as_secs_f64() - fetched
        );
        Ok(Self { encoder, head, tokenizer })
    }

    /// The last hidden state of the first token (`<s>`, the CLS position): a (1, hidden) float16 array.
    fn cls(&self, ids: &[u32]) -> mlx_rs::error::Result<Array> {
        self.encoder.cls(ids)
    }
}

/// A tensor as an MLX float16 array of the same shape.
fn to_f16(t: &Tensor) -> Result<Array> {
    let shape: Vec<i32> = t.dims().iter().map(|&d| d as i32).collect();
    let data = t.to_dtype(DType::F16)?.flatten_all()?.to_vec1::<f16>()?;
    Ok(Array::from_slice(&data, &shape))
}

fn take(w: &mut HashMap<String, Array>, repo: &str, key: &str) -> Result<Array> {
    w.remove(key)
        .with_context(|| format!("mlx: {repo}: weight {key} is missing"))
}

/// y = x W^T + b; the weight is kept transposed (hidden_in, out).
struct Linear {
    wt: Array,
    b: Array,
}

impl Linear {
    fn load(w: &mut HashMap<String, Array>, repo: &str, name: &str) -> Result<Self> {
        Ok(Self {
            wt: mx(take(w, repo, &format!("{name}.weight"))?.transpose())?,
            b: take(w, repo, &format!("{name}.bias"))?,
        })
    }

    fn forward(&self, x: &Array) -> mlx_rs::error::Result<Array> {
        x.matmul(&self.wt)?.add(&self.b)
    }
}

struct LayerNorm {
    w: Array,
    b: Array,
    eps: f32,
}

impl LayerNorm {
    fn load(w: &mut HashMap<String, Array>, repo: &str, name: &str, eps: f32) -> Result<Self> {
        Ok(Self {
            w: take(w, repo, &format!("{name}.weight"))?,
            b: take(w, repo, &format!("{name}.bias"))?,
            eps,
        })
    }

    fn forward(&self, x: &Array) -> mlx_rs::error::Result<Array> {
        fast::layer_norm(x, &self.w, &self.b, self.eps)
    }
}

/// XLM-RoBERTa encoder: embeddings, then `num_hidden_layers` post-norm transformer layers.
struct Encoder {
    word: Array,
    position: Array,
    /// Row 0 of token_type_embeddings: XLM-R has one token type, and HF passes zeros.
    token_type: Array,
    norm: LayerNorm,
    layers: Vec<Layer>,
    heads: i32,
    pad: u32,
}

impl Encoder {
    fn load(cfg: &Config, w: &mut HashMap<String, Array>, prefix: &str, repo: &str) -> Result<Self> {
        let p = |s: &str| format!("{prefix}{s}");
        let eps = cfg.layer_norm_eps;
        let word = take(w, repo, &p("embeddings.word_embeddings.weight"))?;
        let position = take(w, repo, &p("embeddings.position_embeddings.weight"))?;
        let types = take(w, repo, &p("embeddings.token_type_embeddings.weight"))?;
        if word.shape() != [cfg.vocab_size as i32, cfg.hidden_size as i32] {
            bail!("mlx: {repo}: word embeddings are {:?}, config says ({}, {})", word.shape(), cfg.vocab_size, cfg.hidden_size);
        }
        let token_type = mx(types.take_axis(&Array::from_slice(&[0i32], &[1]), 0))?;
        let norm = LayerNorm::load(w, repo, &p("embeddings.LayerNorm"), eps)?;
        let layers = (0..cfg.num_hidden_layers)
            .map(|i| Layer::load(w, repo, &p(&format!("encoder.layer.{i}")), eps))
            .collect::<Result<Vec<_>>>()?;
        Ok(Self {
            word,
            position,
            token_type,
            norm,
            layers,
            heads: cfg.num_attention_heads as i32,
            pad: cfg.pad_token_id,
        })
    }

    fn arrays(&self) -> Vec<&Array> {
        let mut v = vec![&self.word, &self.position, &self.token_type, &self.norm.w, &self.norm.b];
        for l in &self.layers {
            v.extend(l.arrays());
        }
        v
    }

    /// The first token's last hidden state of one row: (1, hidden) float16.
    fn cls(&self, ids: &[u32]) -> mlx_rs::error::Result<Array> {
        let t = ids.len() as i32;
        // Position ids the HF way: pad + the count of non-pad tokens so far (a row without pads: pad+1, pad+2, ...).
        let mut seen = 0u32;
        let positions: Vec<i32> = ids
            .iter()
            .map(|&id| {
                if id == self.pad {
                    self.pad as i32
                } else {
                    seen += 1;
                    (self.pad + seen) as i32
                }
            })
            .collect();
        let ids: Vec<i32> = ids.iter().map(|&i| i as i32).collect();
        let (ids, positions) = (Array::from_slice(&ids, &[t]), Array::from_slice(&positions, &[t]));
        let x = self
            .word
            .take_axis(&ids, 0)?
            .add(self.position.take_axis(&positions, 0)?)?
            .add(&self.token_type)?;
        let h = x.shape()[1];
        let mut x = self.norm.forward(&x)?.reshape(&[1, t, h])?;
        for layer in &self.layers {
            x = layer.forward(&x, self.heads)?;
        }
        x.take_axis(&Array::from_slice(&[0i32], &[1]), 1)?.reshape(&[1, h])
    }
}

struct Layer {
    query: Linear,
    key: Linear,
    value: Linear,
    attn_out: Linear,
    attn_norm: LayerNorm,
    intermediate: Linear,
    out: Linear,
    out_norm: LayerNorm,
}

impl Layer {
    fn load(w: &mut HashMap<String, Array>, repo: &str, base: &str, eps: f32) -> Result<Self> {
        let a = format!("{base}.attention");
        Ok(Self {
            query: Linear::load(w, repo, &format!("{a}.self.query"))?,
            key: Linear::load(w, repo, &format!("{a}.self.key"))?,
            value: Linear::load(w, repo, &format!("{a}.self.value"))?,
            attn_out: Linear::load(w, repo, &format!("{a}.output.dense"))?,
            attn_norm: LayerNorm::load(w, repo, &format!("{a}.output.LayerNorm"), eps)?,
            intermediate: Linear::load(w, repo, &format!("{base}.intermediate.dense"))?,
            out: Linear::load(w, repo, &format!("{base}.output.dense"))?,
            out_norm: LayerNorm::load(w, repo, &format!("{base}.output.LayerNorm"), eps)?,
        })
    }

    fn arrays(&self) -> Vec<&Array> {
        let mut v = Vec::new();
        for l in [&self.query, &self.key, &self.value, &self.attn_out, &self.intermediate, &self.out] {
            v.push(&l.wt);
            v.push(&l.b);
        }
        for n in [&self.attn_norm, &self.out_norm] {
            v.push(&n.w);
            v.push(&n.b);
        }
        v
    }

    /// x: (1, t, hidden). One sequence with no padding, so the attention takes no mask.
    fn forward(&self, x: &Array, heads: i32) -> mlx_rs::error::Result<Array> {
        let (t, h) = (x.shape()[1], x.shape()[2]);
        let d = h / heads;
        let split = |l: &Linear| -> mlx_rs::error::Result<Array> {
            l.forward(x)?.reshape(&[1, t, heads, d])?.swap_axes(1, 2)
        };
        let (q, k, v) = (split(&self.query)?, split(&self.key)?, split(&self.value)?);
        let ctx = fast::scaled_dot_product_attention(
            &q,
            &k,
            &v,
            1.0 / (d as f32).sqrt(),
            None::<fast::ScaledDotProductAttentionMask>,
            None::<&Array>,
        )?
        .swap_axes(1, 2)?
        .reshape(&[1, t, h])?;
        let x = self.attn_norm.forward(&self.attn_out.forward(&ctx)?.add(x)?)?;
        let y = self.out.forward(&nn::gelu(self.intermediate.forward(&x)?)?)?;
        self.out_norm.forward(&y.add(&x)?)
    }
}

/// XLMRobertaClassificationHead: dense, tanh, out_proj to one logit.
struct Head {
    dense: Linear,
    out_proj: Linear,
}

impl Head {
    fn load(w: &mut HashMap<String, Array>, repo: &str) -> Result<Self> {
        Ok(Self {
            dense: Linear::load(w, repo, "classifier.dense")?,
            out_proj: Linear::load(w, repo, "classifier.out_proj")?,
        })
    }

    fn arrays(&self) -> Vec<&Array> {
        vec![&self.dense.wt, &self.dense.b, &self.out_proj.wt, &self.out_proj.b]
    }

    /// cls: (1, hidden) -> the logit, (1, 1).
    fn forward(&self, cls: &Array) -> mlx_rs::error::Result<Array> {
        self.out_proj.forward(&mlx_rs::ops::tanh(self.dense.forward(cls)?)?)
    }
}
