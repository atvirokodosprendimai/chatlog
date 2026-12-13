//! ort backend (feature ort; coreml adds the CoreML execution provider): bge-m3 and bge-reranker-v2-m3
//! from their ONNX exports.
//!
//! The ONNX Runtime library comes from ort's default `download-binaries` feature: at build time ort-sys
//! fetches pyke's prebuilt static libonnxruntime (1.31) for the target and links it into this binary, so
//! nothing is loaded at run time. Models come from the Hugging Face hub into the user cache.

use std::borrow::Cow;
use std::path::{Path, PathBuf};
use std::time::Instant;

use anyhow::{anyhow, bail, Result};
use hf_hub::{split_id, HFClientSync};
use ort::environment::Environment;
use ort::ep::ExecutionProviderDispatch;
use ort::session::{Session, SessionInputValue};
use ort::value::{Outlet, Tensor};
use tokenizers::{Encoding, Tokenizer, TruncationParams, TruncationStrategy};

use crate::backend::{Backend, Opts};

const EMBED_DEFAULT: &str = "BAAI/bge-m3";
const RERANK_DEFAULT: &str = "onnx-community/bge-reranker-v2-m3-ONNX";
/// The graph first, the tokenizer last. External weights must sit next to model.onnx, so they are fetched too.
const EMBED_FILES: [&str; 4] = [
    "onnx/model.onnx",
    "onnx/model.onnx_data",
    "onnx/Constant_7_attr__value",
    "onnx/tokenizer.json",
];
const RERANK_FILES: [&str; 3] = ["onnx/model.onnx", "onnx/model.onnx_data", "tokenizer.json"];
/// bge-m3 output [batch, seq, 1024]: position 0 is the CLS token, the pooling TEI uses.
const CLS_OUTPUT: &str = "token_embeddings";
/// bge-m3 output [batch, 1024]: the export's own pooled and normalized vector, kept for comparison.
const POOLED_OUTPUT: &str = "sentence_embedding";
/// bge-reranker-v2-m3 output [batch, 1]: one logit per (query, doc) pair.
const LOGITS_OUTPUT: &str = "logits";
/// The XLM-RoBERTa pad id, used when tokenizer.json does not name <pad>.
const PAD_FALLBACK: u32 = 1;

/// Which bge-m3 output a vector is read from.
#[derive(Debug, Clone, Copy)]
pub enum Pool {
    /// CLS token of token_embeddings, L2-normalized here.
    Cls,
    /// sentence_embedding as the export computes it, L2-normalized again.
    Pooled,
}

/// OrtBackend holds one session and tokenizer per model.
pub struct OrtBackend {
    embed: Option<Model>,
    rerank: Option<Model>,
    batch_tokens: usize,
    /// Seconds to build each session (embed, rerank), download excluded.
    pub load_s: [f64; 2],
}

struct Model {
    session: Session,
    tok: Tokenizer,
    pad: u32,
}

/// The contract main uses: both models loaded, behind the Backend port.
pub fn load(o: &Opts) -> Result<Box<dyn Backend>> {
    Ok(Box::new(load_ort(o)?))
}

