// Every update this app tries, with its reason when it fails (required after the
// Mac's 0.3.0-rc.5 to 0.3.0 update failed without a word; specs/epics/35-cluster-full-
// nodes-and-updates/update-attempts.md). The record is app-attempts.json beside the home's
// order (app-install.json): newest first, at most KEEP, written whole. The server reads it
// (its update status carries it to the Updates page); this app reads it for the menu's
// line about the last failure, and settles at its start the attempt its own restart ended.
// classify turns the updater's and the OS's errors into the spec's codes; lang.rs says each
// in the tray's language. app.log beside server.log keeps one line per event.
use std::io::Write as _;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::Mutex;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};

/// The record's file name, in the folder of the home's order.
pub const FILE: &str = "app-attempts.json";
/// How many attempts the record keeps.
pub const KEEP: usize = 20;

/// The source of every attempt this app records.
pub const SOURCE_APP: &str = "app";

/// What started an attempt: the update item the tray's badge announces (the app's own
/// feed, the Linux app catching up with its server), or the home's order.
pub const TRIGGER_BADGE: &str = "badge";
pub const TRIGGER_ORDER: &str = "order";

/// Outcomes.
pub const RUNNING: &str = "running";
pub const INSTALLED: &str = "installed";
pub const FAILED: &str = "failed";

/// Steps.
pub const STEP_CHECK: &str = "check";
pub const STEP_DOWNLOAD: &str = "download";
pub const STEP_VERIFY: &str = "verify";
pub const STEP_INSTALL: &str = "install";
pub const STEP_RELAUNCH: &str = "relaunch";

/// The reasons (codes) an attempt of this app fails with.
pub const NO_NETWORK: &str = "no_network";
pub const FEED_NOT_FOUND: &str = "feed_not_found";
pub const FEED_INVALID: &str = "feed_invalid";
pub const ASSET_NOT_FOUND: &str = "asset_not_found";
pub const SIGNATURE_MISMATCH: &str = "signature_mismatch";
pub const NEEDS_ADMIN: &str = "needs_admin";
pub const NOT_WRITABLE: &str = "not_writable";
pub const DISK_FULL: &str = "disk_full";
pub const TRANSLOCATED: &str = "translocated";
pub const QUARANTINED: &str = "quarantined";
/// The system's package installer (the Linux .deb or .rpm) failed. Not on Windows: the
/// updater starts the NSIS installer and this app exits, so an install that did not take
/// is seen at the next start (settle: relaunch_failed, its detail says the installer).
pub const INSTALLER_EXIT: &str = "installer_exit";
/// macOS: the install failed and the updater could not move the previous app back either
/// (it was kept elsewhere, in the detail): Maktaba is gone from its folder.
pub const PREVIOUS_APP_NOT_RESTORED: &str = "previous_app_not_restored";
#[cfg_attr(not(windows), allow(dead_code))]
pub const SERVER_STOP_FAILED: &str = "server_stop_failed";
pub const RELAUNCH_FAILED: &str = "relaunch_failed";
/// A machine joined to a home was offered a release newer than the one its home committed
/// (autoinstall::past_home): it never goes ahead of its home, and updates once the home has.
pub const PAST_HOME: &str = "past_home";
pub const LOGIN_ITEM_UNSIGNED: &str = "login_item_unsigned";
/// macOS: the app may not replace itself without a person: System Settings' App Management
/// refuses this app changing another app's bundle (an app not signed by a Developer ID), or
/// the bundle is locked (its flags, an ACL). The updater would ask for an administrator's
/// password instead, which an install the home ordered never lets it do.
pub const APP_MANAGEMENT: &str = "app_management";
/// This app was built locally (its updater has the placeholder key, REPLACE_WITH_PUBKEY):
/// it can verify no release, so it updates nothing itself; a person installs a release
/// once, by hand, and from then on it updates.
pub const LOCAL_BUILD: &str = "local_build";
/// Windows: the installer the updater started once this app closed did not finish (it
/// failed, or was cancelled): the server it stopped was left held down until the next start
/// (or the agent's watchdog) started it again on the release it had.
#[cfg_attr(not(windows), allow(dead_code))]
pub const INSTALLER_NOT_FINISHED: &str = "installer_not_finished";
/// The exit code of a Windows installer that found no room for the release and changed
/// nothing (installer.nsi, MK_ROOM_EXIT): Windows' ERROR_DISK_FULL.
#[cfg_attr(not(windows), allow(dead_code))]
pub const INSTALLER_NO_ROOM: i32 = 112;
/// The file that installer leaves beside the record, before it starts the home again, when it
/// refuses the app's update for want of room: the release it would have installed. The server's
/// agent and the app both settle the attempt, whichever starts first, and read it there.
pub const REFUSED_FILE: &str = "installer-no-room";
/// How long it is believed: the settles come within seconds of it.
const REFUSED_FRESH: Duration = Duration::from_secs(60 * 60);
pub const CHECK_FAILED: &str = "check_failed";
pub const DOWNLOAD_FAILED: &str = "download_failed";
pub const INSTALL_FAILED: &str = "install_failed";

/// Every code, for the words' tests (lang::update_reason has each).
#[cfg(test)]
pub const CODES: &[&str] = &[
    NO_NETWORK,
    FEED_NOT_FOUND,
    FEED_INVALID,
    ASSET_NOT_FOUND,
    SIGNATURE_MISMATCH,
    NEEDS_ADMIN,
    NOT_WRITABLE,
    DISK_FULL,
    TRANSLOCATED,
    QUARANTINED,
    INSTALLER_EXIT,
    PREVIOUS_APP_NOT_RESTORED,
    SERVER_STOP_FAILED,
    RELAUNCH_FAILED,
    LOGIN_ITEM_UNSIGNED,
    APP_MANAGEMENT,
    LOCAL_BUILD,
    INSTALLER_NOT_FINISHED,
    CHECK_FAILED,
    DOWNLOAD_FAILED,
    INSTALL_FAILED,
];

/// The updater key a build without the release's key carries (tauri.conf.json's
/// placeholder: desktop-release.yml stamps the real one).
pub const PLACEHOLDER_PUBKEY: &str = "REPLACE_WITH_PUBKEY";

/// This app was built locally: set once at its start from its updater key (lib.rs/shell.rs).
static LOCAL_BUILT: AtomicBool = AtomicBool::new(false);

/// Says whether this app was built locally (its updater key, `pubkey`, is the placeholder or
/// none); kept for every later Ctx::here().
pub fn set_local_build_from(pubkey: Option<&str>) -> bool {
    let local = is_local_build(pubkey);
    LOCAL_BUILT.store(local, Ordering::SeqCst);
    local
}

/// Whether an updater key is no release's: none, empty, or the placeholder.
pub fn is_local_build(pubkey: Option<&str>) -> bool {
    !matches!(pubkey.map(str::trim), Some(k) if !k.is_empty() && k != PLACEHOLDER_PUBKEY)
}

/// Whether this app was built locally (set_local_build_from).
pub fn local_build() -> bool {
    LOCAL_BUILT.load(Ordering::SeqCst)
}

/// The failure of an update this locally built app cannot take (at `step`): no release
/// verifies against its placeholder key. Its app version (`own`) is the build's.
pub fn local_build_failure(step: &'static str, own: &str) -> Failure {
    Failure::new(
        step,
        LOCAL_BUILD,
        format!(
            "this app ({}) was built locally: its updater carries no release key, so it can \
             verify no update and updates nothing itself; install the release by hand once \
             (its .dmg, setup .exe or Linux package), and it updates from then on",
            or_dash(&plain(own))
        ),
    )
}

/// One attempt, exactly as the spec's record has it (the server and the page read it).
#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
pub struct Attempt {
    pub id: String,
    pub at: String,
    /// Left out while the attempt runs.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub ended_at: String,
    pub source: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub trigger: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub from: String,
    /// The release tried (empty only when the app's own feed could not even be checked).
    #[serde(default)]
    pub to: String,
    pub outcome: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub step: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub code: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub detail: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub fix: String,
}

#[derive(Debug, Default, Serialize, Deserialize)]
struct Record {
    #[serde(default)]
    attempts: Vec<Attempt>,
}

/// The record's path in the state folder (the folder of the home's order).
pub fn path(state_root: &Path) -> PathBuf {
    state_root.join("updates").join(FILE)
}

/// The record's attempts, newest first (none when there is no record, or it cannot be read),
/// each detail cleaned (clean_detail: a record written by an older app, or by hand).
pub fn read(path: &Path) -> Vec<Attempt> {
    let mut all = std::fs::read(path)
        .ok()
        .and_then(|raw| serde_json::from_slice::<Record>(&raw).ok())
        .map(|r| r.attempts)
        .unwrap_or_default();
    for a in &mut all {
        a.detail = clean_detail(&a.detail);
    }
    all
}

/// How long a detail (and an app.log line) may be.
pub const DETAIL_MAX: usize = 2048;

/// A detail as the record keeps it: every URL without its query (a signed download's
/// redirect carries its signature there: `…?X-Amz-Signature=…`), and at most DETAIL_MAX
/// bytes, cut on a character with an ellipsis.
pub fn clean_detail(s: &str) -> String {
    let mut out = String::with_capacity(s.len().min(DETAIL_MAX + 4));
    let mut rest = s;
    while let Some(at) = find_url(rest) {
        let (before, url) = rest.split_at(at);
        out.push_str(before);
        let end = url
            .find(|c: char| c.is_whitespace() || matches!(c, '"' | '\'' | ')' | '>' | ']' | '`'))
            .unwrap_or(url.len());
        let (token, after) = url.split_at(end);
        // punctuation that ends the sentence, not the URL ("…tar.gz?sig=…): 403", "…?q=1.")
        // stays: the query is what goes
        let kept = token.trim_end_matches(['(', ')', '.', ',', ':', ';']);
        let (core, tail) = token.split_at(kept.len());
        out.push_str(core.split('?').next().unwrap_or(core));
        out.push_str(tail);
        rest = after;
    }
    out.push_str(rest);
    if out.len() <= DETAIL_MAX {
        return out;
    }
    let mut cut = DETAIL_MAX;
    while !out.is_char_boundary(cut) {
        cut -= 1;
    }
    out.truncate(cut);
    out.push('…');
    out
}

/// Where the first http(s) URL in s starts.
fn find_url(s: &str) -> Option<usize> {
    match (s.find("https://"), s.find("http://")) {
        (Some(a), Some(b)) => Some(a.min(b)),
        (a, b) => a.or(b),
    }
}

/// Whether release `have` is `want` or newer (semver's order: a pre-release before its
/// release, its identifiers number by number or by their letters). Two versions that do
/// not read as releases are only the same one.
pub fn at_least(have: &str, want: &str) -> bool {
    match (semver_of(have), semver_of(want)) {
        (Some(h), Some(w)) => compare(&h, &w) != std::cmp::Ordering::Less,
        _ => plain(have) == plain(want),
    }
}

/// A release's numbers and pre-release identifiers (1.2.3-rc.1: [1, 2, 3], ["rc", "1"]).
fn semver_of(v: &str) -> Option<([u64; 3], Vec<String>)> {
    let v = v.strip_prefix('v').unwrap_or(v);
    let v = v.split('+').next()?;
    let (core, pre) = match v.split_once('-') {
        Some((c, p)) => (c, p.split('.').map(str::to_string).collect()),
        None => (v, Vec::new()),
    };
    let mut nums = [0u64; 3];
    let mut parts = core.split('.');
    for n in &mut nums {
        *n = parts.next()?.parse().ok()?;
    }
    parts.next().is_none().then_some((nums, pre))
}

