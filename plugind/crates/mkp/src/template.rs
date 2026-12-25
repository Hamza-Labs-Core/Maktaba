//! `mkp new rust|python|js`: a plugin project from a template (story 54.12 §2).
//!
//! - Rust: no_std (Rust std on wasm32-wasip2 imports stdin and the terminal, which the host
//!   never links: #683), with wit-bindgen from the WIT the SDK ships beside it, a Cargo.lock,
//!   and the Rust release the store rebuilds with (rust-toolchain.toml: the one place it is
//!   written, which store/check-runner/rust-version.sh reads).
//! - Python (componentize-py), JavaScript (jco componentize) and Go (TinyGo): `mkp build`
//!   makes the component, against a world narrowed to the manifest (crate::world), with WASI
//!   stubbed (Python), turned off (JS) or never linked (Go's wasm-unknown target), so it
//!   imports only what the home links.

use std::path::Path;

const LIB_RS: &str = include_str!("../template/rust/src/lib.rs");
const CARGO_TOML: &str = include_str!("../template/rust/Cargo.toml.in");
const MANIFEST: &str = include_str!("../template/rust/package/manifest.toml.in");
const EN: &str = include_str!("../template/rust/package/i18n/en.json");
const AR: &str = include_str!("../template/rust/package/i18n/ar.json");
const README: &str = include_str!("../template/rust/README.md.in");
const TOOLCHAIN: &str = include_str!("../template/rust/rust-toolchain.toml");
const CARGO_CONFIG: &str = include_str!("../template/rust/cargo-config.toml");
const CARGO_LOCK: &str = include_str!("../template/rust/Cargo.lock.in");
const GITIGNORE: &str = include_str!("../template/rust/gitignore");
const FIXTURES: &str = include_str!("../template/rust/fixtures/library.json");
const WIT: &str = crate::world::WIT;
const PY_APP: &str = include_str!("../template/python/app.py");
const PY_README: &str = include_str!("../template/python/README.md.in");
const JS_PLUGIN: &str = include_str!("../template/js/plugin.js");
const JS_README: &str = include_str!("../template/js/README.md.in");
const GO_MAIN: &str = include_str!("../template/go/main.go.in");
const GO_REALLOC: &str = include_str!("../template/go/realloc.go");
const GO_MOD: &str = include_str!("../template/go/go.mod.in");
const GO_README: &str = include_str!("../template/go/README.md.in");

/// The names of the lock's packages, in its order.
fn locked(lock: &str) -> impl Iterator<Item = &str> {
    lock.lines().filter_map(|l| l.strip_prefix("name = \"")?.strip_suffix('"'))
}

/// The project's crate name, from the id's last label. A name one of the dependencies has
/// (`log`) would change how the lock names both, and one that starts with a digit is no crate
/// name: each takes a `plugin` beside it.
fn crate_name(id: &str) -> String {
    let name = id.rsplit('.').next().unwrap_or("plugin").replace('-', "_");
    if name.starts_with(|c: char| c.is_ascii_digit()) {
        return format!("plugin_{name}");
    }
    if locked(CARGO_LOCK).any(|n| n.replace('-', "_") == name) {
        return format!("{name}_plugin");
    }
    name
}

/// The template's Cargo.lock with the project's own package where cargo sorts it: any other
/// order is a lock `cargo build --locked` (the store's) says needs an update.
fn lock_with(name: &str) -> String {
    let own = format!(
        "[[package]]\nname = \"{name}\"\nversion = \"0.1.0\"\ndependencies = [\n \"dlmalloc\",\n \"wit-bindgen\",\n]\n"
    );
    let mut parts = CARGO_LOCK.split("\n[[package]]\n");
    let head = parts.next().unwrap_or_default().trim_end();
    let mut packages: Vec<String> = parts.map(|p| format!("[[package]]\n{}\n", p.trim_end())).collect();
    let at = packages.iter().position(|p| locked(p).next().is_some_and(|n| n > name)).unwrap_or(packages.len());
    packages.insert(at, own);
    format!("{head}\n\n{}", packages.join("\n"))
}

