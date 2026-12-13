//! candle backend (feature `candle`; feature `metal` adds Apple's GPU): bge-m3 dense vectors and
//! bge-reranker-v2-m3 scores, weights from the Hugging Face hub cache.
//!
//! The XLM-RoBERTa encoder is a local copy of candle-transformers' `xlm_roberta` forward. That one
//! makes position ids with a cumsum in the model dtype; in float16 (metal) integers above 2048 are not
//! exact, so long texts would get other positions than HF's `create_position_ids_from_input_ids`.
//! Here the position ids and the attention bias are made on the host, the HF way, and sent as tensors.

use std::time::Instant;

use anyhow::{anyhow, bail, Context, Result};
use candle_core::{DType, Device, Module, Tensor};
use candle_nn::{
    embedding, layer_norm, linear, ops::softmax_last_dim, Activation, Embedding, LayerNorm, Linear,
    VarBuilder,
};
use candle_transformers::models::xlm_roberta::Config;
use hf_hub::{split_id, HFClientSync, HFError};
use tokenizers::{
    EncodeInput, Tokenizer, TruncationDirection, TruncationParams, TruncationStrategy,
};

use crate::backend::{Backend, Opts};

const DEFAULT_EMBED_MODEL: &str = "BAAI/bge-m3";
const DEFAULT_RERANK_MODEL: &str = "BAAI/bge-reranker-v2-m3";

/// Loads both models on the device `o.device` names (cpu, metal with feature `metal`, cuda with feature `cuda`).
pub fn load(o: &Opts) -> Result<Box<dyn Backend>> {
    let device = match o.device.as_str() {
        "cpu" => Device::Cpu,
        "metal" => metal_device()?,
        "cuda" => cuda_device()?,
        other => bail!("candle: device {other:?} is not cpu, metal or cuda"),
    };
    // TEI serves both models in float16; on a GPU (metal, cuda) this backend does too. The cpu runs float32.
    let dtype = if device.is_metal() || device.is_cuda() {
        DType::F16
    } else {
        DType::F32
    };
    let hub = HFClientSync::new().context("candle: hf-hub client")?;
    // CHATLOG_ONLY=embed|rerank loads one model only (bench on a small GPU: one model per process).
    let only = std::env::var("CHATLOG_ONLY").unwrap_or_default();
    let embed = if only == "rerank" {
        None
    } else {
        Some(Model::load(&hub, name_or(&o.embed_model, DEFAULT_EMBED_MODEL), false, o.max_tokens, &device, dtype)?)
    };
    let rerank = if only == "embed" {
        None
    } else {
        Some(Model::load(&hub, name_or(&o.rerank_model, DEFAULT_RERANK_MODEL), true, o.max_tokens, &device, dtype)?)
    };
    Ok(Box::new(CandleBackend {
        device,
        dtype,
        batch_tokens: o.batch_tokens,
        embed,
        rerank,
    }))
}

#[cfg(feature = "metal")]
fn metal_device() -> Result<Device> {
    Ok(Device::new_metal(0)?)
}

#[cfg(not(feature = "metal"))]
fn metal_device() -> Result<Device> {
    bail!("candle: device metal needs a build with feature `metal`")
}

#[cfg(feature = "cuda")]
fn cuda_device() -> Result<Device> {
    Ok(Device::new_cuda(0)?)
}

#[cfg(not(feature = "cuda"))]
fn cuda_device() -> Result<Device> {
    bail!("candle: device cuda needs a build with feature `cuda`")
}

fn name_or<'a>(name: &'a str, default: &'a str) -> &'a str {
    if name.is_empty() {
        default
    } else {
        name
    }
}

struct CandleBackend {
    device: Device,
    dtype: DType,
    batch_tokens: usize,
    embed: Option<Model>,
    rerank: Option<Model>,
}

impl Backend for CandleBackend {
    fn embed(&mut self, texts: &[String]) -> Result<Vec<Vec<f32>>> {
        let m = self.embed.as_ref().context("embed model not loaded (CHATLOG_ONLY)")?;
        let inputs: Vec<&str> = texts.iter().map(String::as_str).collect();
        let rows = encode(&m.tokenizer, inputs)?;
        run_batched(&rows, self.batch_tokens, |batch| {
            let cls = m
                .cls(batch, &self.device, self.dtype)?
                .to_dtype(DType::F32)?;
            let norm = cls.sqr()?.sum_keepdim(1)?.sqrt()?;
            Ok(cls.broadcast_div(&norm)?.to_vec2::<f32>()?)
        })
    }

