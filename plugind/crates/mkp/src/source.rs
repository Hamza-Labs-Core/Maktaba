//! `mkp source <project> <out.tar.zst>`: the source archive the store asks for with every
//! version (story 54.16 C10). The store rebuilds a Rust one with no network, so the archive
//! carries every dependency: `cargo vendor` puts them in its vendor/, and its
//! .cargo/config.toml names that folder in place of crates.io. The project itself is not
//! changed. A project that already vendors (a `[source.…]` in its .cargo/config.toml) goes in
//! as it is.
//!
//! The archive has regular files only, in a fixed order with fixed owners and times: the same
//! project makes the same bytes. Left out: what a build makes (target/, dist/, build/,
//! node_modules/, package/plugin.wasm, .mkplugin files, source archives), .git and `.env`
//! files, and signing keys (`*.key`).

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::process::Command;

/// The store's limit on a source archive.
const MAX: u64 = 200 << 20;
/// The runner's limit on what it unpacks to (store/check-runner/safe_extract.py).
const MAX_UNPACKED: u64 = 250 << 20;
const CONFIG: &str = ".cargo/config.toml";
/// Folders at the project's root that a build or an editor makes.
const SKIP_ROOT: [&str; 4] = ["target", "dist", "build", ".venv"];

type Files = BTreeMap<String, PathBuf>;

fn left_out(rel: &str, name: &str, is_dir: bool) -> bool {
    if is_dir {
        return SKIP_ROOT.contains(&rel) || [".git", "node_modules", "__pycache__"].contains(&name);
    }
    rel == "package/plugin.wasm"
        || name == ".DS_Store"
        || name.starts_with("._")
        || name == ".env"
        || name.starts_with(".env.")
        || [".mkplugin", ".tar.zst", ".tar.gz", ".key"].iter().any(|e| name.ends_with(e))
}

/// Every file under dir by its path in the archive; `all` keeps everything (vendor/, whose
/// files cargo checks one by one).
fn walk(dir: &Path, prefix: &str, all: bool, out: &mut Files) -> Result<(), String> {
    for e in std::fs::read_dir(dir).map_err(|e| format!("{}: {e}", dir.display()))? {
        let e = e.map_err(|e| e.to_string())?;
        let name =
            e.file_name().to_str().ok_or_else(|| format!("{}: not a UTF-8 name", e.path().display()))?.to_string();
        let rel = format!("{prefix}{name}");
        let ft = e.file_type().map_err(|e| e.to_string())?;
        if !all && left_out(&rel, &name, ft.is_dir()) {
            continue;
        }
        if ft.is_symlink() {
            return Err(format!("{}: a link (the store's runner takes regular files only)", e.path().display()));
        }
        if ft.is_dir() {
            // a project's own vendor/ is taken whole too
            walk(&e.path(), &format!("{rel}/"), all || rel == "vendor", out)?;
        } else if ft.is_file() {
            out.insert(rel, e.path());
        }
    }
    Ok(())
}

/// Whether a cargo config replaces a source, as `cargo vendor` asks for.
fn vendors(config: &str) -> bool {
    config.lines().any(|l| l.trim_start().starts_with("[source."))
}

/// Runs `cargo vendor` into dir; answers the config it prints, naming `vendor`.
fn vendor(project: &Path, dir: &Path) -> Result<String, String> {
    let out = Command::new("cargo")
        .current_dir(project)
        .args(["vendor", "--locked", "--versioned-dirs"])
        .arg(dir)
        .output()
        .map_err(|e| format!("cargo vendor: {e} (is Rust installed?)"))?;
    if !out.status.success() {
        return Err(format!("cargo vendor failed ({}):\n{}", out.status, String::from_utf8_lossy(&out.stderr)));
    }
    let text = String::from_utf8(out.stdout).map_err(|e| e.to_string())?;
    Ok(relative(&text))
}

/// The config with its vendored folder named as it is in the archive.
fn relative(printed: &str) -> String {
    printed
        .lines()
        .map(|l| if l.trim_start().starts_with("directory =") { "directory = \"vendor\"" } else { l })
        .collect::<Vec<_>>()
        .join("\n")
        + "\n"
}

