//! tv.maktaba.community.hamzalabs.title-check: after a library scan, counts the video titles
//! that still look like raw file names. It reads titles (library.read) and writes nothing:
//! the counts and a few examples are the job's summary.
//!
//! no_std: it imports maktaba:plugin only, never std's WASI (the home links none of it).
#![no_std]
extern crate alloc;
// wit-bindgen's generated code names `std`; without std, alloc has what it uses
extern crate alloc as std;

use alloc::format;
use alloc::string::{String, ToString};
use alloc::vec::Vec;
use serde_json::{json, Value};

wit_bindgen::generate!({ path: "wit", world: "plugin", std_feature });

use maktaba::plugin::types::SubjectKind;
use maktaba::plugin::{job, library, log};

#[global_allocator]
static ALLOC: dlmalloc::GlobalDlmalloc = dlmalloc::GlobalDlmalloc;

#[panic_handler]
fn panic(_: &core::panic::PanicInfo) -> ! {
    core::arch::wasm32::unreachable()
}

/// Pages of up to 100 titles: at most 20,000 videos are read in one job. Each page is one call,
/// and a home answers a burst of 200 calls before it limits their rate.
const MAX_PAGES: u32 = 200;
/// Examples kept for the job's summary.
const MAX_EXAMPLES: usize = 10;

const EXTENSIONS: [&str; 12] =
    [".mkv", ".mp4", ".avi", ".mov", ".webm", ".m4v", ".wmv", ".flv", ".ts", ".mpg", ".mpeg", ".3gp"];
const RELEASE_TAGS: [&str; 13] = [
    "480p", "720p", "1080p", "2160p", "x264", "x265", "h264", "h265", "hevc", "webrip", "bluray", "brrip", "hdtv",
];

/// The issues one title has, as stable words.
pub fn issues(title: &str) -> Vec<&'static str> {
    let mut out = Vec::new();
    let t = title.trim();
    if t.is_empty() {
        out.push("empty");
        return out;
    }
    let lower = t.to_ascii_lowercase();
    if EXTENSIONS.iter().any(|e| lower.ends_with(e) && lower.len() > e.len()) {
        out.push("extension");
    }
    // underscores, or dots between words with no space at all ("The.Film.2019"); initials
    // ("S.W.A.T."), dates and a trailing "..." are ordinary titles
    let parts: Vec<&str> = t.split('.').filter(|p| !p.is_empty()).collect();
    let words = parts.iter().filter(|p| p.chars().count() > 1 && p.chars().any(char::is_alphabetic)).count();
    if t.contains('_') || (!t.contains(' ') && parts.len() >= 3 && words >= 2) {
        out.push("separators");
    }
    // a tag stands alone or by a hyphen ("x265-GROUP"); "web-dl" is two words here
    let words: Vec<&str> = lower.split(|c: char| !c.is_ascii_alphanumeric()).collect();
    if words.iter().any(|w| RELEASE_TAGS.contains(w)) || words.windows(2).any(|w| w == ["web", "dl"]) {
        out.push("release_tags");
    }
    if title != t || title.contains("  ") {
        out.push("spacing");
    }
    out
}

struct P;

impl Guest for P {
    fn run(stage: String) -> Result<RunOutput, RunError> {
        if stage != "check_titles" {
            return Err(RunError { code: "unknown_stage".into(), message: format!("no stage {stage}") });
        }
        let subject = job::job_subject();
        if subject.kind != SubjectKind::Library {
            return Err(RunError { code: "bad_subject".into(), message: "check_titles runs on a library".into() });
        }
        let lib = subject.id;
        let mut videos: u64 = 0;
        let mut flagged: u64 = 0;
        let mut counts: [u64; 5] = [0; 5];
        const NAMES: [&str; 5] = ["empty", "extension", "separators", "release_tags", "spacing"];
        let mut examples: Vec<Value> = Vec::new();
        let mut page: u32 = 0;
        let mut truncated = false;
        loop {
            let text = library::list(&lib, "{}", page).map_err(|e| RunError {
                code: "library_list".into(),
                message: format!("{e:?}"),
            })?;
            let bad = |what: &str| RunError { code: "library_list".into(), message: format!("page {page}: {what}") };
            let v: Value = serde_json::from_str(&text).map_err(|_| bad("not JSON"))?;
            let items = v.get("items").and_then(Value::as_array).ok_or_else(|| bad("no items"))?;
            let more = v.get("more").and_then(Value::as_bool).ok_or_else(|| bad("no more field"))?;
            for it in items {
                let title = it.get("title").and_then(Value::as_str).unwrap_or("");
                let id = it.get("id").and_then(Value::as_str).unwrap_or("");
                videos += 1;
                let found = issues(title);
                if found.is_empty() {
                    continue;
                }
                flagged += 1;
                for f in &found {
                    if let Some(i) = NAMES.iter().position(|n| n == f) {
                        counts[i] += 1;
                    }
                }
                if examples.len() < MAX_EXAMPLES {
                    let short: String = title.chars().take(120).collect();
                    examples.push(json!({"id": id, "title": short, "issues": found}));
                }
            }
            page += 1;
            if !more {
                break;
            }
            if page >= MAX_PAGES {
                truncated = true;
                break;
            }
            job::progress((page.min(99)) as u8);
        }
        job::progress(100);
        let mut by_issue = serde_json::Map::new();
        for (i, n) in NAMES.iter().enumerate() {
            by_issue.insert(n.to_string(), json!(counts[i]));
        }
        let summary = json!({
            "videos": videos,
            "flagged": flagged,
            "by_issue": Value::Object(by_issue),
            "examples": examples,
            "truncated": truncated,
        });
        let fields = json!({"library": lib, "videos": videos, "flagged": flagged});
        log::write(log::Level::Info, "titles_checked", &fields.to_string());
        let hash = format!("v1-{videos}-{flagged}-{}", counts.iter().map(|c| c.to_string()).collect::<Vec<_>>().join("-"));
        Ok(RunOutput { output_hash: hash, summary: summary.to_string() })
    }
}

export!(P);

/// The canonical ABI's allocator (std provides it on wasm32-wasip2; without std, this does).
#[no_mangle]
unsafe extern "C" fn cabi_realloc(old_ptr: *mut u8, old_len: usize, align: usize, new_len: usize) -> *mut u8 {
    use alloc::alloc::{alloc, realloc, Layout};
    if new_len == 0 {
        return align as *mut u8;
    }
    let p = if old_len == 0 {
        alloc(Layout::from_size_align_unchecked(new_len, align))
    } else {
        realloc(old_ptr, Layout::from_size_align_unchecked(old_len, align), new_len)
    };
    if p.is_null() {
        core::arch::wasm32::unreachable()
    }
    p
}