    fn rerank(&mut self, query: &str, docs: &[String]) -> Result<Vec<f32>> {
        let m = self.rerank.as_ref().context("rerank model not loaded (CHATLOG_ONLY)")?;
        let head = m
            .head
            .as_ref()
            .context("candle: the reranker has no classifier")?;
        let inputs: Vec<(&str, &str)> = docs.iter().map(|d| (query, d.as_str())).collect();
        let rows = encode(&m.tokenizer, inputs)?;
        run_batched(&rows, self.batch_tokens, |batch| {
            let cls = m.cls(batch, &self.device, self.dtype)?;
            let logits = head
                .forward(&cls.contiguous()?)?
                .to_dtype(DType::F32)?
                .flatten_all()?
                .to_vec1::<f32>()?;
            Ok(logits
                .into_iter()
                .map(|l| 1.0 / (1.0 + (-l).exp()))
                .collect())
        })
    }
}

/// Token ids per input (special tokens added, truncated as the tokenizer was set), unpadded.
fn encode<'s, E>(tokenizer: &Tokenizer, inputs: Vec<E>) -> Result<Vec<Vec<u32>>>
where
    E: Into<EncodeInput<'s>> + Send,
{
    let encodings = tokenizer
        .encode_batch(inputs, true)
        .map_err(|e| anyhow!("candle: tokenize: {e}"))?;
    Ok(encodings.iter().map(|e| e.get_ids().to_vec()).collect())
}

/// Runs `run` on each sub-batch of `split_batches` and puts the results back in input order.
fn run_batched<T>(
    rows: &[Vec<u32>],
    budget: usize,
    mut run: impl FnMut(&[&[u32]]) -> Result<Vec<T>>,
) -> Result<Vec<T>> {
    let lens: Vec<usize> = rows.iter().map(Vec::len).collect();
    let mut out: Vec<Option<T>> = (0..rows.len()).map(|_| None).collect();
    for batch in split_batches(&lens, budget) {
        let refs: Vec<&[u32]> = batch.iter().map(|&i| rows[i].as_slice()).collect();
        let results = run(&refs)?;
        if results.len() != batch.len() {
            bail!(
                "candle: a sub-batch of {} gave {} results",
                batch.len(),
                results.len()
            );
        }
        for (i, r) in batch.into_iter().zip(results) {
            out[i] = Some(r);
        }
    }
    out.into_iter()
        .collect::<Option<Vec<T>>>()
        .context("candle: an input fell out of every sub-batch")
}

/// Cuts a request into sub-batches of input indices: sorted by token length, longest first, each
/// sub-batch as large as keeps `len * longest <= budget`; a text longer than the budget goes alone.
fn split_batches(lens: &[usize], budget: usize) -> Vec<Vec<usize>> {
    let mut order: Vec<usize> = (0..lens.len()).collect();
    order.sort_by(|&a, &b| lens[b].cmp(&lens[a]).then(a.cmp(&b)));
    let mut out = Vec::new();
    let mut rest = &order[..];
    while let Some(&first) = rest.first() {
        // The first of the rest is the longest; at least one text per sub-batch.
        let take = (budget / lens[first].max(1)).clamp(1, rest.len());
        out.push(rest[..take].to_vec());
        rest = &rest[take..];
    }
    out
}

/// Right-pads rows to the longest with `pad`. Position ids follow HF's
/// `create_position_ids_from_input_ids`: pad + the count of non-pad tokens so far, pads stay at pad.
/// The attention bias is 0 on tokens and `neg` on pads.
fn pad_batch(rows: &[&[u32]], pad: u32, neg: f32) -> (Vec<u32>, Vec<u32>, Vec<f32>) {
    let t = rows.iter().map(|r| r.len()).max().unwrap_or(0);
    let n = rows.len() * t;
    let (mut ids, mut positions, mut bias) = (
        Vec::with_capacity(n),
        Vec::with_capacity(n),
        Vec::with_capacity(n),
    );
    for row in rows {
        let mut seen = 0;
        for j in 0..t {
            let id = row.get(j).copied().unwrap_or(pad);
            if id != pad {
                seen += 1;
                positions.push(pad + seen);
            } else {
                positions.push(pad);
            }
            ids.push(id);
            bias.push(if j < row.len() { 0.0 } else { neg });
        }
    }
    (ids, positions, bias)
}

