//! `maktaba-tinyasr`: hears stretches of sound and writes the words with their times.
//!
//! ```text
//! maktaba-tinyasr --model ar.tzf --vad silero_vad.onnx --lid tinylid.bin --lang ar [--threads N] [--beam N]
//! maktaba-tinyasr --version
//! ```
//!
//! The models are loaded once. Then, until its input ends, for each stretch:
//!
//! - in (stdin): the number of samples (u32, little-endian), then that many samples (f32,
//!   little-endian, 16 kHz mono, in [-1, 1]);
//! - out (stdout): lines of JSON, each flushed: `{"words":[[start,end,"text",join],...],"at":s}`
//!   as they are heard (`join`: written without a space before it; `at`: how far it has
//!   heard, s), then `{"end":s}`, the stretch's length. Times count from the stretch's start.
//!
//! A stretch whose number of samples has its highest bit set is a question instead: which
//! language is spoken in it (at most [`ASK_MAX`])? The answer is one line,
//! `{"language":"ar","p":0.98}`, or `{"language":null}` when nobody speaks in it.
//!
//! The first line, once the models are loaded, is `{"ready":<library version>}`. A problem is
//! one line on stderr and exit 1; a wrong command line, exit 2.

use std::fmt::Write as _;
use std::io::{self, BufWriter, Read, Write};
use std::process::ExitCode;

use tinyasr::{DEFAULT_BEAM, Models, SAMPLE_RATE, Transcription, Word, lid};

/// Samples read, and given to the recognizer, at once (10 s).
const CHUNK: usize = 10 * SAMPLE_RATE as usize;

/// The bit of a stretch's length that asks for its language.
const ASK: u32 = 1 << 31;
/// The longest stretch a question may have (samples): the identifier hears 30 s of speech.
const ASK_MAX: usize = 120 * SAMPLE_RATE as usize;

struct Args {
    model: String,
    vad: String,
    lid: String,
    lang: String,
    threads: usize,
    beam: usize,
}

fn parse(args: impl Iterator<Item = String>) -> Result<Args, String> {
    let mut a = Args {
        model: String::new(),
        vad: String::new(),
        lid: String::new(),
        lang: String::new(),
        threads: 1,
        beam: DEFAULT_BEAM,
    };
    let mut args = args;
    while let Some(k) = args.next() {
        let mut value = || args.next().ok_or(format!("{k} needs a value"));
        let number = |v: String| {
            v.parse::<usize>()
                .ok()
                .filter(|n| (1..=64).contains(n))
                .ok_or(format!("{k}: 1 to 64, not {v:?}"))
        };
        match k.as_str() {
            "--model" => a.model = value()?,
            "--vad" => a.vad = value()?,
            "--lid" => a.lid = value()?,
            "--lang" => a.lang = value()?,
            "--threads" => a.threads = number(value()?)?,
            "--beam" => a.beam = number(value()?)?,
            _ => return Err(format!("unknown option {k:?}")),
        }
    }
    for (name, v) in [("--model", &a.model), ("--vad", &a.vad), ("--lid", &a.lid), ("--lang", &a.lang)] {
        if v.is_empty() {
            return Err(format!("{name} is needed"));
        }
    }
    Ok(a)
}

/// Fills `buf`, or as much of it as the input has.
fn fill(input: &mut impl Read, buf: &mut [u8]) -> io::Result<usize> {
    let mut n = 0;
    while n < buf.len() {
        match input.read(&mut buf[n..]) {
            Ok(0) => break,
            Ok(k) => n += k,
            Err(e) if e.kind() == io::ErrorKind::Interrupted => {}
            Err(e) => return Err(e),
        }
    }
    Ok(n)
}

/// `s` as a JSON string.
fn quote(s: &str, out: &mut String) {
    out.push('"');
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            c if (c as u32) < 0x20 => {
                let _ = write!(out, "\\u{:04x}", c as u32);
            }
            c => out.push(c),
        }
    }
    out.push('"');
}

fn line(words: &[Word], at: f32) -> String {
    let mut o = String::from("{\"words\":[");
    for (i, w) in words.iter().enumerate() {
        if i > 0 {
            o.push(',');
        }
        let _ = write!(o, "[{:.3},{:.3},", w.start, w.end);
        quote(&w.text, &mut o);
        o.push_str(if w.join { ",true]" } else { ",false]" });
    }
    let _ = writeln!(o, "],\"at\":{at:.2}}}");
    o
}

/// Reads the next `n` samples into `pcm`.
fn samples(input: &mut impl Read, bytes: &mut [u8], n: usize, pcm: &mut Vec<f32>) -> Result<(), String> {
    let want = &mut bytes[..n * 4];
    if fill(input, want).map_err(|e| e.to_string())? < want.len() {
        return Err("the input ends inside a stretch".into());
    }
    // a sample that is no number would spread through the whole window
    pcm.extend(
        want.as_chunks::<4>()
            .0
            .iter()
            .map(|b| f32::from_le_bytes(*b))
            .map(|x| if x.is_finite() { x } else { 0.0 }),
    );
    Ok(())
}

fn language(heard: Option<(String, f32)>) -> String {
    let Some((lang, p)) = heard else {
        return "{\"language\":null}\n".into();
    };
    let mut o = String::from("{\"language\":");
    quote(&lang, &mut o);
    let _ = writeln!(o, ",\"p\":{p:.3}}}");
    o
}