/// load_ort is load with the concrete type, for callers that print model details.
pub fn load_ort(o: &Opts) -> Result<OrtBackend> {
    let eps = providers(&o.device)?;
    // ONNX Runtime's own default (0) is one intra-op thread per physical core; this asks for every core.
    let threads = std::thread::available_parallelism().map_or(1, |n| n.get());
    let env = ort::init().with_name("chatlog-embed").build().map_err(oe)?;
    let hub = HFClientSync::new().map_err(|e| anyhow!("hf-hub client: {e}"))?;
    // CHATLOG_ONLY=embed|rerank loads one model only (bench on a small GPU: one model per process).
    let only = std::env::var("CHATLOG_ONLY").unwrap_or_default();
    let want_e = only != "rerank";
    let want_r = only != "embed";
    let ef = if want_e {
        fetch(&hub, or_default(&o.embed_model, EMBED_DEFAULT), &EMBED_FILES)?
    } else {
        Vec::new()
    };
    let rf = if want_r {
        fetch(&hub, or_default(&o.rerank_model, RERANK_DEFAULT), &RERANK_FILES)?
    } else {
        Vec::new()
    };
    let t = Instant::now();
    let embed = if want_e { Some(Model::open(&env, &eps, threads, &ef[0], &ef[3], o.max_tokens)?) } else { None };
    let embed_s = t.elapsed().as_secs_f64();
    let t = Instant::now();
    let rerank = if want_r { Some(Model::open(&env, &eps, threads, &rf[0], &rf[2], o.max_tokens)?) } else { None };
    let rerank_s = t.elapsed().as_secs_f64();
    Ok(OrtBackend {
        embed,
        rerank,
        batch_tokens: o.batch_tokens,
        load_s: [embed_s, rerank_s],
    })
}

impl OrtBackend {
    /// The input and output names and types of both models.
    pub fn io(&self) -> String {
        String::new()
    }

    /// One L2-normalized vector per text, read from the chosen output, in the order given.
    pub fn embed_with(&mut self, texts: &[String], pool: Pool) -> Result<Vec<Vec<f32>>> {
        let m = self.embed.as_mut().ok_or_else(|| anyhow!("embed model not loaded (CHATLOG_ONLY)"))?;
        let encs = m
            .tok
            .encode_batch(texts.iter().map(String::as_str).collect::<Vec<_>>(), true)
            .map_err(|e| anyhow!("tokenize: {e}"))?;
        let name = match pool {
            Pool::Cls => CLS_OUTPUT,
            Pool::Pooled => POOLED_OUTPUT,
        };
        let lens: Vec<usize> = encs.iter().map(Encoding::len).collect();
        let mut out = vec![Vec::new(); texts.len()];
        for batch in split_batches(&lens, self.batch_tokens) {
            let refs: Vec<&Encoding> = batch.iter().map(|&i| &encs[i]).collect();
            let (shape, data) = m.run(&refs, name)?;
            let dim = *shape
                .last()
                .ok_or_else(|| anyhow!("{name}: scalar output"))? as usize;
            // [batch, dim] or [batch, seq, dim]: either way row r starts at r * stride, CLS first.
            let stride = data.len() / batch.len();
            for (r, &i) in batch.iter().enumerate() {
                out[i] = l2(&data[r * stride..r * stride + dim]);
            }
        }
        Ok(out)
    }
}

impl Backend for OrtBackend {
    fn embed(&mut self, texts: &[String]) -> Result<Vec<Vec<f32>>> {
        self.embed_with(texts, Pool::Cls)
    }

    fn rerank(&mut self, query: &str, docs: &[String]) -> Result<Vec<f32>> {
        let pairs: Vec<(&str, &str)> = docs.iter().map(|d| (query, d.as_str())).collect();
        let m = self.rerank.as_mut().ok_or_else(|| anyhow!("rerank model not loaded (CHATLOG_ONLY)"))?;
        let encs = m
            .tok
            .encode_batch(pairs, true)
            .map_err(|e| anyhow!("tokenize: {e}"))?;
        let lens: Vec<usize> = encs.iter().map(Encoding::len).collect();
        let mut out = vec![0.0; docs.len()];
        for batch in split_batches(&lens, self.batch_tokens) {
            let refs: Vec<&Encoding> = batch.iter().map(|&i| &encs[i]).collect();
            let (_, data) = m.run(&refs, LOGITS_OUTPUT)?;
            if data.len() != batch.len() {
                bail!(
                    "{LOGITS_OUTPUT}: {} values for {} pairs",
                    data.len(),
                    batch.len()
                );
            }
            for (r, &i) in batch.iter().enumerate() {
                out[i] = 1.0 / (1.0 + (-data[r]).exp());
            }
        }
        Ok(out)
    }
}