fn compare(a: &([u64; 3], Vec<String>), b: &([u64; 3], Vec<String>)) -> std::cmp::Ordering {
    use std::cmp::Ordering;
    match a.0.cmp(&b.0) {
        Ordering::Equal => {}
        o => return o,
    }
    match (a.1.is_empty(), b.1.is_empty()) {
        (true, true) => return Ordering::Equal,
        (true, false) => return Ordering::Greater,
        (false, true) => return Ordering::Less,
        _ => {}
    }
    for (x, y) in a.1.iter().zip(&b.1) {
        let o = match (x.parse::<u64>(), y.parse::<u64>()) {
            (Ok(x), Ok(y)) => x.cmp(&y),
            (Ok(_), Err(_)) => Ordering::Less,
            (Err(_), Ok(_)) => Ordering::Greater,
            _ => x.cmp(y),
        };
        if o != Ordering::Equal {
            return o;
        }
    }
    a.1.len().cmp(&b.1.len())
}

/// The newest attempt.
pub fn newest(path: &Path) -> Option<Attempt> {
    read(path).into_iter().next()
}

/// How often write tries to put the record in place, and how long it waits between tries
/// (the server reading it can hold the file for a moment on Windows).
const WRITE_TRIES: u32 = 5;
const WRITE_PAUSE: Duration = Duration::from_millis(40);

/// Writes the record whole (a temporary file of this write's own, then a rename tried
/// again a few times), keeping the newest KEEP.
fn write(path: &Path, attempts: &[Attempt]) -> std::io::Result<()> {
    if let Some(dir) = path.parent() {
        std::fs::create_dir_all(dir)?;
    }
    let rec = Record {
        attempts: attempts.iter().take(KEEP).cloned().collect(),
    };
    let raw = serde_json::to_vec_pretty(&rec).map_err(std::io::Error::other)?;
    static SEQ: AtomicU64 = AtomicU64::new(0);
    let tmp = path.with_extension(format!(
        "json.{}-{}.tmp",
        std::process::id(),
        SEQ.fetch_add(1, Ordering::Relaxed)
    ));
    std::fs::write(&tmp, raw)?;
    let mut last = None;
    for attempt in 0..WRITE_TRIES {
        if attempt > 0 {
            std::thread::sleep(WRITE_PAUSE);
        }
        match std::fs::rename(&tmp, path) {
            Ok(()) => return Ok(()),
            Err(e) => last = Some(e),
        }
    }
    let _ = std::fs::remove_file(&tmp);
    Err(last.unwrap_or_else(|| std::io::Error::other("the attempts could not be written")))
}

/// One change of the record at a time in this app (the poller, a tray click, a staging).
static CHANGE: Mutex<()> = Mutex::new(());

/// Changes the record: f gets the attempts, newest first.
fn change(path: &Path, f: impl FnOnce(&mut Vec<Attempt>)) -> std::io::Result<()> {
    let _one = CHANGE.lock().unwrap_or_else(|e| e.into_inner());
    let mut attempts = read(path);
    f(&mut attempts);
    write(path, &attempts)
}

/// A new attempt id (unique in the record: the time in milliseconds, made later than the
/// last one handed out by this app).
fn new_id(now: SystemTime) -> String {
    static LAST: AtomicU64 = AtomicU64::new(0);
    let ms = now
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_millis() as u64)
        .unwrap_or(0);
    let prev = LAST.fetch_max(ms, Ordering::SeqCst);
    let id = if prev >= ms {
        LAST.fetch_add(1, Ordering::SeqCst) + 1
    } else {
        ms
    };
    format!("app-{id}")
}

/// Starts an attempt (running, at the check) and returns its id.
pub fn begin(path: &Path, trigger: &str, from: &str, to: &str) -> String {
    let now = SystemTime::now();
    let a = Attempt {
        id: new_id(now),
        at: rfc3339(now),
        source: SOURCE_APP.into(),
        trigger: trigger.into(),
        from: plain(from),
        to: plain(to),
        outcome: RUNNING.into(),
        step: STEP_CHECK.into(),
        ..Attempt::default()
    };
    let id = a.id.clone();
    log(&format!(
        "update {id}: begin ({trigger}) {} -> {}",
        or_dash(&a.from),
        or_dash(&a.to)
    ));
    if let Err(e) = change(path, |all| all.insert(0, a)) {
        log(&format!(
            "update {id}: the record could not be written: {e}"
        ));
    }
    id
}

/// A failed attempt in one go (the home's order could not be staged).
pub fn record_failed(path: &Path, trigger: &str, from: &str, to: &str, failure: &Failure) {
    let id = begin(path, trigger, from, to);
    fail(path, &id, failure);
}

fn update(path: &Path, id: &str, f: impl FnOnce(&mut Attempt)) {
    let res = change(path, |all| {
        if let Some(a) = all.iter_mut().find(|a| a.id == id) {
            f(a);
        }
    });
    if let Err(e) = res {
        log(&format!(
            "update {id}: the record could not be written: {e}"
        ));
    }
}

/// The release the attempt brings (the app's own feed: known once checked).
pub fn set_to(path: &Path, id: &str, to: &str) {
    let to = plain(to);
    update(path, id, |a| a.to = to);
}

/// The step the attempt is at now.
pub fn set_step(path: &Path, id: &str, step: &str) {
    log(&format!("update {id}: {step}"));
    update(path, id, |a| a.step = step.into());
}

/// Why an attempt failed: where, the code, the updater's (or the OS's) own words, and what
/// mends it.
#[derive(Debug, Clone, PartialEq)]
pub struct Failure {
    pub step: &'static str,
    pub code: &'static str,
    pub detail: String,
    pub fix: String,
}

impl Failure {
    pub fn new(step: &'static str, code: &'static str, detail: impl Into<String>) -> Failure {
        Failure {
            step,
            code,
            detail: clean_detail(&detail.into()),
            fix: fix_for(code),
        }
    }
}

/// The attempt failed.
pub fn fail(path: &Path, id: &str, f: &Failure) {
    let detail = clean_detail(&f.detail);
    log(&format!(
        "update {id}: failed at {} ({}): {detail}",
        f.step, f.code
    ));
    let now = rfc3339(SystemTime::now());
    update(path, id, |a| {
        a.outcome = FAILED.into();
        a.step = f.step.into();
        a.code = f.code.into();
        a.detail = detail;
        a.fix = f.fix.clone();
        a.ended_at = now;
    });
}

/// Something the running attempt met that its end may need to say (the server's restart
/// after the install failed): kept in its detail while it runs.
pub fn note(path: &Path, id: &str, what: &str) {
    log(&format!("update {id}: {what}"));
    let what = clean_detail(what);
    update(path, id, |a| a.detail = what);
}

/// The attempt was called off before anything was installed (the home's order withdrawn).
pub fn cancel(path: &Path, id: &str) {
    log(&format!("update {id}: cancelled"));
    let now = rfc3339(SystemTime::now());
    update(path, id, |a| {
        a.outcome = "cancelled".into();
        a.ended_at = now;
    });
}

/// The attempt found nothing to install (the app's own feed offers nothing newer): it is
/// taken out of the record.
pub fn discard(path: &Path, id: &str) {
    log(&format!("update {id}: nothing newer"));
    if let Err(e) = change(path, |all| all.retain(|a| a.id != id)) {
        log(&format!(
            "update {id}: the record could not be written: {e}"
        ));
    }
}

/// An error with its causes ("error sending request for url (…): dns error: …"): the
/// updater's own words leave the cause out, which says why.
pub fn error_chain(e: &dyn std::error::Error) -> String {
    let mut out = e.to_string();
    let mut cause = e.source();
    while let Some(c) = cause {
        let s = c.to_string();
        if !out.contains(&s) {
            out.push_str(": ");
            out.push_str(&s);
        }
        cause = c.source();
    }
    out
}

/// A Failure of an updater error at a step (classify_updater, with its causes).
pub fn of_updater(step: &'static str, e: &tauri_plugin_updater::Error, ctx: &Ctx) -> Failure {
    let detail = error_chain(e);
    let mut code = classify_updater(step, e, ctx);
    if code == fallback(step) {
        // the causes may say more than the error itself (a dns error under a request error)
        code = classify_text(step, &detail, ctx);
    }
    Failure::new(step, code, detail)
}

/// A Failure of an error known by its words at a step.
pub fn of_text(step: &'static str, msg: impl Into<String>, ctx: &Ctx) -> Failure {
    let msg = msg.into();
    Failure::new(step, classify_text(step, &msg, ctx), msg)
}

/// An attempt this app's last run left running, settled now that the app runs again as
/// `own` (None: nothing to settle). One at the install or the relaunch installed its
/// release when the app now is it or newer, and failed (relaunch_failed) otherwise: the
/// swap did not take, a restart brought the old app back, or on Windows the installer (it
/// runs once this app has exited) did not install it. One at an earlier step ended with the
/// app (it quit, or crashed, mid-download): failed at that step. What the attempt noted
/// while it ran (note) follows the failure's own detail. An app that runs the server is
/// installed only once its server is back too: settle_newest.
#[cfg(test)]
fn settle(a: &Attempt, own: &str, ctx: &Ctx, now: &str) -> Option<Attempt> {
    settle_on(a, own, ctx, now, cfg!(windows))
}

fn settle_on(a: &Attempt, own: &str, ctx: &Ctx, now: &str, windows: bool) -> Option<Attempt> {
    if a.outcome != RUNNING {
        return None;
    }
    let mut out = a.clone();
    out.ended_at = now.to_string();
    let own = plain(own);
    match a.step.as_str() {
        STEP_INSTALL | STEP_RELAUNCH => {
            if !a.to.is_empty() && at_least(&own, &a.to) {
                out.outcome = INSTALLED.into();
                out.code.clear();
                out.detail.clear();
                return Some(out);
            }
            out.outcome = FAILED.into();
            out.step = STEP_RELAUNCH.into();
            // what keeps macOS from running the new app, when it says
            out.code = if ctx.translocated {
                TRANSLOCATED
            } else if ctx.quarantined {
                QUARANTINED
            } else if windows && a.step == STEP_INSTALL && ctx.no_room {
                // it found too little free space, and changed nothing
                DISK_FULL
            } else if windows && a.step == STEP_INSTALL {
                // the installer this app started as it closed failed, or was cancelled
                INSTALLER_NOT_FINISHED
            } else {
                RELAUNCH_FAILED
            }
            .into();
            out.detail = if out.code == DISK_FULL {
                out.step = STEP_INSTALL.into();
                format!(
                    "the installer of {} found too little free space on the disk and changed \
                     nothing: the app started again on {}, and the server it had stopped starts \
                     again on it",
                    or_dash(&a.to),
                    or_dash(&own)
                )
            } else if windows && a.step == STEP_INSTALL {
                out.step = STEP_INSTALL.into();
                format!(
                    "the installer, which runs once the app has closed, did not install {}: \
                     the app started again on {}, and the server it had stopped starts again on it",
                    or_dash(&a.to),
                    or_dash(&own)
                )
            } else {
                format!(
                    "the app started on {}, not {}",
                    or_dash(&own),
                    or_dash(&a.to)
                )
            };
        }
        step => {
            out.outcome = FAILED.into();
            out.code = fallback(step).into();
            out.detail = format!("the app stopped during the {step} (it quit or crashed)");
        }
    }
    out.detail = with_note(&out.detail, &a.detail);
    out.fix = fix_for(&out.code);
    Some(out)
}