/// The most negative value the attention bias may take in `dtype` (HF uses the dtype's minimum).
fn mask_min(dtype: DType) -> f32 {
    match dtype {
        DType::F16 => -65504.0,
        _ => f32::MIN,
    }
}

/// One loaded model: the encoder, its classifier when it is a reranker, and its tokenizer.
struct Model {
    encoder: Encoder,
    head: Option<Head>,
    tokenizer: Tokenizer,
    pad: u32,
}

impl Model {
    fn load(
        hub: &HFClientSync,
        repo: &str,
        classifier: bool,
        max_tokens: usize,
        device: &Device,
        dtype: DType,
    ) -> Result<Self> {
        let started = Instant::now();
        let (owner, name) = split_id(repo);
        let r = hub.model(owner, name);
        let fetch = |file: &str| {
            r.download_file()
                .filename(file)
                .send()
                .with_context(|| format!("candle: {repo}: download {file}"))
        };
        let cfg: Config = serde_json::from_slice(&std::fs::read(fetch("config.json")?)?)
            .with_context(|| format!("candle: {repo}: config.json"))?;
        let mut tokenizer = Tokenizer::from_file(fetch("tokenizer.json")?)
            .map_err(|e| anyhow!("candle: {repo}: tokenizer.json: {e}"))?;
        // bge-reranker-v2-m3 ships model.safetensors; bge-m3 ships only pytorch_model.bin.
        let (root, weights) = match r.download_file().filename("model.safetensors").send() {
            Ok(p) => (
                // SAFETY: the file is the hub cache's blob, not written while mapped.
                unsafe { VarBuilder::from_mmaped_safetensors(&[p], dtype, device)? },
                "model.safetensors",
            ),
            Err(HFError::EntryNotFound { .. }) => (
                VarBuilder::from_pth(fetch("pytorch_model.bin")?, dtype, device)?,
                "pytorch_model.bin",
            ),
            Err(e) => {
                return Err(e)
                    .with_context(|| format!("candle: {repo}: download model.safetensors"))
            }
        };
        let fetched = started.elapsed().as_secs_f64();

        // The weight names: a sequence classifier keeps the encoder under `roberta.`, a bare
        // encoder export may not.
        let vb = if root.contains_tensor("roberta.embeddings.word_embeddings.weight") {
            root.pp("roberta")
        } else if root.contains_tensor("embeddings.word_embeddings.weight") {
            root.clone()
        } else {
            bail!("candle: {repo}: {weights} has no embeddings.word_embeddings.weight, with or without roberta.");
        };
        let encoder = Encoder::load(&cfg, vb)?;
        let head = if classifier {
            Some(Head::load(&cfg, root.pp("classifier"))?)
        } else {
            None
        };

        let pad = tokenizer
            .token_to_id("<pad>")
            .with_context(|| format!("candle: {repo}: tokenizer has no <pad>"))?;
        if pad != cfg.pad_token_id {
            bail!(
                "candle: {repo}: tokenizer pad {pad} is not config pad_token_id {}",
                cfg.pad_token_id
            );
        }
        // Positions run pad+1 ..= max_position_embeddings-1, so that many tokens fit.
        let model_max = cfg.max_position_embeddings - cfg.pad_token_id as usize - 1;
        let max_length = if max_tokens == 0 {
            model_max
        } else {
            max_tokens.min(model_max)
        };
        tokenizer
            .with_truncation(Some(TruncationParams {
                direction: TruncationDirection::Right,
                max_length,
                strategy: TruncationStrategy::LongestFirst,
                stride: 0,
            }))
            .map_err(|e| anyhow!("candle: {repo}: truncation: {e}"))?;
        tokenizer.with_padding(None);
        eprintln!(
            "candle: {repo}: {weights} fetched in {fetched:.1}s, model built in {:.1}s ({device:?}, {dtype:?}, fused sdpa {}, max {max_length} tokens)",
            started.elapsed().as_secs_f64() - fetched,
            encoder.sdpa
        );
        Ok(Self {
            encoder,
            head,
            tokenizer,
            pad,
        })
    }

