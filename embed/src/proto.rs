//! The NDJSON protocol, a pure T: one request line in, one response line out.
//! No I/O, no clock, no env: main reads and writes the lines.

use serde::Serialize;
use serde_json::{Map, Value};

/// Request is one parsed stdin line.
#[derive(Debug, Clone, PartialEq)]
pub enum Request {
    Embed { texts: Vec<String> },
    Rerank { query: String, docs: Vec<String> },
}

/// Response is one stdout line before encoding; serde writes each variant as `{"<lowercase name>":..}`.
#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum Response {
    Vecs(Vec<Vec<f32>>),
    Scores(Vec<f32>),
    Error(String),
}

/// parse reads `{"op":"embed","texts":[..]}` or `{"op":"rerank","query":"..","docs":[..]}`.
/// Unknown extra fields are ignored; a refusal says what was wrong.
pub fn parse(line: &str) -> Result<Request, String> {
    let v: Value = serde_json::from_str(line).map_err(|e| format!("not JSON: {e}"))?;
    let obj = v.as_object().ok_or("not a JSON object")?;
    let op = match obj.get("op") {
        None => return Err("missing op (embed or rerank)".to_string()),
        Some(Value::String(s)) => s.as_str(),
        Some(_) => return Err("op must be a string (embed or rerank)".to_string()),
    };
    match op {
        "embed" => {
            let texts = strings(obj, "texts")?;
            if texts.is_empty() {
                return Err("texts is empty: give at least one text".to_string());
            }
            Ok(Request::Embed { texts })
        }
        "rerank" => {
            let query = match obj.get("query") {
                None => return Err("missing query".to_string()),
                Some(Value::String(s)) => s.clone(),
                Some(_) => return Err("query must be a string".to_string()),
            };
            let docs = strings(obj, "docs")?;
            Ok(Request::Rerank { query, docs })
        }
        other => Err(format!("unknown op {other:?} (embed or rerank)")),
    }
}

/// strings reads obj[key] as an array of strings.
fn strings(obj: &Map<String, Value>, key: &str) -> Result<Vec<String>, String> {
    let arr = match obj.get(key) {
        None => return Err(format!("missing {key}")),
        Some(Value::Array(a)) => a,
        Some(_) => return Err(format!("{key} must be an array of strings")),
    };
    arr.iter()
        .map(|x| {
            x.as_str()
                .map(str::to_string)
                .ok_or_else(|| format!("{key} must be an array of strings"))
        })
        .collect()
}