/// A failure's detail, then what the attempt noted while it ran.
fn with_note(detail: &str, noted: &str) -> String {
    if noted.is_empty() || detail.contains(noted) {
        clean_detail(detail)
    } else {
        clean_detail(&format!("{detail}; {noted}"))
    }
}

/// What the local server shows while the app waits for it on the release it installed.
#[derive(Debug, Clone, PartialEq)]
pub enum Seen {
    /// Its api answers, on this release.
    On(String),
    /// Its supervisor answers, its api not yet (starting: the dump, the migrations).
    Busy,
    /// Nothing answers.
    Silent,
}

/// How long an app that runs the server waits for it after its own update: SERVER_QUIET of
/// silence, or of an older release answering, fails the update; a server still starting (its
/// supervisor answers) gets up to SERVER_BUSY in all; it asks every SERVER_POLL.
pub const SERVER_QUIET: Duration = Duration::from_secs(180);
pub const SERVER_BUSY: Duration = Duration::from_secs(30 * 60);
pub const SERVER_POLL: Duration = Duration::from_secs(5);

/// Waits until the local server answers on `to` or newer (Ok); else what it showed last
/// (Err), after SERVER_QUIET of silence or of an older release, or SERVER_BUSY in all.
/// `elapsed` is the time since the wait began.
pub fn wait_for_server(
    to: &str,
    mut ask: impl FnMut() -> Seen,
    mut elapsed: impl FnMut() -> Duration,
    mut sleep: impl FnMut(Duration),
) -> Result<(), Seen> {
    // since when nothing answers, or an older release
    let mut quiet_since: Option<Duration> = None;
    loop {
        let now = elapsed();
        let seen = ask();
        match &seen {
            Seen::On(v) if at_least(v, to) => return Ok(()),
            Seen::Busy => quiet_since = None,
            _ => {
                let since = *quiet_since.get_or_insert(now);
                if now.saturating_sub(since) >= SERVER_QUIET {
                    return Err(seen);
                }
            }
        }
        if now >= SERVER_BUSY {
            return Err(seen);
        }
        sleep(SERVER_POLL);
    }
}

/// The wait for the server an app that runs it gives settle_newest: Ok once the server is
/// back on the attempt's release, else why not.
pub type ServerBack<'a> = &'a mut dyn FnMut(&Attempt) -> Result<(), Failure>;

/// What the installer left when it refused an update for want of room: the release, and when.
struct Refusal {
    version: String,
    when: SystemTime,
}

fn refused_path(record: &Path) -> PathBuf {
    record.with_file_name(REFUSED_FILE)
}

fn refusal(record: &Path) -> Option<Refusal> {
    let p = refused_path(record);
    Some(Refusal {
        version: std::fs::read_to_string(&p).ok()?.trim().to_string(),
        when: std::fs::metadata(&p).and_then(|m| m.modified()).ok()?,
    })
}

/// The refusal was told: it says nothing of the next attempt.
pub fn forget_refusal(record: &Path) {
    let _ = std::fs::remove_file(refused_path(record));
}

impl Refusal {
    /// Whether it is attempt `a`'s: its release, after the attempt began, and not an old one (a
    /// file no one read; a clock set back).
    fn of(&self, a: &Attempt, now: SystemTime) -> bool {
        let age = now.duration_since(self.when);
        let fresh = match age {
            Ok(age) => age <= REFUSED_FRESH,
            // two processes' clocks, a moment apart
            Err(ahead) => ahead.duration() <= Duration::from_secs(60),
        };
        // the record's times are whole seconds
        let after = parse_rfc3339(&a.at).is_some_and(|began| began <= self.when);
        fresh && after && !a.to.is_empty() && plain(&self.version) == plain(&a.to)
    }
}

/// Whether the installer refused attempt `a` for want of room, as it is known now.
#[cfg_attr(not(windows), allow(dead_code))]
pub fn refused_for_room(record: &Path, a: &Attempt) -> bool {
    refusal(record).is_some_and(|r| r.of(a, SystemTime::now()))
}

/// The app's settle of the newest attempt, at its start: the attempt when it now failed, and
/// when the agent settled it first because the installer refused it for want of room (the agent
/// tells nobody): the app says it either way, once.
/// `server_back`: settle_one.
pub fn settle_newest(
    path: &Path,
    own: &str,
    ctx: &Ctx,
    server_back: Option<ServerBack<'_>>,
) -> Option<Attempt> {
    settle_newest_on(path, own, ctx, server_back, cfg!(windows))
}

fn settle_newest_on(
    path: &Path,
    own: &str,
    ctx: &Ctx,
    server_back: Option<ServerBack<'_>>,
    windows: bool,
) -> Option<Attempt> {
    let refused = refusal(path).filter(|_| windows);
    let failed = settle_one(path, own, ctx, server_back, refused.as_ref(), windows);
    let Some(refused) = refused else {
        return failed;
    };
    let failed = failed.or_else(|| {
        newest(path).filter(|a| {
            // not of a release the app now runs (installed by hand since)
            a.outcome == FAILED
                && a.code == DISK_FULL
                && !at_least(&plain(own), &a.to)
                && refused.of(a, SystemTime::now())
        })
    });
    // after the record says it: an agent that finds no refusal finds the attempt settled
    forget_refusal(path);
    failed
}

/// The server's agent's settle, at its start: the refusal stays for the app to tell.
#[cfg_attr(not(windows), allow(dead_code))]
pub fn settle_newest_for_agent(path: &Path, own: &str, ctx: &Ctx) {
    settle_newest_for_agent_on(path, own, ctx, cfg!(windows));
}

fn settle_newest_for_agent_on(path: &Path, own: &str, ctx: &Ctx, windows: bool) {
    let refused = refusal(path).filter(|_| windows);
    let _ = settle_one(path, own, ctx, None, refused.as_ref(), windows);
}

/// Settles the newest attempt (settle) in the record; the attempt when it now failed.
/// `refused`: what the installer left, read before the record (forget_refusal comes after it).
/// `server_back`, for an app that runs the server: an attempt the app reached is installed
/// only once the server is back on its release (it waits: wait_for_server), and fails with
/// the server's reason otherwise; meanwhile the record keeps it running at the relaunch.
fn settle_one(
    path: &Path,
    own: &str,
    ctx: &Ctx,
    server_back: Option<ServerBack<'_>>,
    refused: Option<&Refusal>,
    windows: bool,
) -> Option<Attempt> {
    let newest = newest(path)?;
    let now = SystemTime::now();
    let ctx = Ctx {
        no_room: refused.is_some_and(|r| r.of(&newest, now)),
        ..*ctx
    };
    let mut settled = settle_on(&newest, own, &ctx, &rfc3339(now), windows)?;
    let id = settled.id.clone();
    let mut server_failed = false;
    if settled.outcome == INSTALLED {
        if let Some(back) = server_back {
            log(&format!(
                "update {id}: the app runs {}; waiting for its server on {}",
                plain(own),
                newest.to
            ));
            update(path, &id, |a| a.step = STEP_RELAUNCH.into());
            let res = back(&newest);
            settled.ended_at = rfc3339(SystemTime::now());
            if let Err(f) = res {
                server_failed = true;
                settled.outcome = FAILED.into();
                settled.step = f.step.into();
                settled.code = f.code.into();
                settled.detail = with_note(&f.detail, &newest.detail);
                settled.fix = f.fix;
            }
        }
    }
    let put = settled.clone();
    if let Err(e) = change(path, |all| {
        // one another process settled meanwhile stays as it said, but not an "installed" (the
        // agent's, which looks at the release alone) whose server this app waited for in vain
        if let Some(a) = all.iter_mut().find(|a| {
            a.id == id && (a.outcome == RUNNING || (server_failed && a.outcome == INSTALLED))
        }) {
            *a = put;
        }
    }) {
        log(&format!(
            "update {id}: the record could not be written: {e}"
        ));
    }
    if settled.outcome == FAILED {
        log(&format!(
            "update {id}: failed at {} ({}): {}",
            settled.step, settled.code, settled.detail
        ));
        Some(settled)
    } else {
        log(&format!("update {id}: installed (the app runs {own})"));
        None
    }
}

// ---------------------------------------------------------------------------
// Why: the updater's and the OS's errors as the spec's codes
// ---------------------------------------------------------------------------

/// What the OS says of this app that explains a failure (macOS): run from a temporary
/// read-only place (App Translocation), still marked as downloaded and unchecked, or in a
/// folder this user cannot change.
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct Ctx {
    pub translocated: bool,
    pub quarantined: bool,
    pub needs_admin: bool,
    /// App Management (or a lock) keeps this app from replacing its bundle (macOS)
    pub app_management: bool,
    /// this app was built locally (no release key: local_build)
    pub local_build: bool,
    /// the installer refused this attempt for want of room (REFUSED_FILE)
    pub no_room: bool,
}

impl Ctx {
    /// This app's, now.
    pub fn here() -> Ctx {
        #[cfg(target_os = "macos")]
        {
            let exe = std::env::current_exe().ok();
            let translocated = exe.as_deref().is_some_and(is_translocated);
            let bundle = exe.as_deref().and_then(crate::autoinstall::app_bundle_of);
            let quarantined = bundle.as_deref().is_some_and(has_quarantine);
            let blocker = bundle.as_deref().and_then(|b| {
                crate::autoinstall::swap_blocker(b, &crate::autoinstall::Probe::here())
            });
            let code = blocker.as_ref().map(|(c, _)| *c);
            Ctx {
                translocated,
                quarantined,
                needs_admin: code == Some(NEEDS_ADMIN),
                app_management: code == Some(APP_MANAGEMENT),
                local_build: local_build(),
                no_room: false,
            }
        }
        #[cfg(not(target_os = "macos"))]
        Ctx {
            local_build: local_build(),
            ..Ctx::default()
        }
    }
}

/// macOS runs this copy from a temporary read-only place (App Translocation: an app opened
/// from Downloads or a disk image while still quarantined).
#[cfg(any(target_os = "macos", test))]
pub fn is_translocated(exe: &Path) -> bool {
    exe.to_string_lossy().contains("/AppTranslocation/")
}

/// The bundle still carries com.apple.quarantine (downloaded, not yet checked).
#[cfg(target_os = "macos")]
fn has_quarantine(bundle: &Path) -> bool {
    use std::os::unix::ffi::OsStrExt;
    let (Ok(p), Ok(name)) = (
        std::ffi::CString::new(bundle.as_os_str().as_bytes()),
        std::ffi::CString::new("com.apple.quarantine"),
    ) else {
        return false;
    };
    // SAFETY: both are NUL-terminated strings that outlive the call; a null buffer of size 0
    // asks only the attribute's size (or -1 when it is not there)
    unsafe { libc::getxattr(p.as_ptr(), name.as_ptr(), std::ptr::null_mut(), 0, 0, 0) >= 0 }
}