    /// The last hidden state of the first token (`<s>`, the CLS position) per row: (rows, hidden).
    fn cls(&self, rows: &[&[u32]], device: &Device, dtype: DType) -> Result<Tensor> {
        let b = rows.len();
        let t = rows.iter().map(|r| r.len()).max().unwrap_or(0);
        let (ids, positions, bias) = pad_batch(rows, self.pad, mask_min(dtype));
        let ids = Tensor::from_vec(ids, (b, t), device)?;
        let positions = Tensor::from_vec(positions, (b, t), device)?;
        let bias = Tensor::from_vec(bias, (b, 1, 1, t), device)?.to_dtype(dtype)?;
        let lens: Vec<usize> = rows.iter().map(|r| r.len()).collect();
        let hidden = device.with_context(|| self.encoder.forward(&ids, &positions, &bias, &lens))?;
        Ok(hidden.narrow(1, 0, 1)?.squeeze(1)?)
    }
}

/// XLM-RoBERTa encoder: embeddings, then `num_hidden_layers` post-norm transformer layers.
struct Encoder {
    word: Embedding,
    position: Embedding,
    /// Row 0 of token_type_embeddings: XLM-R has one token type, and HF passes zeros.
    token_type: Tensor,
    norm: LayerNorm,
    layers: Vec<Layer>,
    heads: usize,
    /// Metal's fused attention kernel (candle_nn::ops::sdpa) for a batch of one; CHATLOG_SDPA=off keeps the plain path.
    sdpa: bool,
}

impl Encoder {
    fn load(cfg: &Config, vb: VarBuilder) -> Result<Self> {
        let h = cfg.hidden_size;
        let e = vb.pp("embeddings");
        let layers = (0..cfg.num_hidden_layers)
            .map(|i| Layer::load(cfg, vb.pp(format!("encoder.layer.{i}"))))
            .collect::<Result<Vec<_>>>()?;
        Ok(Self {
            word: embedding(cfg.vocab_size, h, e.pp("word_embeddings"))?,
            position: embedding(cfg.max_position_embeddings, h, e.pp("position_embeddings"))?,
            token_type: e
                .pp("token_type_embeddings")
                .get((cfg.type_vocab_size, h), "weight")?
                .get(0)?,
            norm: layer_norm(h, cfg.layer_norm_eps, e.pp("LayerNorm"))?,
            layers,
            heads: cfg.num_attention_heads,
            sdpa: vb.device().is_metal() && std::env::var("CHATLOG_SDPA").map_or(true, |v| v != "off"),
        })
    }

    /// ids, positions: (b, t) u32; bias: (b, 1, 1, t). Returns the last hidden state (b, t, h).
    fn forward(&self, ids: &Tensor, positions: &Tensor, bias: &Tensor, lens: &[usize]) -> Result<Tensor> {
        let x = (self.word.forward(ids)? + self.position.forward(positions)?)?
            .broadcast_add(&self.token_type)?;
        let mut x = self.norm.forward(&x)?;
        for layer in &self.layers {
            x = layer.forward(&x, bias, self.heads, lens, self.sdpa)?;
        }
        Ok(x)
    }
}

struct Layer {
    query: Linear,
    key: Linear,
    value: Linear,
    attn_out: Linear,
    attn_norm: LayerNorm,
    intermediate: Linear,
    act: Activation,
    out: Linear,
    out_norm: LayerNorm,
}

impl Layer {
    fn load(cfg: &Config, vb: VarBuilder) -> Result<Self> {
        let (h, eps) = (cfg.hidden_size, cfg.layer_norm_eps);
        let a = vb.pp("attention");
        Ok(Self {
            query: linear(h, h, a.pp("self.query"))?,
            key: linear(h, h, a.pp("self.key"))?,
            value: linear(h, h, a.pp("self.value"))?,
            attn_out: linear(h, h, a.pp("output.dense"))?,
            attn_norm: layer_norm(h, eps, a.pp("output.LayerNorm"))?,
            intermediate: linear(h, cfg.intermediate_size, vb.pp("intermediate.dense"))?,
            act: cfg.hidden_act,
            out: linear(cfg.intermediate_size, h, vb.pp("output.dense"))?,
            out_norm: layer_norm(h, eps, vb.pp("output.LayerNorm"))?,
        })
    }

