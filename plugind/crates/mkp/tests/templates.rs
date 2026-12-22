//! The Python and JavaScript templates end to end (story 54.12 T01, T05): `mkp new`,
//! `mkp build` (the toolchain, the narrowed world, the home's checks), `mkp test` in the
//! harness, and the Python package's size. They need componentize-py and jco: run with
//! MKP_TEST_TOOLCHAINS=1 (CI's SDK templates step installs both; MKP_COMPONENTIZE_PY and
//! MKP_JCO may name them).

use std::path::Path;
use std::process::{Command, Output};

fn on() -> bool {
    if std::env::var("MKP_TEST_TOOLCHAINS").as_deref() == Ok("1") {
        return true;
    }
    eprintln!("skipped: set MKP_TEST_TOOLCHAINS=1 with componentize-py and jco installed");
    false
}

fn mkp(args: &[&str]) -> Output {
    Command::new(env!("CARGO_BIN_EXE_mkp")).args(args).output().unwrap()
}

fn ok(out: &Output, what: &str) {
    assert!(
        out.status.success(),
        "{what}: {}\n{}",
        String::from_utf8_lossy(&out.stdout),
        String::from_utf8_lossy(&out.stderr)
    );
}

/// new, build and test: the hello stage answers with the subject's hash and logs a line.
fn hello(lang: &str, dir: &Path) {
    let p = dir.to_str().unwrap();
    ok(&mkp(&["new", lang, &format!("dev.example.hello{lang}"), p]), "mkp new");
    ok(&mkp(&["build", p]), "mkp build");
    let out = mkp(&["test", &format!("{p}/package"), "--stage", "hello"]);
    ok(&out, "mkp test");
    let v: serde_json::Value = serde_json::from_slice(&out.stdout).unwrap();
    assert_eq!(v["result"]["outcome"], "ok", "{v}");
    assert_eq!(v["result"]["output_hash"], "h-fixture", "{v}");
    assert_eq!(v["logs"].as_array().map(Vec::len), Some(1), "{v}");
}

#[test]
fn python_hello_builds_runs_and_packs_small() {
    if !on() {
        return;
    }
    let t = tempfile::tempdir().unwrap();
    let dir = t.path().join("hello-py");
    hello("python", &dir);
    // T05 (N15): the Python hello packed is at most 25 MB
    let pkg = t.path().join("hello.mkplugin");
    ok(&mkp(&["pack", dir.join("package").to_str().unwrap(), pkg.to_str().unwrap()]), "mkp pack");
    let size = std::fs::metadata(&pkg).unwrap().len();
    assert!(size <= 25 << 20, "the Python hello packs to {size} bytes, over 25 MB");
}

#[test]
fn js_hello_builds_and_runs() {
    if !on() {
        return;
    }
    let t = tempfile::tempdir().unwrap();
    hello("js", &t.path().join("hello-js"));
}

/// A plugin that calls an interface its manifest does not declare does not build (the world
/// it is built against has no such import); declaring the capability that covers it, the
/// same code builds.
#[test]
fn an_undeclared_interface_does_not_build() {
    if !on() {
        return;
    }
    let t = tempfile::tempdir().unwrap();
    let dir = t.path().join("tags");
    let p = dir.to_str().unwrap();
    ok(&mkp(&["new", "js", "dev.example.tags", p]), "mkp new");
    let src = std::fs::read_to_string(dir.join("plugin.js")).unwrap();
    let src = src.replace(
        "import { write } from \"maktaba:plugin/log@1.2.0\";",
        "import { write } from \"maktaba:plugin/log@1.2.0\";\nimport { addTags } from \"maktaba:plugin/write@1.2.0\";\nexport const tag = addTags;",
    );
    std::fs::write(dir.join("plugin.js"), src).unwrap();
    let out = mkp(&["build", p]);
    assert!(!out.status.success(), "a plugin importing write without tags.write built");

    let manifest = dir.join("package/manifest.toml");
    let m = std::fs::read_to_string(&manifest).unwrap();
    std::fs::write(&manifest, format!("{m}\n[capabilities]\nrequired = [\"tags.write\"]\n")).unwrap();
    ok(&mkp(&["build", p]), "mkp build with tags.write declared");
    let wit = std::fs::read_to_string(dir.join("wit/maktaba-plugin.wit")).unwrap();
    assert!(wit.contains("  import write;"), "the world has no write import");
}

/// The Go template (tier 2, story 54.12 T02) needs TinyGo, wit-bindgen-go and wasm-tools:
/// run with MKP_TEST_GO=1 (CI's non-blocking Go step installs them).
fn go_on() -> bool {
    if std::env::var("MKP_TEST_GO").as_deref() == Ok("1") {
        return true;
    }
    eprintln!("skipped: set MKP_TEST_GO=1 with tinygo, wit-bindgen-go and wasm-tools installed");
    false
}