/// The step's own code, when nothing better says why.
pub fn fallback(step: &str) -> &'static str {
    match step {
        STEP_CHECK => CHECK_FAILED,
        STEP_DOWNLOAD | STEP_VERIFY => DOWNLOAD_FAILED,
        _ => INSTALL_FAILED,
    }
}

/// The code of an updater error at a step.
pub fn classify_updater(
    step: &'static str,
    e: &tauri_plugin_updater::Error,
    ctx: &Ctx,
) -> &'static str {
    use tauri_plugin_updater::Error as E;
    match e {
        E::Reqwest(r) => {
            if r.status().is_some_and(|s| s.as_u16() == 404) {
                return if step == STEP_CHECK {
                    FEED_NOT_FOUND
                } else {
                    ASSET_NOT_FOUND
                };
            }
            if r.is_connect() || r.is_timeout() {
                return NO_NETWORK;
            }
            if r.is_decode() && step == STEP_CHECK {
                return FEED_INVALID;
            }
            classify_text(step, &format!("{r:?}"), ctx)
        }
        // no endpoint answered with a release (a 404 says nothing more to the updater)
        E::ReleaseNotFound => FEED_NOT_FOUND,
        E::Serialization(_)
        | E::Semver(_)
        | E::UrlParse(_)
        | E::EmptyEndpoints
        | E::InsecureTransportProtocol => FEED_INVALID,
        // the feed names no download for this machine
        E::TargetNotFound(_) | E::TargetsNotFound(_) => ASSET_NOT_FOUND,
        // no release verifies against a local build's placeholder key
        E::Minisign(_) | E::Base64(_) | E::SignatureUtf8(_) if ctx.local_build => LOCAL_BUILD,
        E::Minisign(_)
        | E::Base64(_)
        | E::SignatureUtf8(_)
        | E::SignedVersionMismatch { .. }
        | E::MissingSignedVersion => SIGNATURE_MISMATCH,
        E::Io(io) => classify_io(step, io, ctx),
        E::TempDirNotOnSameMountPoint if ctx.translocated => TRANSLOCATED,
        E::TempDirNotOnSameMountPoint => NOT_WRITABLE,
        // the Linux package's password prompt, dismissed or failed
        E::AuthenticationFailed => NEEDS_ADMIN,
        // the Linux package manager (dpkg, rpm) did not install the package
        E::DebInstallFailed | E::PackageInstallFailed => INSTALLER_EXIT,
        // macOS: the new app did not go in, and the old one did not go back
        E::PreviousAppNotRestored(_) => PREVIOUS_APP_NOT_RESTORED,
        E::Network(msg) => classify_text(step, msg, ctx),
        other => classify_text(step, &other.to_string(), ctx),
    }
}

/// The OS's "disk full" (ENOSPC; Windows ERROR_DISK_FULL, ERROR_HANDLE_DISK_FULL).
fn os_disk_full(code: i32) -> bool {
    if cfg!(windows) {
        code == 112 || code == 39
    } else {
        code == 28
    }
}

/// The OS's "read-only file system" (EROFS; none on Windows).
fn os_read_only(code: i32) -> bool {
    cfg!(unix) && code == 30
}

/// The code of an OS error at a step.
pub fn classify_io(step: &'static str, e: &std::io::Error, ctx: &Ctx) -> &'static str {
    if let Some(code) = e.raw_os_error() {
        if os_disk_full(code) {
            return DISK_FULL;
        }
        if os_read_only(code) {
            return if ctx.translocated {
                TRANSLOCATED
            } else {
                NOT_WRITABLE
            };
        }
    }
    if e.kind() == std::io::ErrorKind::PermissionDenied {
        return denied(ctx);
    }
    classify_text(step, &e.to_string(), ctx)
}

/// A permission refused: the app run from a read-only place, a folder that needs an
/// administrator, or files this user may not replace.
fn denied(ctx: &Ctx) -> &'static str {
    if ctx.translocated {
        TRANSLOCATED
    } else if ctx.needs_admin {
        NEEDS_ADMIN
    } else if ctx.app_management {
        APP_MANAGEMENT
    } else {
        NOT_WRITABLE
    }
}