pub fn source(project: &Path, out: &Path) -> Result<(), String> {
    if !project.join("package").join("manifest.toml").is_file() {
        return Err(format!("{}: no package/manifest.toml (a project from `mkp new`)", project.display()));
    }
    let rust = project.join("Cargo.toml").is_file();
    let config = std::fs::read_to_string(project.join(CONFIG)).unwrap_or_default();
    let mut files = Files::new();
    let mut config_text: Option<String> = None;
    let tmp = tempdir()?;
    if rust && !vendors(&config) {
        if !project.join("Cargo.lock").is_file() {
            return Err("no Cargo.lock: run `mkp build` first (the store builds with --locked)".into());
        }
        let v = tmp.0.join("vendor");
        let printed = vendor(project, &v)?;
        walk(project, "", false, &mut files)?;
        // a vendor/ of the project that its config does not use would mix with this one
        files.retain(|rel, _| !rel.starts_with("vendor/"));
        if v.is_dir() {
            walk(&v, "vendor/", true, &mut files)?;
            let own = if config.is_empty() { String::new() } else { format!("{}\n\n", config.trim_end()) };
            config_text = Some(format!(
                "{own}# added by `mkp source`: every dependency is in vendor/, for a build with no network\n{printed}"
            ));
        }
    } else {
        walk(project, "", false, &mut files)?;
    }
    if let Some(text) = config_text {
        let p = tmp.0.join("config.toml");
        std::fs::write(&p, text).map_err(|e| e.to_string())?;
        files.insert(CONFIG.into(), p);
    }
    let unpacked = write(&files, out)?;
    let size = std::fs::metadata(out).map(|m| m.len()).unwrap_or(0);
    if size > MAX || unpacked > MAX_UNPACKED {
        let _ = std::fs::remove_file(out);
        return Err(format!("the archive is {size} bytes ({unpacked} unpacked): at most 200 MB, 250 MB unpacked"));
    }
    println!("{} ({} files, {size} bytes)", out.display(), files.len());
    Ok(())
}

/// The tar + zstd of files; answers their total size.
fn write(files: &Files, out: &Path) -> Result<u64, String> {
    // read before the file is made: an archive written inside the project never holds itself
    let f = std::fs::File::create(out).map_err(|e| format!("{}: {e}", out.display()))?;
    let enc = zstd::stream::write::Encoder::new(std::io::BufWriter::new(f), 10).map_err(|e| e.to_string())?;
    let mut tar = tar::Builder::new(enc);
    let mut total = 0;
    for (rel, path) in files {
        let body = std::fs::read(path).map_err(|e| format!("{}: {e}", path.display()))?;
        total += body.len() as u64;
        // a GNU header: a vendored path can be longer than ustar holds
        let mut h = tar::Header::new_gnu();
        h.set_size(body.len() as u64);
        h.set_mode(if rel.ends_with(".sh") { 0o755 } else { 0o644 });
        h.set_mtime(0);
        h.set_uid(0);
        h.set_gid(0);
        h.set_entry_type(tar::EntryType::Regular);
        tar.append_data(&mut h, rel, body.as_slice()).map_err(|e| format!("{rel}: {e}"))?;
    }
    let enc = tar.into_inner().map_err(|e| e.to_string())?;
    enc.finish().map_err(|e| e.to_string())?;
    Ok(total)
}

/// A folder removed when dropped.
struct Tmp(PathBuf);
impl Drop for Tmp {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

fn tempdir() -> Result<Tmp, String> {
    let nanos =
        std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_nanos()).unwrap_or_default();
    let p = std::env::temp_dir().join(format!("mkp-source-{}-{nanos}", std::process::id()));
    std::fs::create_dir_all(&p).map_err(|e| format!("{}: {e}", p.display()))?;
    Ok(Tmp(p))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn what_a_build_makes_and_secrets_are_left_out() {
        for (rel, name) in [
            ("package/plugin.wasm", "plugin.wasm"),
            ("out.mkplugin", "out.mkplugin"),
            ("x-source.tar.zst", "x-source.tar.zst"),
            (".env", ".env"),
            ("keys/ab.key", "ab.key"),
        ] {
            assert!(left_out(rel, name, false), "{rel}");
        }
        assert!(left_out("target", "target", true));
        // only the root's: a module may be named so
        assert!(!left_out("src/target", "target", true));
        assert!(!left_out(".cargo/config.toml", "config.toml", false));
        assert!(!left_out("fixtures/a.json", "a.json", false));
    }

    #[test]
    fn the_vendored_folder_is_named_as_in_the_archive() {
        let printed = "[source.crates-io]\nreplace-with = \"vendored-sources\"\n\n[source.vendored-sources]\ndirectory = \"/tmp/x/vendor\"\n";
        let c = relative(printed);
        assert!(c.contains("directory = \"vendor\"") && !c.contains("/tmp"), "{c}");
        assert!(vendors(&c));
        assert!(!vendors("[target.wasm32-wasip2]\nrustflags = []\n"));
    }
}