/// encode writes one line with no trailing newline: `{"vecs":..}`, `{"scores":..}` or `{"error":".."}`.
/// Floats are written as serde_json writes f32 (shortest round-trip; a non-finite one becomes null).
pub fn encode(r: &Response) -> String {
    serde_json::to_string(r).expect("a Response has no map keys and always encodes")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn s(v: &[&str]) -> Vec<String> {
        v.iter().map(|x| x.to_string()).collect()
    }

    struct ParseCase {
        name: &'static str,
        line: &'static str,
        /// Ok = the request; Err = a piece the refusal message must hold.
        want: Result<Request, &'static str>,
    }

    #[test]
    fn proto_parse_table() {
        let cases = vec![
            ParseCase {
                name: "embed",
                line: r#"{"op":"embed","texts":["alpha","beta"]}"#,
                want: Ok(Request::Embed {
                    texts: s(&["alpha", "beta"]),
                }),
            },
            ParseCase {
                name: "rerank",
                line: r#"{"op":"rerank","query":"where","docs":["here","there"]}"#,
                want: Ok(Request::Rerank {
                    query: "where".into(),
                    docs: s(&["here", "there"]),
                }),
            },
            ParseCase {
                name: "rerank with no docs is a call, not a refusal",
                line: r#"{"op":"rerank","query":"q","docs":[]}"#,
                want: Ok(Request::Rerank {
                    query: "q".into(),
                    docs: vec![],
                }),
            },
            ParseCase {
                name: "unicode text",
                line: r#"{"op":"embed","texts":["ąčęėįšųūž varlįtė","茶杯山雨"]}"#,
                want: Ok(Request::Embed {
                    texts: s(&["ąčęėįšųūž varlįtė", "茶杯山雨"]),
                }),
            },
            ParseCase {
                name: "escaped newline inside a text",
                line: r#"{"op":"embed","texts":["first\nsecond"]}"#,
                want: Ok(Request::Embed {
                    texts: vec!["first".to_string() + "\n" + "second"],
                }),
            },
            ParseCase {
                name: "extra field ignored",
                line: r#"{"op":"embed","texts":["x"],"id":7,"note":{"a":1}}"#,
                want: Ok(Request::Embed { texts: s(&["x"]) }),
            },
            ParseCase {
                name: "not JSON",
                line: "op=embed",
                want: Err("not JSON"),
            },
            ParseCase {
                name: "not an object",
                line: r#"["embed"]"#,
                want: Err("not a JSON object"),
            },
            ParseCase {
                name: "missing op",
                line: r#"{"texts":["x"]}"#,
                want: Err("missing op"),
            },
            ParseCase {
                name: "op not a string",
                line: r#"{"op":3}"#,
                want: Err("op must be a string"),
            },
            ParseCase {
                name: "unknown op",
                line: r#"{"op":"classify","texts":["x"]}"#,
                want: Err("unknown op \"classify\""),
            },
            ParseCase {
                name: "texts missing",
                line: r#"{"op":"embed"}"#,
                want: Err("missing texts"),
            },
            ParseCase {
                name: "texts not an array",
                line: r#"{"op":"embed","texts":"x"}"#,
                want: Err("texts must be an array of strings"),
            },
            ParseCase {
                name: "texts holds a number",
                line: r#"{"op":"embed","texts":["x",2]}"#,
                want: Err("texts must be an array of strings"),
            },
            ParseCase {
                name: "empty texts",
                line: r#"{"op":"embed","texts":[]}"#,
                want: Err("texts is empty"),
            },
            ParseCase {
                name: "missing query",
                line: r#"{"op":"rerank","docs":["d"]}"#,
                want: Err("missing query"),
            },
            ParseCase {
                name: "query not a string",
                line: r#"{"op":"rerank","query":1,"docs":["d"]}"#,
                want: Err("query must be a string"),
            },
            ParseCase {
                name: "docs missing",
                line: r#"{"op":"rerank","query":"q"}"#,
                want: Err("missing docs"),
            },
            ParseCase {
                name: "docs not an array of strings",
                line: r#"{"op":"rerank","query":"q","docs":[null]}"#,
                want: Err("docs must be an array of strings"),
            },
        ];
        for c in cases {
            let got = parse(c.line);
            match (&got, &c.want) {
                (Ok(g), Ok(w)) => assert_eq!(g, w, "{}", c.name),
                (Err(g), Err(w)) => assert!(
                    g.contains(w),
                    "{}: got error {:?}, want it to hold {:?}",
                    c.name,
                    g,
                    w
                ),
                _ => panic!("{}: got {:?}, want {:?}", c.name, got, c.want),
            }
        }
    }

    struct EncodeCase {
        name: &'static str,
        r: Response,
        want: &'static str,
    }

    #[test]
    fn proto_encode_table() {
        let cases = vec![
            EncodeCase {
                name: "vecs, f32 shortest round-trip",
                r: Response::Vecs(vec![vec![0.1, -1.5, 3.0], vec![]]),
                want: r#"{"vecs":[[0.1,-1.5,3.0],[]]}"#,
            },
            EncodeCase {
                name: "scores",
                r: Response::Scores(vec![0.25, 1.0, 0.0]),
                want: r#"{"scores":[0.25,1.0,0.0]}"#,
            },
            EncodeCase {
                name: "no scores",
                r: Response::Scores(vec![]),
                want: r#"{"scores":[]}"#,
            },
            EncodeCase {
                name: "error with a quote and a newline",
                r: Response::Error("bad \"op\"".to_string() + "\n" + "next"),
                want: r#"{"error":"bad \"op\"\nnext"}"#,
            },
            EncodeCase {
                name: "error with unicode",
                r: Response::Error("ąž 茶".into()),
                want: r#"{"error":"ąž 茶"}"#,
            },
        ];
        for c in cases {
            assert_eq!(encode(&c.r), c.want, "{}", c.name);
        }
    }
}