/// Hears each stretch of `input` until it ends.
fn serve(models: &Models, lid: &lid::Model, a: &Args, input: &mut impl Read, out: &mut impl Write) -> Result<(), String> {
    let io = |e: io::Error| e.to_string();
    let mut bytes = vec![0u8; CHUNK * 4];
    let mut pcm: Vec<f32> = Vec::with_capacity(CHUNK);
    loop {
        let mut head = [0u8; 4];
        match fill(input, &mut head).map_err(io)? {
            0 => return Ok(()),
            4 => {}
            _ => return Err("the input ends inside a stretch's length".into()),
        }
        let head = u32::from_le_bytes(head);
        let total = (head & !ASK) as usize;
        if head & ASK != 0 {
            if total > ASK_MAX {
                return Err("a stretch to tell the language of is too long".into());
            }
            pcm.clear();
            while pcm.len() < total {
                let n = CHUNK.min(total - pcm.len());
                samples(input, &mut bytes, n, &mut pcm)?;
            }
            out.write_all(language(lid.detect(&pcm, &[])).as_bytes())
                .and_then(|()| out.flush())
                .map_err(io)?;
            continue;
        }
        let mut hearing = Transcription::new(models, &a.lang, a.beam)?;
        let mut left = total;
        while left > 0 {
            pcm.clear();
            samples(input, &mut bytes, left.min(CHUNK), &mut pcm)?;
            left -= pcm.len();
            hearing.push(&pcm);
            if left == 0 {
                hearing.finish();
            }
            while let Some(words) = hearing.next() {
                out.write_all(line(&words, hearing.position()).as_bytes())
                    .and_then(|()| out.flush())
                    .map_err(io)?;
            }
        }
        writeln!(out, "{{\"end\":{:.3}}}", total as f64 / f64::from(SAMPLE_RATE))
            .and_then(|()| out.flush())
            .map_err(io)?;
    }
}

fn run(a: &Args) -> Result<(), String> {
    let mut models = Models::load_file(&a.model, &a.vad).map_err(|e| format!("the model did not load: {e}"))?;
    models.set_threads(a.threads);
    let mut lid = lid::Model::from_file(&a.lid).map_err(|e| format!("the language model did not load: {e}"))?;
    let vad = std::fs::read(&a.vad).map_err(|e| format!("{}: {e}", a.vad))?;
    lid.set_vad(&vad).map_err(String::from)?;
    lid.set_threads(a.threads);
    Transcription::new(&models, &a.lang, a.beam)?; // the language, before any sound
    let mut out = BufWriter::new(io::stdout().lock());
    writeln!(out, "{{\"ready\":{}}}", tinyasr::version())
        .and_then(|()| out.flush())
        .map_err(|e| e.to_string())?;
    serve(&models, &lid, a, &mut io::stdin().lock(), &mut out)
}

fn main() -> ExitCode {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if args == ["--version"] {
        println!("maktaba-tinyasr {} (tinyasr {})", env!("CARGO_PKG_VERSION"), tinyasr::version());
        return ExitCode::SUCCESS;
    }
    match parse(args.into_iter()) {
        Err(e) => {
            eprintln!("maktaba-tinyasr: {e}");
            ExitCode::from(2)
        }
        Ok(a) => match run(&a) {
            Ok(()) => ExitCode::SUCCESS,
            Err(e) => {
                eprintln!("maktaba-tinyasr: {e}");
                ExitCode::FAILURE
            }
        },
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn args(s: &str) -> Result<Args, String> {
        parse(s.split_whitespace().map(String::from))
    }

    #[test]
    fn the_command_line_is_checked() {
        let a = args("--model m --vad v --lid l --lang ar --threads 4").unwrap();
        assert_eq!(
            (a.model.as_str(), a.vad.as_str(), a.lid.as_str(), a.lang.as_str(), a.threads, a.beam),
            ("m", "v", "l", "ar", 4, DEFAULT_BEAM)
        );
        for bad in [
            "--model m --vad v --lid l",
            "--model m --vad v --lang ar",
            "--model m --vad v --lid l --lang ar --threads 0",
            "--model",
            "--loud",
        ] {
            assert!(args(bad).is_err(), "{bad}");
        }
    }

    #[test]
    fn a_line_is_json() {
        let w = |text: &str, join| Word {
            text: text.into(),
            start: 0.5,
            end: 1.25,
            join,
        };
        assert_eq!(
            line(&[w("قال", false), w("\"\\\n", true)], 2.0),
            "{\"words\":[[0.500,1.250,\"قال\",false],[0.500,1.250,\"\\\"\\\\\\u000a\",true]],\"at\":2.00}\n"
        );
        assert_eq!(line(&[], 0.0), "{\"words\":[],\"at\":0.00}\n");
    }

    #[test]
    fn a_language_is_json() {
        assert_eq!(language(Some(("ar".into(), 0.98))), "{\"language\":\"ar\",\"p\":0.980}\n");
        assert_eq!(language(None), "{\"language\":null}\n");
    }

    #[test]
    fn a_short_read_is_filled() {
        struct Drip(Vec<u8>);
        impl Read for Drip {
            fn read(&mut self, b: &mut [u8]) -> io::Result<usize> {
                if self.0.is_empty() || b.is_empty() {
                    return Ok(0);
                }
                b[0] = self.0.remove(0);
                Ok(1)
            }
        }
        let mut buf = [0u8; 4];
        assert_eq!(fill(&mut Drip(vec![1, 2, 3, 4, 5]), &mut buf).unwrap(), 4);
        assert_eq!(buf, [1, 2, 3, 4]);
        assert_eq!(fill(&mut Drip(vec![1, 2]), &mut buf).unwrap(), 2);
    }
}