#[test]
fn go_hello_builds_and_runs() {
    if !go_on() {
        return;
    }
    let t = tempfile::tempdir().unwrap();
    hello("go", &t.path().join("hello-go"));
}

/// A Go plugin that imports something the home refuses (here the filesystem, which TinyGo's
/// wasip2 runtime would bring) does not build, and the build says what.
#[test]
fn a_refused_import_fails_the_go_build() {
    if !go_on() {
        return;
    }
    let t = tempfile::tempdir().unwrap();
    let dir = t.path().join("refused");
    let p = dir.to_str().unwrap();
    ok(&mkp(&["new", "go", "dev.example.refused", p]), "mkp new");
    let src = std::fs::read_to_string(dir.join("main.go")).unwrap();
    // called from run, which the host calls (main is never called: a dead import is dropped)
    let src = src
        .replace(
            "func main() {}",
            "//go:wasmimport wasi:filesystem/preopens@0.2.0 get-directories\n\
             func getDirectories(out uint32)\n\n\
             func main() {}",
        )
        .replace("\t\tsubject := job.JobSubject()", "\t\tgetDirectories(0)\n\t\tsubject := job.JobSubject()");
    assert!(src.contains("getDirectories(0)\n"), "the template's run changed: update this test");
    std::fs::write(dir.join("main.go"), src).unwrap();
    let out = mkp(&["build", p]);
    let said = format!("{}{}", String::from_utf8_lossy(&out.stdout), String::from_utf8_lossy(&out.stderr));
    assert!(!out.status.success(), "a Go plugin importing wasi:filesystem built:\n{said}");
    assert!(said.contains("wasi:filesystem"), "the build did not say what it refused:\n{said}");
}

/// The Rust template (story 54.12 T01) needs cargo with wasm32-wasip2 and the network once:
/// run with MKP_TEST_RUST=1 (CI's Rust template step). store/check-runner/selftest.sh then
/// rebuilds the same project as the store does.
fn rust_on() -> bool {
    if std::env::var("MKP_TEST_RUST").as_deref() == Ok("1") {
        return true;
    }
    eprintln!("skipped: set MKP_TEST_RUST=1 with the wasm32-wasip2 target installed");
    false
}

/// A plugin that compares strings links (memcmp, which no_std has not), and the source
/// archive holds the project with every dependency and nothing a build made; the same project
/// makes the same archive.
#[test]
fn rust_builds_with_a_string_compare_and_its_source_has_every_dependency() {
    if !rust_on() {
        return;
    }
    let t = tempfile::tempdir().unwrap();
    let dir = t.path().join("hello-rs");
    let p = dir.to_str().unwrap();
    ok(&mkp(&["new", "rust", "dev.example.hello-rs", p]), "mkp new");
    let lib = dir.join("src/lib.rs");
    let src = std::fs::read_to_string(&lib).unwrap();
    let line = "let s = job::job_subject();";
    assert!(src.contains(line), "the template's run changed: update this test");
    let more = "\n        if s.id == stage || s.id.as_str() < stage.as_str() { return Err(RunError { code: \"same\".into(), message: s.id }); }";
    std::fs::write(&lib, src.replace(line, &format!("{line}{more}"))).unwrap();
    let lock = std::fs::read_to_string(dir.join("Cargo.lock")).unwrap();
    ok(&mkp(&["build", p]), "mkp build");
    assert_eq!(std::fs::read_to_string(dir.join("Cargo.lock")).unwrap(), lock, "cargo changed the template's lock");
    std::fs::write(dir.join(".env"), "SECRET=1").unwrap();

    let archive = t.path().join("source.tar.zst");
    ok(&mkp(&["source", p, archive.to_str().unwrap()]), "mkp source");
    let again = t.path().join("again.tar.zst");
    ok(&mkp(&["source", p, again.to_str().unwrap()]), "mkp source again");
    assert!(std::fs::read(&archive).unwrap() == std::fs::read(&again).unwrap(), "two archives of one project differ");
    let dec = zstd::stream::read::Decoder::new(std::fs::File::open(&archive).unwrap()).unwrap();
    let names: Vec<String> = tar::Archive::new(dec)
        .entries()
        .unwrap()
        .map(|e| e.unwrap().path().unwrap().to_string_lossy().into_owned())
        .collect();
    for want in ["Cargo.toml", "Cargo.lock", ".cargo/config.toml", "fixtures/library.json", "package/manifest.toml"] {
        assert!(names.iter().any(|n| n == want), "no {want}");
    }
    assert!(names.iter().any(|n| n.starts_with("vendor/dlmalloc")), "the dependencies are not in it");
    assert!(!names.iter().any(|n| n.starts_with("target/") || n == "package/plugin.wasm" || n == ".env"), "{names:?}");
    assert!(!dir.join("vendor").exists(), "mkp source changed the project");
}