/// The code of an error known only by its words (the updater's network message, our own
/// errors, an error of another kind): what they say, else the step's own code.
pub fn classify_text(step: &'static str, msg: &str, ctx: &Ctx) -> &'static str {
    let m = msg.to_ascii_lowercase();
    let has = |words: &[&str]| words.iter().any(|w| m.contains(w));
    if m.starts_with("needs_admin:") {
        return NEEDS_ADMIN;
    }
    if m.starts_with("login_item_unsigned:") {
        return LOGIN_ITEM_UNSIGNED;
    }
    if m.starts_with("app_management:") {
        return APP_MANAGEMENT;
    }
    if m.starts_with("local_build:") {
        return LOCAL_BUILD;
    }
    if has(&["apptranslocation"]) {
        return TRANSLOCATED;
    }
    if has(&["quarantine"]) {
        return QUARANTINED;
    }
    if has(&[
        "no space left",
        "disk full",
        "not enough space",
        "disk is full",
    ]) || (cfg!(unix) && m.contains("os error 28"))
        || (cfg!(windows) && (m.contains("os error 112") || m.contains("os error 39")))
    {
        return DISK_FULL;
    }
    if has(&["read-only file system"]) || (cfg!(unix) && m.contains("os error 30")) {
        return if ctx.translocated {
            TRANSLOCATED
        } else {
            NOT_WRITABLE
        };
    }
    if has(&[
        "permission denied",
        "operation not permitted",
        "access is denied",
        "os error 13)",
        "os error 5)",
    ]) {
        return denied(ctx);
    }
    if has(&["signature", "minisign", "public key", "pubkey"]) {
        return if ctx.local_build {
            LOCAL_BUILD
        } else {
            SIGNATURE_MISMATCH
        };
    }
    if has(&["status: 404", "404 not found"]) {
        return if step == STEP_CHECK {
            FEED_NOT_FOUND
        } else {
            ASSET_NOT_FOUND
        };
    }
    if has(&["could not fetch a valid release json"]) {
        return FEED_NOT_FOUND;
    }
    if has(&[
        "dns error",
        "failed to lookup address",
        "error sending request",
        "error trying to connect",
        "tcp connect error",
        "connection refused",
        "connection reset",
        "timed out",
        "network is unreachable",
        "no route to host",
        "could not resolve host",
    ]) {
        return NO_NETWORK;
    }
    // the system's package installer (.deb, .rpm) is the only installer whose exit the
    // updater reports: on Windows it starts NSIS and exits, a Mac swaps the bundle itself
    if cfg!(target_os = "linux") && has(&["exit code", "exited with"]) {
        return INSTALLER_EXIT;
    }
    fallback(step)
}

/// What mends a failure with this code (English, for the record's `fix`; "" when the
/// detail says it all).
pub fn fix_for(code: &str) -> String {
    match code {
        NO_NETWORK => "check this machine's internet connection (or its proxy), then update again",
        DISK_FULL => "free some space on the disk that holds Maktaba, then update again",
        NEEDS_ADMIN => {
            "move Maktaba.app to a folder this user can change (Applications in the home folder), \
             or have an administrator install the update"
        }
        NOT_WRITABLE => "give this user the right to change Maktaba's folder, or reinstall Maktaba",
        TRANSLOCATED => "move Maktaba.app to the Applications folder, open it from there, then update again",
        QUARANTINED => "xattr -dr com.apple.quarantine /Applications/Maktaba.app",
        LOGIN_ITEM_UNSIGNED => {
            "codesign --force --deep -s - --identifier com.hamzalabs.maktaba /Applications/Maktaba.app"
        }
        SIGNATURE_MISMATCH => "install the update by hand from the release page; tell the Maktaba team",
        FEED_NOT_FOUND | ASSET_NOT_FOUND => "try again later, or install the update by hand from the release page",
        RELAUNCH_FAILED => "open Maktaba again; if it still runs the old release, install the update by hand",
        PAST_HOME => "update the home first (its Updates page): this machine follows it by itself",
        PREVIOUS_APP_NOT_RESTORED => {
            "install Maktaba again from the release's disk image (.dmg); the previous app was kept \
             at the place the error names"
        }
        APP_MANAGEMENT => {
            "allow Maktaba in System Settings › Privacy & Security › App Management (or unlock \
             Maktaba.app: Finder › Get Info › Locked), then update again"
        }
        LOCAL_BUILD => {
            "install the release by hand once (its .dmg, setup .exe or Linux package): a release \
             updates itself from then on"
        }
        INSTALLER_NOT_FINISHED => {
            "run the release's setup .exe by hand, or let the home try the update again"
        }
        _ => "",
    }
    .to_string()
}

// ---------------------------------------------------------------------------
// Time, and the app's own log
// ---------------------------------------------------------------------------

/// RFC 3339 in UTC, to the second (the record's times).
pub fn rfc3339(t: SystemTime) -> String {
    let secs = t
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    let (days, rem) = (secs / 86_400, secs % 86_400);
    let (y, m, d) = civil_from_days(days as i64);
    format!(
        "{y:04}-{m:02}-{d:02}T{:02}:{:02}:{:02}Z",
        rem / 3600,
        (rem % 3600) / 60,
        rem % 60
    )
}

/// The date of a day count since 1970-01-01 (Howard Hinnant's civil_from_days).
fn civil_from_days(z: i64) -> (i64, u32, u32) {
    let z = z + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z.rem_euclid(146_097);
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = (doy - (153 * mp + 2) / 5 + 1) as u32;
    let m = if mp < 10 { mp + 3 } else { mp - 9 } as u32;
    (if m <= 2 { y + 1 } else { y }, m, d)
}

/// A time of the record (RFC 3339: ours is "2026-10-24T05:30:00Z"; a fraction, or an offset
/// like +03:00, is read too). None when it is not one.
pub fn parse_rfc3339(s: &str) -> Option<SystemTime> {
    let s = s.trim();
    let num = |a: usize, b: usize| -> Option<i64> {
        let part = s.get(a..b)?;
        part.bytes()
            .all(|c| c.is_ascii_digit())
            .then(|| part.parse().ok())?
    };
    let (y, mo, d) = (num(0, 4)?, num(5, 7)?, num(8, 10)?);
    let (h, mi, sec) = (num(11, 13)?, num(14, 16)?, num(17, 19)?);
    if s.get(4..5)? != "-" || s.get(7..8)? != "-" || !matches!(s.get(10..11)?, "T" | "t" | " ") {
        return None;
    }
    if !(1..=12).contains(&mo) || !(1..=31).contains(&d) || h > 23 || mi > 59 || sec > 60 {
        return None;
    }
    let mut rest = s.get(19..)?;
    if let Some(frac) = rest.strip_prefix('.') {
        let digits = frac.bytes().take_while(u8::is_ascii_digit).count();
        rest = &frac[digits..];
    }
    let offset = match rest {
        "Z" | "z" => 0,
        _ => {
            let sign = match rest.get(0..1)? {
                "+" => 1,
                "-" => -1,
                _ => return None,
            };
            let (oh, om) = (
                rest.get(1..3)?.parse::<i64>().ok()?,
                rest.get(4..6)?.parse::<i64>().ok()?,
            );
            if rest.len() != 6 || rest.get(3..4)? != ":" {
                return None;
            }
            sign * (oh * 3600 + om * 60)
        }
    };
    let secs = days_from_civil(y, mo as u32, d as u32) * 86_400 + h * 3600 + mi * 60 + sec - offset;
    u64::try_from(secs)
        .ok()
        .map(|s| UNIX_EPOCH + Duration::from_secs(s))
}

/// The day count since 1970-01-01 of a date (Howard Hinnant's days_from_civil).
fn days_from_civil(y: i64, m: u32, d: u32) -> i64 {
    let y = if m <= 2 { y - 1 } else { y };
    let era = y.div_euclid(400);
    let yoe = y.rem_euclid(400);
    let mp = i64::from(if m > 2 { m - 3 } else { m + 9 });
    let doy = (153 * mp + 2) / 5 + i64::from(d) - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    era * 146_097 + doe - 719_468
}

/// How far before and after an attempt the logs page shows.
pub const LOGS_MARGIN: Duration = Duration::from_secs(120);

/// The web logs page of this machine's server for an attempt ("See the logs"): its time,
/// two minutes on either side (since the attempt began, until it ended; now while it still
/// runs; when it began when its end is not known). No search: most of an update's lines do
/// not name its release. <web_url>/admin/logs?since=<ISO>&until=<ISO> (RFC 3339, UTC).
pub fn logs_url(web_url: &str, a: &Attempt) -> String {
    logs_url_at(web_url, a, SystemTime::now())
}

/// logs_url at `now`.
pub fn logs_url_at(web_url: &str, a: &Attempt, now: SystemTime) -> String {
    let base = web_url.trim_end_matches('/');
    let mut query: Vec<(&str, String)> = Vec::new();
    if let Some(at) = parse_rfc3339(&a.at) {
        query.push((
            "since",
            rfc3339(at.checked_sub(LOGS_MARGIN).unwrap_or(UNIX_EPOCH)),
        ));
        let end = match parse_rfc3339(&a.ended_at) {
            Some(end) => end,
            None if a.outcome == RUNNING => now,
            None => at,
        };
        query.push(("until", rfc3339(end.max(at) + LOGS_MARGIN)));
    }
    let query: Vec<String> = query
        .iter()
        .map(|(k, v)| format!("{k}={}", percent_encode(v)))
        .collect();
    if query.is_empty() {
        format!("{base}/admin/logs")
    } else {
        format!("{base}/admin/logs?{}", query.join("&"))
    }
}

/// A query value with everything but RFC 3986's unreserved characters percent-encoded.
fn percent_encode(v: &str) -> String {
    let mut out = String::with_capacity(v.len());
    for b in v.bytes() {
        match b {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'.' | b'_' | b'~' => {
                out.push(b as char)
            }
            _ => out.push_str(&format!("%{b:02X}")),
        }
    }
    out
}

/// app.log rotates past this size (one old copy, app.log.1).
const LOG_ROTATE_BYTES: u64 = 1 << 20;

/// One line in app.log beside server.log (best effort: a log that cannot be written is
/// not an error of the update's).
pub fn log(line: &str) {
    // the tests' attempts are not this machine's: never in the real app.log (append_log
    // has tests of its own, in a folder of theirs)
    if cfg!(test) {
        return;
    }
    let Some(dir) = crate::agent::logs_dir() else {
        return;
    };
    let _ = append_log(&dir, line, SystemTime::now());
}

fn append_log(dir: &Path, line: &str, now: SystemTime) -> std::io::Result<()> {
    std::fs::create_dir_all(dir)?;
    let path = dir.join("app.log");
    if std::fs::metadata(&path).is_ok_and(|m| m.len() > LOG_ROTATE_BYTES) {
        let _ = std::fs::rename(&path, path.with_extension("log.1"));
    }
    let mut f = std::fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(&path)?;
    writeln!(f, "{}", log_line(line, now))
}

/// app.log's line for `text` (Epic 53 story 53.01): the shared schema's shape
/// (shared/log/schema/line.schema.json), service `desktop`. The shell's words are free
/// text, so they go scrubbed in `attrs.text` under the event `raw_line` (`panic` for a
/// panic); a leading "warn: " or "error: " (applog.rs) is the line's level.
fn log_line(text: &str, now: SystemTime) -> String {
    let text = clean_detail(&text.replace('\n', " "));
    let (level, rest) = if let Some(r) = text.strip_prefix("error: ") {
        ("error", r)
    } else if let Some(r) = text.strip_prefix("warn: ") {
        ("warn", r)
    } else {
        ("info", text.as_str())
    };
    let msg = if rest.starts_with("panic in thread ") {
        "panic"
    } else {
        "raw_line"
    };
    serde_json::json!({
        "ts": rfc3339(now),
        "level": level,
        "service": "desktop",
        "msg": msg,
        "app_version": env!("CARGO_PKG_VERSION"),
        "platform": std::env::consts::OS,
        "attrs": { "text": crate::redact::scrub(rest) },
    })
    .to_string()
}

/// A version without its v.
fn plain(v: &str) -> String {
    v.strip_prefix('v').unwrap_or(v).to_string()
}

fn or_dash(s: &str) -> &str {
    if s.is_empty() {
        "-"
    } else {
        s
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SPEC_EXAMPLE: &str = r#"{
      "id": "app-1792735800123",
      "at": "2026-10-24T05:30:00Z",
      "ended_at": "2026-10-24T05:31:12Z",
      "source": "app",
      "trigger": "badge",
      "from": "0.3.0-rc.5",
      "to": "0.3.0",
      "outcome": "failed",
      "step": "install",
      "code": "needs_admin",
      "detail": "the raw error, in English, as the updater or the server said it",
      "fix": "a command or an action that mends it (optional)"
    }"#;

    /// The installer's exit code for no room is one number in two files: its script's and this.
    #[test]
    fn the_installer_s_code_for_no_room_is_the_one_its_script_exits_with() {
        let nsi = include_str!("../windows/installer.nsi");
        let line = nsi
            .lines()
            .find(|l| l.starts_with("!define MK_ROOM_EXIT"))
            .expect("MK_ROOM_EXIT in installer.nsi");
        assert_eq!(
            line.split_whitespace().last(),
            Some(INSTALLER_NO_ROOM.to_string().as_str())
        );
    }

    #[test]
    fn the_spec_example_reads_and_writes_back_the_same() {
        let a: Attempt = serde_json::from_str(SPEC_EXAMPLE).unwrap();
        assert_eq!(
            (
                a.source.as_str(),
                a.trigger.as_str(),
                a.outcome.as_str(),
                a.step.as_str(),
                a.code.as_str()
            ),
            ("app", "badge", "failed", "install", "needs_admin")
        );
        let back: serde_json::Value = serde_json::to_value(&a).unwrap();
        let want: serde_json::Value = serde_json::from_str(SPEC_EXAMPLE).unwrap();
        assert_eq!(back, want);
        // a running attempt leaves ended_at (and the other empty fields) out
        let running = Attempt {
            id: "app-1".into(),
            at: "2026-10-24T05:30:00Z".into(),
            source: "app".into(),
            to: "0.3.0".into(),
            outcome: RUNNING.into(),
            ..Attempt::default()
        };
        let v = serde_json::to_value(&running).unwrap();
        let keys: Vec<&String> = v.as_object().unwrap().keys().collect();
        assert_eq!(keys, ["at", "id", "outcome", "source", "to"]);
    }

    #[test]
    fn the_record_keeps_the_newest_twenty_first() {
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let mut ids = Vec::new();
        for i in 0..25 {
            ids.push(begin(&p, TRIGGER_BADGE, "0.3.0-rc.5", &format!("0.3.{i}")));
        }
        let all = read(&p);
        assert_eq!(all.len(), KEEP);
        assert_eq!(all[0].to, "0.3.24");
        assert_eq!(all[KEEP - 1].to, "0.3.5");
        let unique: std::collections::HashSet<&String> = all.iter().map(|a| &a.id).collect();
        assert_eq!(unique.len(), KEEP, "ids are unique");
        assert_eq!(all[0].id, ids[24]);
        // whole writes: no temporary file left beside it
        let left: Vec<String> = std::fs::read_dir(p.parent().unwrap())
            .unwrap()
            .map(|e| e.unwrap().file_name().to_string_lossy().into_owned())
            .collect();
        assert_eq!(left, [FILE]);
    }

    #[test]
    fn an_attempt_moves_through_its_steps_and_ends() {
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let other = begin(&p, TRIGGER_ORDER, "1.0.0", "1.1.0");
        let id = begin(&p, TRIGGER_BADGE, "v1.0.0", "");
        set_to(&p, &id, "v1.2.0");
        set_step(&p, &id, STEP_DOWNLOAD);
        let a = newest(&p).unwrap();
        assert_eq!(
            (
                a.to.as_str(),
                a.from.as_str(),
                a.step.as_str(),
                a.outcome.as_str()
            ),
            ("1.2.0", "1.0.0", "download", "running")
        );
        assert!(a.ended_at.is_empty());
        fail(
            &p,
            &id,
            &Failure::new(STEP_INSTALL, NEEDS_ADMIN, "needs_admin: /Applications"),
        );
        let a = newest(&p).unwrap();
        assert_eq!(
            (a.outcome.as_str(), a.step.as_str(), a.code.as_str()),
            ("failed", "install", "needs_admin")
        );
        assert!(!a.ended_at.is_empty() && !a.fix.is_empty());
        cancel(&p, &other);
        let all = read(&p);
        assert_eq!(
            (all[1].outcome.as_str(), all[0].id.as_str()),
            ("cancelled", id.as_str())
        );
        // a bad record reads as none, and is replaced by the next write
        std::fs::write(&p, b"{not json").unwrap();
        assert!(read(&p).is_empty());
        record_failed(
            &p,
            TRIGGER_ORDER,
            "1.0.0",
            "1.3.0",
            &Failure::new(STEP_DOWNLOAD, NO_NETWORK, "dns error"),
        );
        let a = newest(&p).unwrap();
        assert_eq!(
            (a.outcome.as_str(), a.code.as_str(), a.to.as_str()),
            ("failed", "no_network", "1.3.0")
        );
    }

    fn running(step: &str, to: &str) -> Attempt {
        Attempt {
            id: "app-1".into(),
            at: "2026-10-24T05:30:00Z".into(),
            source: "app".into(),
            from: "0.3.0-rc.5".into(),
            to: to.into(),
            outcome: RUNNING.into(),
            step: step.into(),
            ..Attempt::default()
        }
    }

    #[test]
    fn the_restart_settles_the_attempt_it_ended() {
        let now = "2026-10-24T05:35:00Z";
        let ok = settle(
            &running(STEP_RELAUNCH, "0.3.0"),
            "0.3.0",
            &Ctx::default(),
            now,
        )
        .unwrap();
        assert_eq!(
            (ok.outcome.as_str(), ok.ended_at.as_str()),
            ("installed", now)
        );
        // Windows: the installer ended the app at the install step
        let ok = settle(
            &running(STEP_INSTALL, "0.3.0"),
            "v0.3.0",
            &Ctx::default(),
            now,
        )
        .unwrap();
        assert_eq!(ok.outcome, "installed");
        let bad = settle(
            &running(STEP_RELAUNCH, "0.3.0"),
            "0.3.0-rc.5",
            &Ctx::default(),
            now,
        )
        .unwrap();
        assert_eq!(
            (bad.outcome.as_str(), bad.step.as_str(), bad.code.as_str()),
            ("failed", "relaunch", "relaunch_failed")
        );
        assert_eq!(bad.detail, "the app started on 0.3.0-rc.5, not 0.3.0");
        assert!(!bad.fix.is_empty());
        let mac = Ctx {
            quarantined: true,
            ..Ctx::default()
        };
        assert_eq!(
            settle(&running(STEP_INSTALL, "0.3.0"), "0.3.0-rc.5", &mac, now)
                .unwrap()
                .code,
            "quarantined"
        );
        let moved = Ctx {
            translocated: true,
            quarantined: true,
            ..Ctx::default()
        };
        assert_eq!(
            settle(&running(STEP_INSTALL, "0.3.0"), "0.3.0-rc.5", &moved, now)
                .unwrap()
                .code,
            "translocated"
        );
        // the app quit mid-download
        let quit = settle(
            &running(STEP_DOWNLOAD, "0.3.0"),
            "0.3.0-rc.5",
            &Ctx::default(),
            now,
        )
        .unwrap();
        assert_eq!(
            (quit.outcome.as_str(), quit.code.as_str()),
            ("failed", "download_failed")
        );
        // a newer app than the attempt's release: reached (another way), not a failure
        let newer = settle(
            &running(STEP_RELAUNCH, "0.3.0"),
            "0.3.1",
            &Ctx::default(),
            now,
        )
        .unwrap();
        assert_eq!(newer.outcome, "installed");
        // Windows: the installer runs once the app has closed; one that did not install
        // is seen here, and its detail says so
        let win = settle_on(
            &running(STEP_INSTALL, "0.3.0"),
            "0.3.0-rc.5",
            &Ctx::default(),
            now,
            true,
        )
        .unwrap();
        assert_eq!(
            (win.step.as_str(), win.code.as_str(), win.detail.as_str()),
            (
                STEP_INSTALL,
                INSTALLER_NOT_FINISHED,
                "the installer, which runs once the app has closed, did not install 0.3.0: the app started again on 0.3.0-rc.5, and the server it had stopped \
                 starts again on it"
            )
        );
        // and one that found no room on the disk left word of it (REFUSED_FILE)
        let no_room = Ctx {
            no_room: true,
            ..Ctx::default()
        };
        let a = running(STEP_INSTALL, "0.3.0");
        let full = settle_on(&a, "0.3.0-rc.5", &no_room, now, true).unwrap();
        assert_eq!(
            (full.step.as_str(), full.code.as_str(), full.fix.as_str()),
            (STEP_INSTALL, DISK_FULL, fix_for(DISK_FULL).as_str())
        );
        assert!(full.detail.contains("too little free space"));
        // an update that did install says nothing of it
        let done = settle_on(&a, "0.3.0", &no_room, now, true).unwrap();
        assert_eq!(done.outcome, INSTALLED);
        // what the attempt noted follows its failure
        let mut noted = running(STEP_RELAUNCH, "0.3.0");
        noted.detail = "the server's restart failed: x".into();
        let bad = settle(&noted, "0.3.0-rc.5", &Ctx::default(), now).unwrap();
        assert_eq!(
            bad.detail,
            "the app started on 0.3.0-rc.5, not 0.3.0; the server's restart failed: x"
        );
        assert!(settle(&noted, "0.3.0", &Ctx::default(), now)
            .unwrap()
            .detail
            .is_empty());
        // over already: nothing to settle
        let mut done = running(STEP_INSTALL, "0.3.0");
        done.outcome = FAILED.into();
        assert!(settle(&done, "0.3.0", &Ctx::default(), now).is_none());
    }

    #[test]
    fn settle_newest_writes_the_record() {
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let id = begin(&p, TRIGGER_BADGE, "0.3.0-rc.5", "0.3.0");
        set_step(&p, &id, STEP_RELAUNCH);
        let failed = settle_newest(&p, "0.3.0-rc.5", &Ctx::default(), None).unwrap();
        assert_eq!(failed.code, "relaunch_failed");
        assert_eq!(newest(&p).unwrap().outcome, "failed");
        // settled once: nothing the next time
        assert!(settle_newest(&p, "0.3.0-rc.5", &Ctx::default(), None).is_none());
        let id = begin(&p, TRIGGER_BADGE, "0.3.0-rc.5", "0.3.0");
        set_step(&p, &id, STEP_RELAUNCH);
        assert!(settle_newest(&p, "0.3.0", &Ctx::default(), None).is_none());
        assert_eq!(newest(&p).unwrap().outcome, "installed");
    }

    /// The installer refused the app's update for want of room, left word of it and started the
    /// home again: the agent and the app settle the attempt in either order, the record says the
    /// disk is full, and the app gets to tell it, once.
    #[test]
    fn an_update_refused_for_want_of_room_is_told_once_whoever_settles_first() {
        let own = "0.3.0-rc.5";
        let ctx = Ctx::default();
        let refused = |p: &Path| {
            let id = begin(p, TRIGGER_BADGE, own, "0.3.0");
            set_step(p, &id, STEP_INSTALL);
            std::fs::write(refused_path(p), "0.3.0\r\n").unwrap();
        };
        let app = |p: &Path| settle_newest_on(p, own, &ctx, None, true);
        let agent = |p: &Path| settle_newest_for_agent_on(p, own, &ctx, true);
        for agent_first in [true, false] {
            let dir = tempfile::tempdir().unwrap();
            let p = path(dir.path());
            refused(&p);
            let told = if agent_first {
                agent(&p);
                assert_eq!(newest(&p).unwrap().code, DISK_FULL, "the agent's settle");
                app(&p)
            } else {
                let told = app(&p);
                agent(&p);
                told
            };
            let told = told.expect("the app tells it");
            assert_eq!((told.code.as_str(), told.to.as_str()), (DISK_FULL, "0.3.0"));
            let kept = newest(&p).unwrap();
            assert_eq!(
                (kept.outcome.as_str(), kept.code.as_str(), kept.fix.as_str()),
                (FAILED, DISK_FULL, fix_for(DISK_FULL).as_str()),
                "agent first: {agent_first}"
            );
            // once: not at the next starts
            assert!(!refused_path(&p).exists());
            assert!(app(&p).is_none());
            agent(&p);
            assert_eq!(newest(&p).unwrap().code, DISK_FULL);
        }
    }

    #[test]
    fn a_refusal_is_its_own_attempts_and_not_an_old_one() {
        let own = "0.3.0-rc.5";
        let ctx = Ctx::default();
        let settled = |version: &str, age: Duration, begun_after: bool| {
            let dir = tempfile::tempdir().unwrap();
            let p = path(dir.path());
            std::fs::create_dir_all(p.parent().unwrap()).unwrap();
            let id = begin(&p, TRIGGER_BADGE, own, "0.3.0");
            set_step(&p, &id, STEP_INSTALL);
            std::fs::write(refused_path(&p), version).unwrap();
            let when = SystemTime::now() - age;
            let f = std::fs::File::options()
                .write(true)
                .open(refused_path(&p))
                .unwrap();
            f.set_modified(when).unwrap();
            drop(f);
            let at = if begun_after {
                when + Duration::from_secs(5)
            } else {
                when - Duration::from_secs(5)
            };
            update(&p, &id, |a| a.at = rfc3339(at));
            let code = settle_newest_on(&p, own, &ctx, None, true).unwrap().code;
            assert!(!refused_path(&p).exists(), "read once");
            code
        };
        let min = Duration::from_secs(60);
        assert_eq!(settled("0.3.0", min, false), DISK_FULL);
        assert_eq!(settled("v0.3.0", min, false), DISK_FULL);
        // another release's, an older attempt's, an old file
        for (version, age, after) in [
            ("0.3.1", min, false),
            ("", min, false),
            ("0.3.0", min, true),
            ("0.3.0", 2 * REFUSED_FRESH, false),
        ] {
            assert_eq!(
                settled(version, age, after),
                INSTALLER_NOT_FINISHED,
                "{version} {age:?} {after}"
            );
        }
        // an update that installed after all says nothing of it
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let id = begin(&p, TRIGGER_BADGE, own, "0.3.0");
        set_step(&p, &id, STEP_INSTALL);
        std::fs::write(refused_path(&p), "0.3.0").unwrap();
        assert!(settle_newest_on(&p, "0.3.0", &ctx, None, true).is_none());
        assert_eq!(newest(&p).unwrap().outcome, INSTALLED);
        assert!(!refused_path(&p).exists());
    }

    // An app that runs the server: the attempt it reached is installed once its server is
    // back on the release, and fails with the server's reason (and what the attempt noted:
    // the server's restart that failed) when it is not; the record keeps it running at the
    // relaunch meanwhile.
    #[test]
    fn the_update_is_installed_once_the_server_is_back() {
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let id = begin(&p, TRIGGER_BADGE, "0.3.0-rc.5", "0.3.0");
        set_step(&p, &id, STEP_INSTALL);
        let mut back = |a: &Attempt| -> Result<(), Failure> {
            assert_eq!(a.to, "0.3.0");
            let during = newest(&path(dir.path())).unwrap();
            assert_eq!(
                (during.outcome.as_str(), during.step.as_str()),
                ("running", "relaunch")
            );
            Ok(())
        };
        assert!(settle_newest(&p, "0.3.0", &Ctx::default(), Some(&mut back)).is_none());
        assert_eq!(newest(&p).unwrap().outcome, "installed");

        let id = begin(&p, TRIGGER_BADGE, "0.3.0", "0.3.1");
        set_step(&p, &id, STEP_RELAUNCH);
        note(
            &p,
            &id,
            "the server's restart after the install failed: launchctl: no such service",
        );
        let mut refused = |_: &Attempt| -> Result<(), Failure> {
            Err(Failure::new(
                STEP_RELAUNCH,
                LOGIN_ITEM_UNSIGNED,
                "the server did not answer after the update to 0.3.1; login_item_unsigned: x",
            ))
        };
        let failed = settle_newest(&p, "0.3.1", &Ctx::default(), Some(&mut refused)).unwrap();
        assert_eq!(
            (
                failed.outcome.as_str(),
                failed.step.as_str(),
                failed.code.as_str()
            ),
            ("failed", "relaunch", "login_item_unsigned")
        );
        assert!(
            failed.detail.contains("login_item_unsigned")
                && failed.detail.contains("launchctl: no such service"),
            "{}",
            failed.detail
        );
        assert!(failed.fix.contains("codesign"));
        assert_eq!(newest(&p).unwrap(), failed);
        // the app itself did not come back on its release: no wait for the server
        let id = begin(&p, TRIGGER_BADGE, "0.3.1", "0.3.2");
        set_step(&p, &id, STEP_RELAUNCH);
        let mut never = |_: &Attempt| -> Result<(), Failure> { panic!("no wait") };
        let failed = settle_newest(&p, "0.3.1", &Ctx::default(), Some(&mut never)).unwrap();
        assert_eq!(failed.code, "relaunch_failed");
    }

    /// The agent starts while the app waits for the server, and settles the attempt as installed
    /// (it sees the release alone): the server that never came back is what the record says. A
    /// failure another process wrote stays.
    #[test]
    fn a_server_that_is_not_back_replaces_the_agents_installed() {
        for (theirs, kept) in [(INSTALLED, LOGIN_ITEM_UNSIGNED), (FAILED, RELAUNCH_FAILED)] {
            let dir = tempfile::tempdir().unwrap();
            let p = path(dir.path());
            let id = begin(&p, TRIGGER_BADGE, "0.3.0", "0.3.1");
            set_step(&p, &id, STEP_RELAUNCH);
            let mut back = |_: &Attempt| -> Result<(), Failure> {
                update(&p, &id, |a| {
                    a.outcome = theirs.into();
                    if theirs == FAILED {
                        a.code = RELAUNCH_FAILED.into();
                    }
                });
                Err(Failure::new(
                    STEP_RELAUNCH,
                    LOGIN_ITEM_UNSIGNED,
                    "no answer",
                ))
            };
            let told = settle_newest(&p, "0.3.1", &Ctx::default(), Some(&mut back)).unwrap();
            assert_eq!(told.code, LOGIN_ITEM_UNSIGNED);
            let a = newest(&p).unwrap();
            assert_eq!((a.outcome.as_str(), a.code.as_str()), (FAILED, kept));
        }
    }

    /// The agent settled the refusal, and the release was installed by hand before the app
    /// started to tell it: nothing is said of the disk.
    #[test]
    fn a_refusal_is_not_told_once_the_release_runs() {
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let id = begin(&p, TRIGGER_BADGE, "0.3.0", "0.3.1");
        set_step(&p, &id, STEP_INSTALL);
        std::fs::write(refused_path(&p), "0.3.1").unwrap();
        settle_newest_for_agent_on(&p, "0.3.0", &Ctx::default(), true);
        assert_eq!(newest(&p).unwrap().code, DISK_FULL);
        assert!(settle_newest_on(&p, "0.3.1", &Ctx::default(), None, true).is_none());
        assert!(!refused_path(&p).exists());
    }

    // The wait for the server: its release (or a newer one) ends it; silence, or an older
    // release, for SERVER_QUIET fails it; a server still starting (its supervisor answers)
    // holds the quiet clock, up to SERVER_BUSY in all.
    #[test]
    fn the_wait_for_the_server() {
        let run = |answers: &[Seen]| {
            let clock = std::cell::Cell::new(Duration::ZERO);
            let mut i = 0;
            let res = wait_for_server(
                "0.3.0",
                || {
                    let s = answers[i.min(answers.len() - 1)].clone();
                    i += 1;
                    s
                },
                || clock.get(),
                |d| clock.set(clock.get() + d),
            );
            (res, clock.get())
        };
        let on = |v: &str| Seen::On(v.into());
        assert_eq!(run(&[Seen::Silent, Seen::Busy, on("0.3.0")]).0, Ok(()));
        assert_eq!(run(&[on("0.3.1")]).0, Ok(()));
        let (res, took) = run(&[Seen::Silent]);
        assert_eq!(res, Err(Seen::Silent));
        assert_eq!(took, SERVER_QUIET);
        let (res, took) = run(&[on("0.3.0-rc.5")]);
        assert_eq!(res, Err(on("0.3.0-rc.5")));
        assert_eq!(took, SERVER_QUIET);
        let (res, took) = run(&[Seen::Busy]);
        assert_eq!(res, Err(Seen::Busy));
        assert_eq!(took, SERVER_BUSY);
        // busy, then quiet: the quiet clock starts when it goes quiet
        let mut answers = vec![Seen::Busy; 10];
        answers.push(Seen::Silent);
        let (res, took) = run(&answers);
        assert_eq!(res, Err(Seen::Silent));
        assert_eq!(took, SERVER_POLL * 10 + SERVER_QUIET);
    }

    #[test]
    fn releases_in_order() {
        for (have, want, ok) in [
            ("0.3.0", "0.3.0", true),
            ("v0.3.0", "0.3.0", true),
            ("0.3.1", "0.3.0", true),
            ("0.3.0", "0.3.0-rc.7", true),
            ("0.3.0-rc.10", "0.3.0-rc.7", true),
            ("0.3.0-rc.5", "0.3.0", false),
            ("0.3.0-rc.5", "0.3.0-rc.6", false),
            ("0.2.9", "0.3.0", false),
            ("1.0.0-beta", "1.0.0-alpha.1", true),
            ("1.0.0-alpha", "1.0.0-alpha.1", false),
            ("dev", "dev", true),
            ("dev", "0.3.0", false),
        ] {
            assert_eq!(at_least(have, want), ok, "{have} >= {want}");
        }
    }

    #[test]
    fn a_detail_without_signed_queries_and_capped() {
        let raw = "error sending request for url (https://objects.githubusercontent.com/x/y.tar.gz?X-Amz-Algorithm=AWS4&X-Amz-Signature=abc123&sig=zzz): connection reset; see http://h/p?q=1 and \"https://e.com/a?b=c\"";
        assert_eq!(
            clean_detail(raw),
            "error sending request for url (https://objects.githubusercontent.com/x/y.tar.gz): connection reset; see http://h/p and \"https://e.com/a\""
        );
        let c = clean_detail(&"é".repeat(DETAIL_MAX));
        assert!(
            c.len() <= DETAIL_MAX + '…'.len_utf8() && c.ends_with('…'),
            "{}",
            c.len()
        );
        assert_eq!(clean_detail("short"), "short");
        // the punctuation after a query is the sentence's, and stays
        assert_eq!(
            clean_detail("GET https://x/a.tar.gz?sig=s3cret): 403"),
            "GET https://x/a.tar.gz): 403"
        );
        assert_eq!(
            clean_detail("GET https://x/a.tar.gz?sig=s3cret: 403; then https://y/b?t=1."),
            "GET https://x/a.tar.gz: 403; then https://y/b."
        );
        // on write, on read, and in app.log
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let id = begin(&p, TRIGGER_BADGE, "1.0.0", "1.1.0");
        fail(
            &p,
            &id,
            &Failure::new(STEP_DOWNLOAD, DOWNLOAD_FAILED, "x".repeat(100_000)),
        );
        assert!(newest(&p).unwrap().detail.len() <= DETAIL_MAX + 3);
        let mut big = newest(&p).unwrap();
        big.detail = format!("https://a/b?sig=1 {}", "y".repeat(10_000));
        std::fs::write(
            &p,
            serde_json::to_vec(&Record {
                attempts: vec![big],
            })
            .unwrap(),
        )
        .unwrap();
        let back = newest(&p).unwrap();
        assert!(back.detail.starts_with("https://a/b y") && back.detail.len() <= DETAIL_MAX + 3);
        let now = UNIX_EPOCH + Duration::from_secs(1_792_819_800);
        append_log(
            dir.path(),
            &format!("fetch https://a/b?sig=1 {}", "z".repeat(5000)),
            now,
        )
        .unwrap();
        let text = std::fs::read_to_string(dir.path().join("app.log")).unwrap();
        let line: serde_json::Value = serde_json::from_str(text.trim()).unwrap();
        assert_eq!(line["ts"], "2026-10-24T05:30:00Z");
        let said = line["attrs"]["text"].as_str().unwrap();
        assert!(said.starts_with("fetch https://a/b z") && said.len() < DETAIL_MAX + 4);
    }

    #[test]
    fn every_code_from_the_words_of_the_error() {
        let none = Ctx::default();
        let cases: &[(&str, &str, Ctx, &str)] = &[
            (STEP_CHECK, "error sending request for url (https://github.com/...): dns error: failed to lookup address information", none, NO_NETWORK),
            (STEP_DOWNLOAD, "error trying to connect: tcp connect error: Connection refused (os error 111)", none, NO_NETWORK),
            (STEP_DOWNLOAD, "operation timed out", none, NO_NETWORK),
            (STEP_CHECK, "Could not fetch a valid release JSON from the remote", none, FEED_NOT_FOUND),
            (STEP_CHECK, "Download request failed with status: 404 Not Found", none, FEED_NOT_FOUND),
            (STEP_DOWNLOAD, "Download request failed with status: 404 Not Found", none, ASSET_NOT_FOUND),
            (STEP_VERIFY, "The signature could not be verified with the public key", none, SIGNATURE_MISMATCH),
            (STEP_INSTALL, "needs_admin: /Applications/Maktaba.app cannot be replaced", none, NEEDS_ADMIN),
            (STEP_INSTALL, "Permission denied (os error 13)", Ctx { needs_admin: true, ..none }, NEEDS_ADMIN),
            (STEP_INSTALL, "Permission denied (os error 13)", none, NOT_WRITABLE),
            (STEP_INSTALL, "Access is denied. (os error 5)", none, NOT_WRITABLE),
            (STEP_INSTALL, "Read-only file system (os error 30)", Ctx { translocated: true, ..none }, TRANSLOCATED),
            (STEP_INSTALL, "/private/var/folders/x/AppTranslocation/1234/d/Maktaba.app: busy", none, TRANSLOCATED),
            (STEP_RELAUNCH, "the bundle carries com.apple.quarantine", none, QUARANTINED),
            (STEP_DOWNLOAD, "No space left on device", none, DISK_FULL),
            (STEP_DOWNLOAD, "There is not enough space on the disk.", none, DISK_FULL),
            (
                STEP_INSTALL,
                "the installer exited with code 2",
                none,
                if cfg!(target_os = "linux") {
                    INSTALLER_EXIT
                } else {
                    INSTALL_FAILED
                },
            ),
            (STEP_INSTALL, "login_item_unsigned: the app is not code-signed", none, LOGIN_ITEM_UNSIGNED),
            (STEP_CHECK, "something new", none, CHECK_FAILED),
            (STEP_DOWNLOAD, "something new", none, DOWNLOAD_FAILED),
            (STEP_VERIFY, "something new", none, DOWNLOAD_FAILED),
            (STEP_INSTALL, "binary for the current target not found in the archive", none, INSTALL_FAILED),
        ];
        for (step, msg, ctx, want) in cases {
            assert_eq!(classify_text(step, msg, ctx), *want, "{step}: {msg}");
        }
    }

    #[test]
    fn every_code_from_the_updaters_errors() {
        use tauri_plugin_updater::Error as E;
        let none = Ctx::default();
        let json_err = serde_json::from_str::<serde_json::Value>("{").unwrap_err();
        let cases: Vec<(&'static str, E, Ctx, &str)> = vec![
            (STEP_CHECK, E::ReleaseNotFound, none, FEED_NOT_FOUND),
            (STEP_CHECK, E::Serialization(json_err), none, FEED_INVALID),
            (STEP_CHECK, E::EmptyEndpoints, none, FEED_INVALID),
            (
                STEP_CHECK,
                E::TargetNotFound("darwin-aarch64".into()),
                none,
                ASSET_NOT_FOUND,
            ),
            (
                STEP_DOWNLOAD,
                E::Network("Download request failed with status: 404 Not Found".into()),
                none,
                ASSET_NOT_FOUND,
            ),
            (
                STEP_DOWNLOAD,
                E::Network("Download request failed with status: 502 Bad Gateway".into()),
                none,
                DOWNLOAD_FAILED,
            ),
            (
                STEP_VERIFY,
                E::MissingSignedVersion,
                none,
                SIGNATURE_MISMATCH,
            ),
            (
                STEP_VERIFY,
                E::SignedVersionMismatch {
                    signed: "0.2.0".into(),
                    announced: "0.3.0".into(),
                },
                none,
                SIGNATURE_MISMATCH,
            ),
            (
                STEP_VERIFY,
                E::SignatureUtf8("x".into()),
                none,
                SIGNATURE_MISMATCH,
            ),
            (
                STEP_INSTALL,
                E::Io(std::io::ErrorKind::PermissionDenied.into()),
                none,
                NOT_WRITABLE,
            ),
            (
                STEP_INSTALL,
                E::Io(std::io::ErrorKind::PermissionDenied.into()),
                Ctx {
                    needs_admin: true,
                    ..none
                },
                NEEDS_ADMIN,
            ),
            (
                STEP_INSTALL,
                E::Io(std::io::ErrorKind::PermissionDenied.into()),
                Ctx {
                    translocated: true,
                    ..none
                },
                TRANSLOCATED,
            ),
            (
                STEP_DOWNLOAD,
                E::Io(std::io::Error::from_raw_os_error(if cfg!(windows) {
                    112
                } else {
                    28
                })),
                none,
                DISK_FULL,
            ),
            (
                STEP_INSTALL,
                E::TempDirNotOnSameMountPoint,
                Ctx {
                    translocated: true,
                    ..none
                },
                TRANSLOCATED,
            ),
            (
                STEP_INSTALL,
                E::TempDirNotOnSameMountPoint,
                none,
                NOT_WRITABLE,
            ),
            (STEP_INSTALL, E::AuthenticationFailed, none, NEEDS_ADMIN),
            (STEP_INSTALL, E::DebInstallFailed, none, INSTALLER_EXIT),
            (STEP_INSTALL, E::PackageInstallFailed, none, INSTALLER_EXIT),
            (
                STEP_INSTALL,
                E::PreviousAppNotRestored("/private/var/folders/x/T/Maktaba.app".into()),
                none,
                PREVIOUS_APP_NOT_RESTORED,
            ),
            (
                STEP_INSTALL,
                E::BinaryNotFoundInArchive,
                none,
                INSTALL_FAILED,
            ),
        ];
        for (step, e, ctx, want) in &cases {
            assert_eq!(classify_updater(step, e, ctx), *want, "{step}: {e}");
        }
    }

    #[test]
    fn the_cause_of_an_error_says_why() {
        use tauri_plugin_updater::Error as E;
        let inner = std::io::Error::other("dns error: failed to lookup address information");
        let wrapped = E::Io(std::io::Error::other(Chained(
            "error sending request for url",
            inner,
        )));
        let f = of_updater(STEP_CHECK, &wrapped, &Ctx::default());
        assert_eq!(f.code, NO_NETWORK, "{}", f.detail);
        assert!(f.detail.contains("dns error"), "{}", f.detail);
        assert!(!f.fix.is_empty());
        let t = of_text(
            STEP_INSTALL,
            "Permission denied (os error 13)",
            &Ctx {
                needs_admin: true,
                ..Ctx::default()
            },
        );
        assert_eq!((t.step, t.code), (STEP_INSTALL, NEEDS_ADMIN));
    }

    #[derive(Debug)]
    struct Chained(&'static str, std::io::Error);
    impl std::fmt::Display for Chained {
        fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
            f.write_str(self.0)
        }
    }
    impl std::error::Error for Chained {
        fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
            Some(&self.1)
        }
    }

    #[test]
    fn an_attempt_called_off_or_with_nothing_newer() {
        let dir = tempfile::tempdir().unwrap();
        let p = path(dir.path());
        let a = begin(&p, TRIGGER_ORDER, "1.0.0", "1.1.0");
        cancel(&p, &a);
        assert_eq!(newest(&p).unwrap().outcome, "cancelled");
        let b = begin(&p, TRIGGER_BADGE, "1.0.0", "");
        discard(&p, &b);
        assert_eq!(read(&p).len(), 1);
    }

    #[cfg(unix)]
    #[test]
    fn a_read_only_place_is_the_translocation_on_a_mac() {
        let ro = std::io::Error::from_raw_os_error(30);
        assert_eq!(
            classify_io(
                STEP_INSTALL,
                &ro,
                &Ctx {
                    translocated: true,
                    ..Ctx::default()
                }
            ),
            TRANSLOCATED
        );
        assert_eq!(
            classify_io(STEP_INSTALL, &ro, &Ctx::default()),
            NOT_WRITABLE
        );
    }

    #[test]
    fn translocation_is_seen_in_the_apps_path() {
        assert!(is_translocated(Path::new(
            "/private/var/folders/ab/T/AppTranslocation/0E5B/d/Maktaba.app/Contents/MacOS/Maktaba"
        )));
        assert!(!is_translocated(Path::new(
            "/Applications/Maktaba.app/Contents/MacOS/Maktaba"
        )));
    }

    #[test]
    fn fixes_for_the_codes_a_person_mends() {
        for code in [
            NO_NETWORK,
            DISK_FULL,
            NEEDS_ADMIN,
            TRANSLOCATED,
            QUARANTINED,
            LOGIN_ITEM_UNSIGNED,
            PREVIOUS_APP_NOT_RESTORED,
        ] {
            assert!(!fix_for(code).is_empty(), "{code}");
        }
        assert!(fix_for(QUARANTINED).starts_with("xattr -dr com.apple.quarantine"));
        assert!(fix_for(LOGIN_ITEM_UNSIGNED).contains("--identifier com.hamzalabs.maktaba"));
        assert_eq!(fix_for(CHECK_FAILED), "");
    }

    #[test]
    fn times_are_rfc3339_in_utc() {
        assert_eq!(rfc3339(UNIX_EPOCH), "1970-01-01T00:00:00Z");
        assert_eq!(
            rfc3339(UNIX_EPOCH + Duration::from_secs(1_792_819_800)),
            "2026-10-24T05:30:00Z"
        );
        assert_eq!(
            rfc3339(UNIX_EPOCH + Duration::from_secs(951_868_799)),
            "2000-02-29T23:59:59Z"
        );
    }

    #[test]
    fn the_records_times_read_back() {
        let t = UNIX_EPOCH + Duration::from_secs(1_792_819_800);
        assert_eq!(parse_rfc3339("2026-10-24T05:30:00Z"), Some(t));
        assert_eq!(parse_rfc3339("2026-10-24T05:30:00.123456Z"), Some(t));
        assert_eq!(parse_rfc3339("2026-10-24T08:30:00+03:00"), Some(t));
        assert_eq!(parse_rfc3339("2026-10-24T00:30:00-05:00"), Some(t));
        assert_eq!(
            parse_rfc3339("2000-02-29T23:59:59Z")
                .map(rfc3339)
                .as_deref(),
            Some("2000-02-29T23:59:59Z")
        );
        for bad in [
            "",
            "yesterday",
            "2026-13-24T05:30:00Z",
            "2026-10-24 05:30",
            "2026-10-24T05:30:00",
        ] {
            assert_eq!(parse_rfc3339(bad), None, "{bad}");
        }
    }

    #[test]
    fn see_the_logs_opens_the_attempts_time_on_the_logs_page() {
        let failed = Attempt {
            at: "2026-10-24T05:30:00Z".into(),
            ended_at: "2026-10-24T05:31:12Z".into(),
            to: "0.3.0-rc.6".into(),
            outcome: FAILED.into(),
            ..Attempt::default()
        };
        assert_eq!(
            logs_url("http://127.0.0.1:8080/", &failed),
            "http://127.0.0.1:8080/admin/logs?since=2026-10-24T05%3A28%3A00Z&until=2026-10-24T05%3A33%3A12Z"
        );
        // its end not known: two minutes after it began
        let early = Attempt {
            at: "2026-10-24T05:30:00Z".into(),
            ..Attempt::default()
        };
        assert_eq!(
            logs_url("http://localhost:8080", &early),
            "http://localhost:8080/admin/logs?since=2026-10-24T05%3A28%3A00Z&until=2026-10-24T05%3A32%3A00Z"
        );
        // still running: until now, and two minutes on
        let running = Attempt {
            outcome: RUNNING.into(),
            ..early.clone()
        };
        let now = parse_rfc3339("2026-10-24T05:41:30Z").unwrap();
        assert_eq!(
            logs_url_at("http://localhost:8080", &running, now),
            "http://localhost:8080/admin/logs?since=2026-10-24T05%3A28%3A00Z&until=2026-10-24T05%3A43%3A30Z"
        );
        // a time that does not read: the page as it is (never a search: most of an
        // update's lines do not name its release)
        let odd = Attempt {
            at: "soon".into(),
            to: "1.0.0 beta&x=1".into(),
            ..Attempt::default()
        };
        assert_eq!(logs_url("http://h/", &odd), "http://h/admin/logs");
        assert_eq!(
            logs_url("http://h", &Attempt::default()),
            "http://h/admin/logs"
        );
    }

    #[test]
    fn the_log_keeps_one_line_per_event_and_rotates() {
        let dir = tempfile::tempdir().unwrap();
        let now = UNIX_EPOCH + Duration::from_secs(1_792_819_800);
        append_log(dir.path(), "update app-1: begin\nsecond line", now).unwrap();
        let text = std::fs::read_to_string(dir.path().join("app.log")).unwrap();
        assert!(text.ends_with("}\n") && text.lines().count() == 1);
        let line: serde_json::Value = serde_json::from_str(text.trim()).unwrap();
        assert_eq!(line["attrs"]["text"], "update app-1: begin second line");
        std::fs::write(
            dir.path().join("app.log"),
            vec![b'x'; (LOG_ROTATE_BYTES + 1) as usize],
        )
        .unwrap();
        append_log(dir.path(), "after", now).unwrap();
        assert!(dir.path().join("app.log.1").exists());
        let after: serde_json::Value = serde_json::from_str(
            std::fs::read_to_string(dir.path().join("app.log"))
                .unwrap()
                .trim(),
        )
        .unwrap();
        assert_eq!(after["attrs"]["text"], "after");
    }

    // Epic 53 story 53.01 T02: an app.log line has the shared schema's fields, its level
    // from applog's prefix, and its text scrubbed with the shared list.
    #[test]
    fn an_app_log_line_is_a_shared_schema_line() {
        let now = UNIX_EPOCH + Duration::from_secs(1_792_819_800);
        let line: serde_json::Value = serde_json::from_str(&log_line(
            "warn: the order's state: open /Users/sara/x?token=abc (denied)",
            now,
        ))
        .unwrap();
        assert_eq!(line["level"], "warn");
        assert_eq!(line["service"], "desktop");
        assert_eq!(line["msg"], "raw_line");
        assert_eq!(line["ts"], "2026-10-24T05:30:00Z");
        assert!(line["app_version"].is_string() && line["platform"].is_string());
        assert_eq!(
            line["attrs"]["text"],
            "the order's state: open ~/x?token=[REDACTED] (denied)"
        );
        let panic: serde_json::Value =
            serde_json::from_str(&log_line("error: panic in thread main: boom", now)).unwrap();
        assert_eq!(
            (panic["level"].as_str(), panic["msg"].as_str()),
            (Some("error"), Some("panic"))
        );
        let info: serde_json::Value = serde_json::from_str(&log_line("plain words", now)).unwrap();
        assert_eq!(info["level"], "info");
    }
}