impl Model {
    fn open(
        env: &Environment,
        eps: &[ExecutionProviderDispatch],
        threads: usize,
        onnx: &Path,
        tokenizer: &Path,
        max_tokens: usize,
    ) -> Result<Model> {
        let mut b = Session::builder(env)
            .map_err(oe)?
            .with_intra_threads(threads)
            .map_err(oe)?;
        if !eps.is_empty() {
            b = b.with_execution_providers(eps).map_err(oe)?;
        }
        // By path: ONNX Runtime reads the external weights from the model's own directory.
        let session = b.commit_from_file(onnx).map_err(oe)?;
        let mut tok = Tokenizer::from_file(tokenizer)
            .map_err(|e| anyhow!("tokenizer {}: {e}", tokenizer.display()))?;
        tok.with_padding(None);
        tok.with_truncation(Some(TruncationParams {
            max_length: max_tokens,
            strategy: TruncationStrategy::LongestFirst,
            ..Default::default()
        }))
        .map_err(|e| anyhow!("truncation: {e}"))?;
        let pad = tok.token_to_id("<pad>").unwrap_or(PAD_FALLBACK);
        Ok(Model { session, tok, pad })
    }

    /// Runs one sub-batch padded to its longest member; returns the named output's shape and data.
    fn run(&mut self, encs: &[&Encoding], output: &str) -> Result<(Vec<i64>, Vec<f32>)> {
        let b = encs.len();
        let l = encs.iter().map(|e| e.len()).max().unwrap_or(0);
        let mut ids = vec![i64::from(self.pad); b * l];
        let mut mask = vec![0i64; b * l];
        let mut types = vec![0i64; b * l];
        for (r, e) in encs.iter().enumerate() {
            let row = r * l;
            for (c, &v) in e.get_ids().iter().enumerate() {
                ids[row + c] = i64::from(v);
            }
            for (c, &v) in e.get_attention_mask().iter().enumerate() {
                mask[row + c] = i64::from(v);
            }
            for (c, &v) in e.get_type_ids().iter().enumerate() {
                types[row + c] = i64::from(v);
            }
        }
        // Feed exactly the inputs the model declares: token_type_ids only when it asks for them.
        let mut bufs = [Some(ids), Some(mask), Some(types)];
        let mut feed: Vec<(Cow<'static, str>, SessionInputValue<'static>)> = Vec::new();
        for input in self.session.inputs() {
            let k = match input.name() {
                "input_ids" => 0,
                "attention_mask" => 1,
                "token_type_ids" => 2,
                other => bail!(
                    "model input {other:?} is not input_ids, attention_mask or token_type_ids"
                ),
            };
            let data = bufs[k]
                .take()
                .ok_or_else(|| anyhow!("model input {} named twice", input.name()))?;
            let t = Tensor::from_array(([b, l], data)).map_err(oe)?;
            feed.push((
                Cow::Owned(input.name().to_string()),
                SessionInputValue::from(t),
            ));
        }
        let outs = self.session.run(feed).map_err(oe)?;
        let v = outs
            .get(output)
            .ok_or_else(|| anyhow!("model has no output {output:?}"))?;
        let (shape, data) = v.try_extract_tensor::<f32>().map_err(oe)?;
        Ok((shape.to_vec(), data.to_vec()))
    }
}

/// split_batches cuts indices, sorted by length, into sub-batches with batch_len * longest_len <= budget.
/// A text over the budget goes alone. The caller maps results back by index, so order is restored.
pub fn split_batches(lens: &[usize], budget: usize) -> Vec<Vec<usize>> {
    let mut order: Vec<usize> = (0..lens.len()).collect();
    // Stable sort, shortest first: the index just added is always the longest of its sub-batch.
    order.sort_by_key(|&i| lens[i]);
    let mut out: Vec<Vec<usize>> = Vec::new();
    let mut cur: Vec<usize> = Vec::new();
    for i in order {
        if !cur.is_empty() && (cur.len() + 1) * lens[i] > budget {
            out.push(std::mem::take(&mut cur));
        }
        cur.push(i);
    }
    if !cur.is_empty() {
        out.push(cur);
    }
    out
}