    fn forward(&self, x: &Tensor, bias: &Tensor, heads: usize, lens: &[usize], sdpa: bool) -> Result<Tensor> {
        let (b, t, h) = x.dims3()?;
        let d = h / heads;
        #[cfg(feature = "flash-attn")]
        let ctx = {
            // Flash attention takes (b, t, heads, d) f16 and no padding mask: each row runs on its own
            // real length (a pad token is never attended), the output is zero-padded back to t.
            let _ = bias;
            let split = |l: &Linear| -> Result<Tensor> { Ok(l.forward(x)?.reshape((b, t, heads, d))?) };
            let (q, k, v) = (split(&self.query)?, split(&self.key)?, split(&self.value)?);
            let scale = 1.0 / (d as f32).sqrt();
            let mut rows = Vec::with_capacity(b);
            for (i, &n) in lens.iter().enumerate() {
                let cut = |s: &Tensor| -> Result<Tensor> { Ok(s.narrow(0, i, 1)?.narrow(1, 0, n)?.contiguous()?) };
                let o = candle_flash_attn::flash_attn(&cut(&q)?, &cut(&k)?, &cut(&v)?, scale, false)?;
                rows.push(if n < t {
                    Tensor::cat(&[&o, &Tensor::zeros((1, t - n, heads, d), o.dtype(), o.device())?], 1)?
                } else {
                    o
                });
            }
            Tensor::cat(&rows, 0)?.reshape((b, t, h))?
        };
        #[cfg(not(feature = "flash-attn"))]
        let ctx = {
            let _ = lens;
            let split = |l: &Linear| -> Result<Tensor> {
                Ok(l.forward(x)?
                    .reshape((b, t, heads, d))?
                    .transpose(1, 2)?
                    .contiguous()?)
            };
            let (q, k, v) = (split(&self.query)?, split(&self.key)?, split(&self.value)?);
            if sdpa && b == 1 {
                // One sequence, no pad: no mask. (1, heads, t, 64) f16 is inside the kernel's supported head dims.
                let o = candle_nn::ops::sdpa(&q, &k, &v, None, false, 1.0 / (d as f32).sqrt(), 1.0)?;
                o.transpose(1, 2)?.contiguous()?.reshape((b, t, h))?
            } else {
                let scores = (q.matmul(&k.t()?)? * (1.0 / (d as f64).sqrt()))?.broadcast_add(bias)?;
                softmax_last_dim(&scores)?
                    .matmul(&v)?
                    .transpose(1, 2)?
                    .contiguous()?
                    .reshape((b, t, h))?
            }
        };
        let x = self
            .attn_norm
            .forward(&(self.attn_out.forward(&ctx)? + x)?)?;
        let y = self
            .out
            .forward(&self.act.forward(&self.intermediate.forward(&x)?)?)?;
        Ok(self.out_norm.forward(&(y + x)?)?)
    }
}

/// XLMRobertaClassificationHead: dense, tanh, out_proj to one logit.
struct Head {
    dense: Linear,
    out_proj: Linear,
}

impl Head {
    fn load(cfg: &Config, vb: VarBuilder) -> Result<Self> {
        let h = cfg.hidden_size;
        Ok(Self {
            dense: linear(h, h, vb.pp("dense"))?,
            out_proj: linear(h, 1, vb.pp("out_proj"))?,
        })
    }

    fn forward(&self, cls: &Tensor) -> Result<Tensor> {
        Ok(self.out_proj.forward(&self.dense.forward(cls)?.tanh()?)?)
    }
}

#[cfg(test)]
mod tests {
    use super::split_batches;

    #[test]
    fn split_batches_table() {
        let cases: &[(&[usize], usize, &[&[usize]])] = &[
            (&[], 100, &[]),
            (&[3, 5, 2], 100, &[&[1, 0, 2]]),
            (&[10, 10, 10], 20, &[&[0, 1], &[2]]),
            (&[50, 5, 5], 20, &[&[0], &[1, 2]]),
            (&[4, 8, 6, 2], 16, &[&[1, 2], &[0, 3]]),
            (&[7, 7], 0, &[&[0], &[1]]),
        ];
        for (lens, budget, want) in cases {
            let want: Vec<Vec<usize>> = want.iter().map(|b| b.to_vec()).collect();
            assert_eq!(
                split_batches(lens, *budget),
                want,
                "lens {lens:?} budget {budget}"
            );
        }
    }
}