pub fn new_rust(id: &str, dir: &Path) -> Result<(), String> {
    if !maktaba_plugin_manifest::valid_id(id) {
        return Err(format!("{id:?} is not a plugin id (reverse DNS, at least three labels: dev.example.hello)"));
    }
    if dir.exists() {
        return Err(format!("{} exists", dir.display()));
    }
    let crate_name = crate_name(id);
    let fill = |s: &str| s.replace("{{id}}", id).replace("{{crate}}", &crate_name);
    let files: [(&str, String); 12] = [
        ("Cargo.toml", fill(CARGO_TOML)),
        ("Cargo.lock", lock_with(&crate_name)),
        ("rust-toolchain.toml", TOOLCHAIN.to_string()),
        (".cargo/config.toml", CARGO_CONFIG.to_string()),
        (".gitignore", GITIGNORE.to_string()),
        ("fixtures/library.json", FIXTURES.to_string()),
        ("src/lib.rs", fill(LIB_RS)),
        ("wit/maktaba-plugin.wit", WIT.to_string()),
        ("package/manifest.toml", fill(MANIFEST)),
        ("package/i18n/en.json", EN.to_string()),
        ("package/i18n/ar.json", AR.to_string()),
        ("README.md", fill(README)),
    ];
    for (rel, body) in files {
        let p = dir.join(rel);
        std::fs::create_dir_all(p.parent().unwrap()).map_err(|e| e.to_string())?;
        std::fs::write(&p, body).map_err(|e| format!("{}: {e}", p.display()))?;
    }
    println!("{}: a Rust plugin {id}; see its README.md", dir.display());
    Ok(())
}

/// A project for `lang` (python, js, go): its source, the package and README, and its world
/// narrowed to the template's manifest. A Go module is named by the plugin id.
pub fn new_lang(lang: &str, id: &str, dir: &Path) -> Result<(), String> {
    if !maktaba_plugin_manifest::valid_id(id) {
        return Err(format!("{id:?} is not a plugin id (reverse DNS, at least three labels: dev.example.hello)"));
    }
    if dir.exists() {
        return Err(format!("{} exists", dir.display()));
    }
    let fill = |s: &str| s.replace("{{id}}", id).replace("{{module}}", id);
    let (sources, readme, name): (Vec<(&str, &str)>, &str, &str) = match lang {
        "python" => (vec![("app.py", PY_APP)], PY_README, "Python"),
        "js" => (vec![("plugin.js", JS_PLUGIN)], JS_README, "JavaScript"),
        "go" => (vec![("main.go", GO_MAIN), ("realloc.go", GO_REALLOC), ("go.mod", GO_MOD)], GO_README, "Go"),
        other => return Err(format!("no template for {other:?} (rust, python, js, go)")),
    };
    let mut files: Vec<(&str, String)> = sources.into_iter().map(|(rel, body)| (rel, fill(body))).collect();
    files.extend([
        ("package/manifest.toml", fill(MANIFEST)),
        ("package/i18n/en.json", EN.to_string()),
        ("package/i18n/ar.json", AR.to_string()),
        ("README.md", fill(readme)),
    ]);
    for (rel, body) in files {
        let p = dir.join(rel);
        std::fs::create_dir_all(p.parent().unwrap()).map_err(|e| e.to_string())?;
        std::fs::write(&p, body).map_err(|e| format!("{}: {e}", p.display()))?;
    }
    crate::world::write(dir)?;
    println!("{}: a {name} plugin {id}; see its README.md", dir.display());
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_lock_keeps_cargo_s_order_with_the_project_in_it() {
        for name in ["aaa", "hello", "title_check", "zzz"] {
            let lock = lock_with(name);
            let names: Vec<&str> = locked(&lock).collect();
            assert!(names.contains(&name));
            assert!(names.is_sorted(), "{names:?}");
            assert_eq!(names.len(), locked(CARGO_LOCK).count() + 1);
        }
    }

    #[test]
    fn a_crate_name_never_meets_a_dependency_s() {
        assert_eq!(crate_name("dev.example.silence-chapters"), "silence_chapters");
        assert_eq!(crate_name("dev.example.log"), "log_plugin");
        assert_eq!(crate_name("dev.example.3d"), "plugin_3d");
    }
}