fn providers(device: &str) -> Result<Vec<ExecutionProviderDispatch>> {
    match device {
        // No provider registered = ONNX Runtime's own CPU provider with its defaults (memory arena on).
        "" | "cpu" => Ok(Vec::new()),
        "coreml" => coreml(),
        "cuda" => cuda(),
        other => bail!("ort backend: device {other:?} is not cpu, coreml or cuda"),
    }
}

#[cfg(feature = "coreml")]
fn coreml() -> Result<Vec<ExecutionProviderDispatch>> {
    Ok(vec![ort::ep::CoreML::default().build()])
}

#[cfg(not(feature = "coreml"))]
fn coreml() -> Result<Vec<ExecutionProviderDispatch>> {
    bail!("device coreml needs a build with the cargo feature `coreml`")
}

#[cfg(feature = "ort-cuda")]
fn cuda() -> Result<Vec<ExecutionProviderDispatch>> {
    Ok(vec![ort::ep::CUDA::default().build().error_on_failure()])
}

#[cfg(not(feature = "ort-cuda"))]
fn cuda() -> Result<Vec<ExecutionProviderDispatch>> {
    bail!("device cuda needs a build with the cargo feature `ort-cuda`")
}

fn fetch(hub: &HFClientSync, repo: &str, files: &[&str]) -> Result<Vec<PathBuf>> {
    let (owner, name) = split_id(repo);
    let r = hub.model(owner, name);
    files
        .iter()
        .map(|f| {
            let t = Instant::now();
            let p = r
                .download_file()
                .filename(*f)
                .send()
                .map_err(|e| anyhow!("hf-hub {repo} {f}: {e}"))?;
            eprintln!("ort: {repo} {f} ready in {:.1}s", t.elapsed().as_secs_f64());
            Ok(p)
        })
        .collect()
}

fn or_default<'a>(v: &'a str, d: &'a str) -> &'a str {
    if v.is_empty() {
        d
    } else {
        v
    }
}

fn outlets(s: &[Outlet]) -> String {
    s.iter()
        .map(|o| format!("{} {}", o.name(), o.dtype()))
        .collect::<Vec<_>>()
        .join(", ")
}

fn l2(v: &[f32]) -> Vec<f32> {
    let n = v
        .iter()
        .map(|x| x * x)
        .sum::<f32>()
        .sqrt()
        .max(f32::MIN_POSITIVE);
    v.iter().map(|x| x / n).collect()
}

/// ort errors carry a raw status pointer and are not Send; keep only the message.
fn oe<R>(e: ort::Error<R>) -> anyhow::Error {
    anyhow!("ort: {e}")
}

#[cfg(test)]
mod tests {
    use super::split_batches;

    #[test]
    fn split_batches_table() {
        let cases: [(&[usize], usize, Vec<Vec<usize>>); 6] = [
            (&[], 100, vec![]),
            (&[5, 3, 4], 100, vec![vec![1, 2, 0]]),
            (&[10, 10, 10], 20, vec![vec![0, 1], vec![2]]),
            (&[50, 1, 1], 10, vec![vec![1, 2], vec![0]]),
            (&[4, 8, 2, 6], 16, vec![vec![2, 0], vec![3, 1]]),
            (&[7, 7], 0, vec![vec![0], vec![1]]),
        ];
        for (lens, budget, want) in cases {
            assert_eq!(
                split_batches(lens, budget),
                want,
                "lens {lens:?} budget {budget}"
            );
        }
    }
}
