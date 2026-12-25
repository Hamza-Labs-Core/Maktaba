// The app around the server (Epic 36 stories 36.5 / 36.6 on a Mac, Epic 38
// story 38.3 on Windows, Epic 39 story 39.8 on Linux): the menu-bar / tray
// item, the status poller, and the commands the setup screens
// (web/src/pages/Setup/) call. Pure decisions live in status.rs, tray.rs,
// mode.rs and setup.rs; this file is the glue to tauri. The OS side
// (launchd / the sign-in task / the systemd user unit) is agent.rs.
use std::collections::HashSet;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::{Duration, Instant};

use serde::Serialize;
use serde_json::Value;
use tauri::{
    image::Image,
    ipc::Channel,
    menu::{Menu, MenuItem, PredefinedMenuItem},
    tray::TrayIconBuilder,
    AppHandle, Emitter, Manager, Wry,
};
use tauri_plugin_dialog::{DialogExt, MessageDialogKind};
use tauri_plugin_notification::{Action as NoticeAction, ActionType, NotificationExt};
use tauri_plugin_updater::{Update, UpdaterBuilder, UpdaterExt};

use crate::agent::{self, Action, BundlePaths, LoginItem};
use crate::applog::{self, Locked};
use crate::attempts::{self, Failure};
use crate::autoinstall;
use crate::flavour;
use crate::lang::{self, Lang};
use crate::mode::{self, AppMode, Target};
use crate::ownwindows::{self, Kind};
use crate::recovery;
use crate::setup::{self, Progress, StepError};
use crate::status::{self, Probe, Quiet, ServerStatus, StatusView};
use crate::statusview::{self, StatusWindowView, UpdateView};
use crate::tray::{self, Entry};
use crate::webcache;

const TRAY_ID: &str = "main";
const POLL_EVERY: Duration = Duration::from_secs(3);
const UPDATE_CHECK_EVERY: Duration = Duration::from_secs(6 * 60 * 60);
/// The longest an update's check or download may take (the updater's request timeout).
const DOWNLOAD_TIMEOUT: Duration = Duration::from_secs(45 * 60);
/// A download that gets no byte for this long has stalled: it stops with the reason.
const DOWNLOAD_STALL: Duration = Duration::from_secs(120);
/// How often the Linux app asks whether its server runs a newer release than it (catch-up).
#[cfg(target_os = "linux")]
const CATCH_UP_EVERY: Duration = Duration::from_secs(10 * 60);

/// Where the app keeps its state (mode.json, the window's cache record): the
/// app's config folder; on Windows its local data folder
/// (%LOCALAPPDATA%\com.hamzalabs.maktaba), not the roaming one.
pub(crate) fn state_dir(app: &AppHandle) -> PathBuf {
    #[cfg(windows)]
    if let Ok(local) = app.path().app_local_data_dir() {
        return local;
    }
    app.path()
        .app_config_dir()
        .unwrap_or_else(|_| PathBuf::from("."))
}

/// Where mode.json is kept (state_dir); on Windows it was in the roaming
/// config folder before, and is moved from there once (mode::adopt).
fn mode_path(app: &AppHandle) -> PathBuf {
    let path = state_dir(app).join("mode.json");
    #[cfg(windows)]
    if let Ok(roaming) = app.path().app_config_dir() {
        if let Err(e) = mode::adopt(&roaming.join("mode.json"), &path, agent::registered_here()) {
            applog::warn("mode.json could not be moved from the roaming folder", e);
        }
    }
    path
}

/// Make the window (lib.rs setup, before init): its caches are cleared first on
/// a release's first start (webcache.rs); hidden when the app starts in its tray.
pub fn open_window(app: &AppHandle, hidden: bool) -> tauri::Result<()> {
    let stamp = webcache::Stamp::new(state_dir(app).join(webcache::STAMP_FILE));
    // story 13.13: a machine not set up shows its setup window (setup_at_start); the main
    // window waits hidden until the setup opens a server
    let setup = launch_setup(app);
    webcache::open_main(
        app,
        &bundled_url(app),
        stamp,
        &own_version(app),
        hidden || setup,
    )
}

/// Whether the app starts on its setup (no saved mode): read before the shell is made.
pub fn launch_setup(app: &AppHandle) -> bool {
    mode::start_target(mode::load(&mode_path(app)).as_ref(), server_bin().is_some())
        == Target::Setup
}

/// The bundled maktaba-server, when this build carries the server. MAKTABA_SERVER_BIN points
/// a dev build (`tauri dev`, outside Maktaba.app) at a maktaba-server to run setup against.
fn server_bin() -> Option<PathBuf> {
    std::env::var_os("MAKTABA_SERVER_BIN")
        .map(PathBuf::from)
        .or_else(|| {
            let exe = std::env::current_exe().ok()?;
            let paths = BundlePaths::from_exe(&exe)?;
            paths.payload_present().then(|| paths.server_bin())
        })
}

/// Story 13.13: at start, a machine that is not set up runs its setup in its own window, and
/// the main window stays hidden (the window-state plugin may have shown it). Started at
/// sign-in only the tray shows; Open Maktaba brings the setup window.
pub fn setup_at_start(app: &AppHandle, hidden: bool) {
    if shell(app).target() != Target::Setup {
        return;
    }
    ownwindows::claim_setup(app);
    if let Some(w) = app.get_webview_window(webcache::MAIN) {
        let _ = w.hide();
    }
    if !hidden {
        ownwindows::show(app, Kind::Setup);
    } else if shell(app).server_bin.is_some() {
        // made hidden: its page re-registers a server this machine already runs (a reset
        // config dir), as the main window's did, with only the tray showing
        ownwindows::prepare_setup(app);
    }
}

/// Whether this machine is not set up (the setup window is the app's window): the menu bar's
/// Big Screen does nothing then.
pub(crate) fn setup_running(app: &AppHandle) -> bool {
    app.try_state::<Shell>()
        .is_some_and(|sh| sh.target() == Target::Setup)
}

/// The setup window could not be made: the main window shows the setup screens (its page
/// asks again what to show), and shows when `show`.
pub(crate) fn setup_in_main(app: &AppHandle, show: bool) {
    if let Err(e) = navigate_main(app, &bundled_url(app)) {
        applog::warn("the window could not show the setup screens", e);
    }
    if show {
        if let Some(w) = app.get_webview_window(webcache::MAIN) {
            let _ = w.show();
            let _ = w.set_focus();
        }
    }
}

/// The shell's words (the system's language).
pub(crate) fn words(app: &AppHandle) -> &'static lang::Words {
    shell(app).lang.words()
}

/// A status window's button that is a tray item: as a click on it.
pub(crate) fn act_as_tray(app: &AppHandle, id: &str) {
    on_tray_event(app, id);
}

/// A page of this machine's web app in the main window (the status window's Libraries and
/// Devices).
pub(crate) fn open_local_page(app: &AppHandle, path: &str) -> Result<(), String> {
    let Some(AppMode::Server { web_url, .. }) = shell(app).mode() else {
        return Err("this machine does not run the server".into());
    };
    navigate_main(app, &format!("{}{path}", web_url.trim_end_matches('/')))?;
    focus_main(app);
    Ok(())
}

/// The status window's release on its way: the home's order (it installs by itself), else an
/// update this app installs on a click (`ready`: the Linux app catching up with its server, the
/// release `own`).
fn update_view(
    order: Option<&autoinstall::Shown>,
    ready: bool,
    own: Option<String>,
    installing: bool,
) -> Option<UpdateView> {
    match order {
        Some(order) => Some(UpdateView::of_order(order)),
        None if ready => Some(UpdateView {
            version: own.unwrap_or_default(),
            by: String::new(),
            installing,
            install: true,
        }),
        None => None,
    }
}

/// What the status window shows (statusview.rs): the status as the tray has it, the last
/// snapshot's parts, and a release on its way.
pub(crate) fn status_window_view(app: &AppHandle) -> StatusWindowView {
    let sh = shell(app);
    let snap = sh.snapshot.locked().clone();
    let own = sh
        .catch_up
        .locked()
        .clone()
        .or_else(|| sh.update_version.locked().clone());
    let update = update_view(
        autoinstall::shown(sh.order.locked().as_ref()).as_ref(),
        sh.update_ready.load(Ordering::SeqCst),
        own,
        sh.installing.load(Ordering::SeqCst),
    );
    let status = sh.status.locked().clone();
    StatusWindowView {
        status,
        host: snap.as_ref().map(|s| s.host.clone()).unwrap_or_default(),
        version: own_version(app),
        since: snap.as_ref().and_then(|s| s.started_at.clone()),
        parts: statusview::parts(snap.as_ref()),
        update,
    }
}

pub struct Shell {
    mode_path: PathBuf,
    mode: Mutex<Option<AppMode>>,
    /// The bundled maktaba-server, when this build carries the server.
    server_bin: Option<PathBuf>,
    /// The feed key this app asks for first: darwin-aarch64-core when its payload is the
    /// core flavour (story 51.17), else None (the updater's own keys, the Full app's).
    core_feed_key: Option<String>,
    paused: AtomicBool,
    started_at: Mutex<Instant>,
    /// Since when the server has not answered (status::Quiet).
    quiet: Mutex<Quiet>,
    update_ready: AtomicBool,
    /// An install the home ordered is under way, or its staging (autoinstall.rs).
    installing: AtomicBool,
    staging: AtomicBool,
    /// The home's order as last read (the tray's item for it).
    order: Mutex<Option<autoinstall::Request>>,
    /// The orders an OS notification was shown for (one per order, by run).
    notified: Mutex<HashSet<String>>,
    /// The release the Linux app older than its server catches up with
    /// (autoinstall::catch_up): the only update an app that runs the server
    /// installs of its own.
    catch_up: Mutex<Option<String>>,
    /// The app's own repository (its updater endpoint's): only its release feeds are
    /// trusted (autoinstall::own_repo).
    repo: String,
    /// The release the app's own feed offers (an app that runs no server): its update
    /// item's words and its one notification.
    update_version: Mutex<Option<String>>,
    /// The download under way: its release, the bytes so far, and the size when known
    /// (the update item shows its progress).
    downloading: Mutex<Option<(String, u64, Option<u64>)>>,
    /// The Windows portable app (no installer of its own): its update opens the release
    /// page; the setup it would run installs another Maktaba beside it.
    portable: bool,
    /// When the Linux app last asked whether its server runs a newer release (catch-up).
    #[cfg_attr(not(target_os = "linux"), allow(dead_code))]
    catch_up_at: Mutex<Option<Instant>>,
    status: Mutex<StatusView>,
    /// The supervisor's last answer (the status window's parts, story 13.13); None while it
    /// does not answer.
    snapshot: Mutex<Option<status::Snapshot>>,
    menu: Mutex<Vec<Entry>>,
    /// The badge the tray icon shows now (tray::badge_color), and the plain
    /// icon it is drawn on (RGBA, width, height). Not on a Mac.
    badge: Mutex<Option<[u8; 3]>>,
    plain_icon: Mutex<Option<(Vec<u8>, u32, u32)>>,
    /// "Connect to another Maktaba…" was chosen: show setup until a mode is saved.
    force_setup: AtomicBool,
    /// The tray's language: the system's UI language when the app started.
    lang: Lang,
    /// One refresh at a time, so tray menus are queued in the order computed.
    refresh_lock: Mutex<()>,
}

impl Shell {
    pub fn new(app: &AppHandle) -> Self {
        let mode_path = mode_path(app);
        // MAKTABA_SERVER_BIN points a dev build (`tauri dev`, outside
        // Maktaba.app) at a maktaba-server to run setup against.
        // a locally built app (the placeholder updater key) can verify no release: every
        // update it is offered or ordered says so (attempts::LOCAL_BUILD)
        if attempts::set_local_build_from(updater_pubkey(app).as_deref()) {
            attempts::log("this app was built locally (no release key): it updates nothing itself");
        }
        let server_bin = server_bin();
        let core_feed_key = std::env::current_exe()
            .ok()
            .and_then(|exe| BundlePaths::from_exe(&exe))
            .and_then(|p| {
                let (os, arch) = flavour::here();
                flavour::core_key(flavour::of_payload(&p.server_dir).as_deref(), os, arch)
            });
        if let Some(k) = &core_feed_key {
            attempts::log(&format!(
                "a Core app: its updates come from the feed's {k}, else the Full key"
            ));
        }
        Self {
            mode: Mutex::new(mode::load(&mode_path)),
            mode_path,
            server_bin,
            core_feed_key,
            // a pause from before this window started (an update relaunched it)
            paused: AtomicBool::new(agent::paused_flag()),
            started_at: Mutex::new(Instant::now()),
            quiet: Mutex::new(Quiet::new(Instant::now())),
            update_ready: AtomicBool::new(false),
            installing: AtomicBool::new(false),
            staging: AtomicBool::new(false),
            order: Mutex::new(None),
            notified: Mutex::new(HashSet::new()),
            catch_up: Mutex::new(None),
            repo: own_repo(app),
            update_version: Mutex::new(None),
            downloading: Mutex::new(None),
            portable: portable_app(),
            catch_up_at: Mutex::new(None),
            status: Mutex::new(StatusView {
                status: ServerStatus::Starting,
                detail: None,
            }),
            snapshot: Mutex::new(None),
            menu: Mutex::new(Vec::new()),
            badge: Mutex::new(None),
            plain_icon: Mutex::new(None),
            force_setup: AtomicBool::new(false),
            refresh_lock: Mutex::new(()),
            lang: Lang::system(),
        }
    }

    fn mode(&self) -> Option<AppMode> {
        self.mode.locked().clone()
    }

    fn set_mode(&self, m: AppMode) -> Result<(), String> {
        mode::save(&self.mode_path, &m)
            .map_err(|e| format!("cannot save {}: {e}", self.mode_path.display()))?;
        *self.mode.locked() = Some(m);
        self.force_setup.store(false, Ordering::SeqCst);
        Ok(())
    }

    /// Forget client mode and go back to the setup screens.
    fn clear_mode(&self) -> Result<(), String> {
        match std::fs::remove_file(&self.mode_path) {
            Ok(()) => {}
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
            Err(e) => return Err(format!("cannot remove {}: {e}", self.mode_path.display())),
        }
        *self.mode.locked() = None;
        self.force_setup.store(true, Ordering::SeqCst);
        Ok(())
    }

    /// The menu bar shows server items: this Mac runs (or is setting up) the server.
    fn server_side(&self) -> bool {
        match self.mode() {
            Some(AppMode::Server { .. }) => true,
            Some(AppMode::Client { .. }) => false,
            None => self.server_bin.is_some(),
        }
    }

    fn target(&self) -> Target {
        if self.force_setup.load(Ordering::SeqCst) {
            return Target::Setup;
        }
        mode::start_target(self.mode().as_ref(), self.server_bin.is_some())
    }

    fn mark_started(&self) {
        self.paused.store(false, Ordering::SeqCst);
        agent::set_paused_flag(false);
        self.restart_grace();
    }

    /// "Unreachable" reads as starting again for a while (the server was
    /// switched to a new runtime), without touching a pause.
    fn restart_grace(&self) {
        *self.started_at.locked() = Instant::now();
    }

    fn mark_paused(&self) {
        self.paused.store(true, Ordering::SeqCst);
        agent::set_paused_flag(true);
    }

    /// The server's status with what it waits on, and the language model's
    /// line when the supervisor runs a model server.
    fn compute_status(&self) -> (StatusView, Option<String>) {
        let Some(AppMode::Server { supervisor_url, .. }) = self.mode() else {
            let view = StatusView {
                status: ServerStatus::SetupNeeded,
                detail: None,
            };
            *self.snapshot.locked() = None;
            return (view, None);
        };
        let addr = status::addr_of(&supervisor_url)
            .unwrap_or_else(|| status::DEFAULT_SUPERVISOR_ADDR.into());
        let probe = status::probe(&addr);
        let model = match &probe {
            Probe::Snapshot(s) => status::model_line(s.llm.as_ref(), self.lang.words()),
            Probe::Unreachable => None,
        };
        *self.snapshot.locked() = match &probe {
            Probe::Snapshot(s) => Some(s.clone()),
            Probe::Unreachable => None,
        };
        // a live agent (Windows, Linux) whose supervisor does not answer is
        // starting, until it has been quiet too long: then the log says why
        let alive = agent::agent_alive();
        let since_start = self.started_at.locked().elapsed();
        let answered = matches!(probe, Probe::Snapshot(_));
        let quiet_for = self
            .quiet
            .locked()
            .poll(Instant::now(), answered, alive)
            .min(since_start);
        let waiting = status::waiting(since_start, alive, quiet_for, || {
            agent::server_log_tail().and_then(|t| status::failure_in_log(&t))
        });
        let paused = self.paused.load(Ordering::SeqCst);
        let status = status::derive(true, paused, &waiting, &probe);
        // what a starting or failing process waits on; a server that does not
        // answer carries its reason in the status itself
        let detail = match status {
            ServerStatus::Starting | ServerStatus::Problem { .. } => status::waiting_on(&probe),
            _ => None,
        };
        (StatusView { status, detail }, model)
    }
}

fn shell(app: &AppHandle) -> tauri::State<'_, Shell> {
    app.state::<Shell>()
}

/// The tray menu's entries as they are now (story 13.12's panel shows the same), or the first
/// ones before the first status refresh.
pub(crate) fn tray_entries(app: &AppHandle) -> Vec<Entry> {
    let sh = shell(app);
    let now = sh.menu.locked().clone();
    if now.is_empty() {
        tray::entries(sh.lang, sh.server_side(), &ServerStatus::Starting, false)
    } else {
        now
    }
}

/// What the tray's panel draws (traypanel.rs): the tray's entries, its language, and the
/// status line's colour.
pub(crate) fn tray_panel_state(app: &AppHandle) -> crate::traypanel::PanelState {
    let sh = shell(app);
    let tone = panel_tone(sh.server_side(), &sh.status.locked().status);
    crate::traypanel::PanelState {
        lang: match sh.lang {
            Lang::En => "en",
            Lang::Ar => "ar",
        },
        tone,
        entries: crate::traypanel::panel_entries(&tray_entries(app)),
    }
}

/// The panel's status colour: none for an app that runs no server here.
fn panel_tone(server: bool, status: &ServerStatus) -> &'static str {
    if !server {
        return "none";
    }
    match status {
        ServerStatus::Running => "ok",
        ServerStatus::Starting => "busy",
        ServerStatus::SetupNeeded | ServerStatus::Paused | ServerStatus::Stopped => "idle",
        ServerStatus::Problem { .. } | ServerStatus::NotAnswering { .. } => "error",
    }
}

/// A tray item chosen in the panel: as a click on the tray menu.
pub(crate) fn choose_tray_item(app: &AppHandle, id: &str) {
    on_tray_event(app, id);
}

/// The app's name in the tray's language (the panel's; Linux has none).
#[cfg_attr(target_os = "linux", allow(dead_code))]
pub(crate) fn brand(app: &AppHandle) -> &'static str {
    shell(app).lang.words().brand
}

/// The app's own repository: the one its updater endpoints (tauri.conf.json, as built)
/// point at, else autoinstall::OWN_REPO.
fn own_repo(app: &AppHandle) -> String {
    let endpoints: Vec<String> = app
        .config()
        .plugins
        .0
        .get("updater")
        .and_then(|u| u.get("endpoints"))
        .and_then(|e| e.as_array())
        .map(|a| {
            a.iter()
                .filter_map(|v| v.as_str().map(String::from))
                .collect()
        })
        .unwrap_or_default();
    autoinstall::own_repo(endpoints.iter().map(String::as_str))
}

/// The updater's public key (tauri.conf.json plugins.updater.pubkey; the release build
/// stamps the real one, a local build keeps the placeholder).
fn updater_pubkey(app: &AppHandle) -> Option<String> {
    app.config()
        .plugins
        .0
        .get("updater")
        .and_then(|u| u.get("pubkey"))
        .and_then(|k| k.as_str())
        .map(String::from)
}

/// The Windows portable app: run from a folder no installer made (no uninstall.exe beside
/// it, which tauri's NSIS installer writes). Never on the Mac or Linux.
fn portable_app() -> bool {
    if !cfg!(windows) {
        return false;
    }
    std::env::current_exe()
        .ok()
        .and_then(|exe| exe.parent().map(|d| !d.join("uninstall.exe").exists()))
        .unwrap_or(false)
}

pub fn focus_main(app: &AppHandle) {
    // story 13.13: while this machine is not set up, the setup window is the app's window
    // (unless it could not be made this run: then the main window has the setup)
    let apart = app.try_state::<ownwindows::SetupApart>();
    let setup_window = apart.as_ref().is_some_and(|a| !a.failed());
    if setup_window && setup_running(app) {
        ownwindows::show(app, Kind::Setup);
        return;
    }
    // a main window whose page was told the setup runs elsewhere shows nothing: it asks again
    // (the setup saved a server, but could not open it)
    if apart.is_some_and(|a| a.take_told()) {
        if let Err(e) = navigate_main(app, &bundled_url(app)) {
            applog::warn("the window could not load the app's pages again", e);
        }
    }
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

fn navigate_main(app: &AppHandle, url: &str) -> Result<(), String> {
    let w = app.get_webview_window("main").ok_or("no main window")?;
    let url: tauri::Url = url.parse().map_err(|e| format!("bad address {url}: {e}"))?;
    // story 13.13: a new page asks for itself; what the last one was told no longer holds
    if let Some(apart) = app.try_state::<ownwindows::SetupApart>() {
        apart.take_told();
    }
    // while the window's caches are cleared (a release's first start) the load
    // waits for the clear's end
    let Some(url) = webcache::admit(app, url) else {
        return Ok(());
    };
    w.navigate(url).map_err(|e| e.to_string())
}

/// The bundled web app's own address (where DesktopGate runs).
fn bundled_url(app: &AppHandle) -> String {
    #[cfg(dev)]
    if let Some(u) = &app.config().build.dev_url {
        return u.to_string();
    }
    let _ = app;
    if cfg!(windows) {
        "http://tauri.localhost/".into()
    } else {
        "tauri://localhost/".into()
    }
}

/// An error dialog in the tray's language: `sentence`, then the programs' own
/// errors as they are (lang::error_message), in Maktaba's own dialog (shelldialog.rs).
fn show_error(app: &AppHandle, sentence: &str, errors: &[&str]) {
    // the dialog goes once it is closed: app.log keeps what it said
    applog::error(
        "dialog",
        lang::error_message(sentence, errors).replace("\n\n", ": "),
    );
    let lang = shell(app).lang;
    // story 13.11: Maktaba's own dialog; the system's message box only when it cannot open
    let content = error_content(lang, sentence, errors, &tray_entries(app));
    let message = lang::error_message(sentence, errors);
    crate::shelldialog::show(app, content, message, system_box);
}

/// The system's message box: Maktaba's own dialog could not be made, or its page never showed.
fn system_box(app: &AppHandle, message: String) {
    let lang = shell(app).lang;
    app.dialog()
        .message(message)
        .title(lang.words().brand)
        .kind(MessageDialogKind::Error)
        .show(|_| {});
}

/// The error dialog's words: the way to the logs only when the tray offers Open logs (a
/// machine that runs the server).
fn error_content(
    lang: Lang,
    sentence: &str,
    errors: &[&str],
    entries: &[Entry],
) -> crate::shelldialog::DialogContent {
    let logs = crate::traypanel::choosable(entries, "open-logs");
    crate::shelldialog::DialogContent::new(lang, sentence, errors, logs)
}

/// The record of this app's update attempts (attempts.rs: app-attempts.json beside the
/// home's order), where the server reads them for the Updates page.
fn attempts_path() -> Option<PathBuf> {
    agent::state_root().map(|r| attempts::path(&r))
}

/// The release this app is.
fn own_version(app: &AppHandle) -> String {
    app.package_info().version.to_string()
}

/// An OS notification that the update to `version` failed, and why (the menu says it too,
/// from the record, until the next attempt). Best effort: an error is only logged.
fn notify_failed(app: &AppHandle, version: &str, code: &str) {
    let sh = shell(app);
    // a click on it, or its button, sees the logs (notice_action)
    let shown = app
        .notification()
        .builder()
        .id(FAILED_NOTICE_ID)
        .action_type_id(FAILED_NOTICE_ACTIONS)
        .title(sh.lang.words().brand)
        .body(tray::failed_notice(sh.lang, version, code))
        .show();
    if let Err(e) = shown {
        attempts::log(&format!(
            "no notification for the failed update to {version}: {e}"
        ));
    }
}

/// The home's order says `state` (autoinstall::write_state). A state that cannot be
/// written leaves the home's run waiting on this machine: logged with its run and state.
fn order_state(path: &std::path::Path, req: &autoinstall::Request, state: &str, why: &str) {
    if let Err(e) = autoinstall::write_state(path, req, state, why) {
        applog::warn(
            &format!(
                "the home's order {} could not be marked {state} for {}",
                req.run_id, req.version
            ),
            e,
        );
    }
}

/// The error the home's order says for a failure (autoinstall::order_error: a failure a
/// person must mend starts with its code, which the server reads).
fn order_error(f: &Failure) -> String {
    autoinstall::order_error(f.code, &f.detail)
}

/// The failed update's notification: its id, its action type and its button ("See the
/// logs"), which a click on the notification itself does too.
const FAILED_NOTICE_ID: i32 = 3501;
const FAILED_NOTICE_ACTIONS: &str = "update-failed";
const SEE_LOGS_ACTION: &str = "logs";

/// The local server's web address, when this app runs the server (None in client mode:
/// no server here to show its logs).
fn local_web_url(app: &AppHandle) -> Option<String> {
    match shell(app).mode() {
        Some(AppMode::Server { web_url, .. }) => Some(web_url),
        _ => None,
    }
}

/// "See the logs": the web logs page of this machine's server at the newest attempt's
/// time, in the app's window (where it shows the server's pages); the log folder in
/// client mode, which has no server here, and when the server does not answer (its page
/// could not open: app.log and server.log say why).
fn see_logs(app: &AppHandle) -> Result<(), String> {
    let Some(web_url) = local_web_url(app) else {
        return agent::open_logs();
    };
    if status::server_version(&web_url).is_none() {
        attempts::log("see the logs: the server does not answer; the log folder");
        return agent::open_logs();
    }
    let last = attempts_path()
        .and_then(|p| attempts::newest(&p))
        .unwrap_or_default();
    let url = attempts::logs_url(&web_url, &last);
    attempts::log(&format!("see the logs: {url}"));
    focus_main(app);
    navigate_main(app, &url)
}

/// The web shell's menu id (web/src/lib/desktop.ts `KNOWN_MENU_IDS`) a tray item forwards
/// to, or none for an item the shell acts on itself.
pub fn web_menu_id(tray_id: &str) -> Option<&'static str> {
    Some(match tray_id {
        "media-play" => "media-play",
        "media-pause" => "media-pause",
        "tray-settings" => "preferences",
        // Epic 53 story 53.15: the web app's form
        "report-problem" => "report-problem",
        _ => return None,
    })
}

/// The local home's Components page (story 51.10): `<web_url>/settings/components`.
pub fn components_url(web_url: &str) -> String {
    format!("{}/settings/components", web_url.trim_end_matches('/'))
}

/// "Open Components": the local home's Components page in the browser, the way the
/// update log links open the logs page. Only a machine that runs the server offers it.
fn open_components(app: &AppHandle) -> Result<(), String> {
    let Some(web_url) = local_web_url(app) else {
        return Err("this app does not run a server here".into());
    };
    agent::open_path(std::ffi::OsStr::new(&components_url(&web_url)))
}

/// "Open recovery page" (Epic 53 story 53.04): a one-time link from this Mac's supervisor
/// opens the console signed in; with no supervisor answering, the page itself (the
/// launcher's can't-start page answers there when it cut the server off).
fn open_recovery(app: &AppHandle) -> Result<(), String> {
    let Some(AppMode::Server {
        web_url,
        supervisor_url,
        ..
    }) = shell(app).mode()
    else {
        return Err("this app does not run a server here".into());
    };
    let addr =
        status::addr_of(&supervisor_url).unwrap_or_else(|| status::DEFAULT_SUPERVISOR_ADDR.into());
    let url = recovery::link(&addr).unwrap_or_else(|| recovery::page_url(&web_url));
    agent::open_path(std::ffi::OsStr::new(&url))
}

/// A choice for the launcher that cut the server off (story 53.05).
fn start_choice(choice: &str) -> Result<(), String> {
    let root = agent::state_root().ok_or("no state folder")?;
    recovery::choose(&root, choice)
}

/// What the local server shows (attempts::wait_for_server): the release its api answers
/// on, its supervisor answering while its api does not yet (starting), or nothing.
fn server_seen(web_url: &str, supervisor_url: &str) -> attempts::Seen {
    if let Some(v) = status::server_version(web_url) {
        return attempts::Seen::On(v);
    }
    let busy = status::addr_of(supervisor_url)
        .is_some_and(|a| !matches!(status::probe(&a), status::Probe::Unreachable));
    if busy {
        attempts::Seen::Busy
    } else {
        attempts::Seen::Silent
    }
}

/// Why the server did not come back on `to` after the app's own update: what it showed
/// last; on a Mac where nothing answered, what its login item says (macOS refuses it for an
/// app without its code signature: login_item_unsigned); else the line of server.log that
/// says why, when one does.
fn server_not_back(to: &str, last: &attempts::Seen) -> Failure {
    let said = match last {
        attempts::Seen::On(v) => format!("the server still runs {v}, not {to}"),
        attempts::Seen::Busy => format!(
            "the server did not finish starting on {to} in {} minutes",
            attempts::SERVER_BUSY.as_secs() / 60
        ),
        attempts::Seen::Silent => format!("the server did not answer after the update to {to}"),
    };
    #[cfg(target_os = "macos")]
    if *last == attempts::Seen::Silent {
        if let Some(f) = login_item_failure(&said) {
            return f;
        }
    }
    let detail = match agent::server_log_tail().and_then(|t| status::failure_in_log(&t)) {
        Some(why) => format!("{said}: {why}"),
        None => said,
    };
    Failure::new(attempts::STEP_RELAUNCH, attempts::RELAUNCH_FAILED, detail)
}

/// The server's login item, when the server stays silent after the app's update (macOS):
/// registering it again says why macOS will not load it; a login item turned off in System
/// Settings says that.
#[cfg(target_os = "macos")]
fn login_item_failure(said: &str) -> Option<Failure> {
    let before = agent::login_item();
    // a registration macOS refuses while launchd has the job starts the job instead
    // (agent::on_refusal): not the login item's failure
    match agent::register_or_start() {
        Err(e) => {
            let code = if e.starts_with(attempts::LOGIN_ITEM_UNSIGNED) {
                attempts::LOGIN_ITEM_UNSIGNED
            } else {
                attempts::RELAUNCH_FAILED
            };
            Some(Failure::new(
                attempts::STEP_RELAUNCH,
                code,
                format!("{said}; the server's login item ({before:?}): {e}"),
            ))
        }
        Ok(agent::Synced::NeedsApproval) => Some(Failure::new(
            attempts::STEP_RELAUNCH,
            attempts::RELAUNCH_FAILED,
            format!(
                "{said}; the server's login item is turned off in System Settings, Login Items"
            ),
        )),
        Ok(_) => None,
    }
}

/// A click on one of this app's notifications (the plugin reports desktop clicks once a
/// handler exists): on the failed update's, or its "See the logs" button, the logs. Where
/// the platform does not say which notification was clicked, a click sees the logs while
/// the newest attempt is failed.
fn notice_action(app: &AppHandle, action: &str, notice: Option<i32>) {
    let failed_notice = notice == Some(FAILED_NOTICE_ID)
        || action == SEE_LOGS_ACTION
        || (notice.is_none()
            && attempts_path()
                .and_then(|p| attempts::newest(&p))
                .is_some_and(|a| a.outcome == attempts::FAILED));
    let result = if failed_notice {
        see_logs(app)
    } else {
        focus_main(app);
        Ok(())
    };
    if let Err(e) = result {
        attempts::log(&format!("the notification's logs could not be opened: {e}"));
    }
}

fn build_tray_menu(app: &AppHandle, entries: &[Entry]) -> tauri::Result<Menu<Wry>> {
    let menu = Menu::new(app)?;
    for e in entries {
        match e {
            Entry::Item { id, label, enabled } => {
                menu.append(&MenuItem::with_id(app, *id, label, *enabled, None::<&str>)?)?
            }
            Entry::Separator => menu.append(&PredefinedMenuItem::separator(app)?)?,
        }
    }
    Ok(menu)
}

/// The home's order to install a release (Epic 35, autoinstall.rs; decision D1 of
/// 2026-10-27: no click): staged and said when it comes, installed at the home's go by
/// itself. Read on every status poll and when the server opens the app with
/// maktaba://install-update.
pub fn install_requested(app: &AppHandle) {
    let sh = shell(app);
    let Some(root) = agent::state_root() else {
        return;
    };
    let path = autoinstall::request_path(&root);
    let req = autoinstall::read(&path);
    *sh.order.locked() = req.clone();
    let server_side = matches!(sh.mode(), Some(AppMode::Server { .. }));
    // Windows: the server agent answers the order, keeps what it stages and installs it
    // (agent_orders.rs: an update never waits for this window); the window only says it
    if cfg!(windows) && server_side {
        if let Some(r) = &req {
            notify_ready(app, r);
        }
        return;
    }
    let Some(r) = req else {
        // no order (withdrawn, or installed): what was staged goes
        autoinstall::clean_staged(&root, None);
        return;
    };
    let staged = autoinstall::staged_path(&root, &r.version);
    // a locally built app can take no release: the order says so at once (a machine that
    // needs a person: its release installed by hand once), recorded once per order
    if server_side
        && attempts::local_build()
        && r.by_app()
        && matches!(
            r.state.as_str(),
            autoinstall::ORDERED | autoinstall::STAGED | autoinstall::CLICKED | autoinstall::GO
        )
    {
        let f = attempts::local_build_failure(attempts::STEP_CHECK, &own_version(app));
        order_state(&path, &r, autoinstall::FAILED, &order_error(&f));
        if sh.notified.locked().insert(format!("local:{}", r.run_id)) {
            if let Some(rec) = attempts_path() {
                attempts::record_failed(
                    &rec,
                    attempts::TRIGGER_ORDER,
                    &own_version(app),
                    &r.version,
                    &f,
                );
            }
            notify_failed(app, &r.version, f.code);
        }
        return;
    }
    if server_side {
        notify_ready(app, &r);
    }
    let busy = sh.staging.load(Ordering::SeqCst) || sh.installing.load(Ordering::SeqCst);
    match autoinstall::decide(
        Some(&r),
        server_side,
        sh.paused.load(Ordering::SeqCst),
        staged.exists(),
        busy,
        &sh.repo,
    ) {
        autoinstall::Action::Nothing => {}
        autoinstall::Action::Refuse(why) => {
            order_state(&path, &r, autoinstall::FAILED, &why);
        }
        autoinstall::Action::Show => {
            order_state(&path, &r, autoinstall::STAGED, "");
        }
        autoinstall::Action::Stage { .. } => {
            if sh.staging.swap(true, Ordering::SeqCst) {
                return;
            }
            autoinstall::clean_staged(&root, Some(&staged));
            stage_order(app.clone(), path, r, staged);
        }
        autoinstall::Action::Install { version, feed } => {
            if sh.installing.swap(true, Ordering::SeqCst) {
                return;
            }
            order_state(&path, &r, autoinstall::INSTALLING, "");
            install_update_from(
                app.clone(),
                Source::Ordered(Box::new(Ordered {
                    path,
                    req: r,
                    version,
                    feed,
                    staged,
                })),
            );
        }
    }
}

/// The OS notifications of an order: once when it is staged here (Maktaba will update and
/// restart, by the window's end or shortly) and once at the home's go (it updates now):
/// the Mac's menu-bar item has no badge, and no tray says it unasked. Nothing to click:
/// it installs by itself. Best effort: an error is only logged.
fn notify_ready(app: &AppHandle, req: &autoinstall::Request) {
    let sh = shell(app);
    let Some(order) = autoinstall::to_notify(Some(req), &mut sh.notified.locked()) else {
        return;
    };
    let shown = app
        .notification()
        .builder()
        .title(sh.lang.words().brand)
        .body(tray::order_label(sh.lang, &order))
        .show();
    if let Err(e) = shown {
        applog::warn(&format!("no notification for Maktaba {}", req.version), e);
    }
}

/// An updater that takes exactly `version` from `feed` (the release's own), whatever
/// this app's own version is: the same one (an app rolled back that holds it already) or
/// a newer one; any other version the feed offers is no update (autoinstall::exactly).
fn exact_updater(app: &AppHandle, feed: &str, version: &str) -> Result<UpdaterBuilder, String> {
    let url: tauri::Url = feed.parse().map_err(|e| format!("{e}"))?;
    let wanted = version.to_string();
    Ok(app
        .updater_builder()
        .endpoints(vec![url])
        .map_err(|e| e.to_string())?
        .timeout(DOWNLOAD_TIMEOUT)
        .version_comparator(move |_, release| {
            autoinstall::exactly(&wanted, &release.version.to_string())
        }))
}

/// What a check of a feed failed at: making the updater (a bad feed URL), or the updater.
enum CheckErr {
    Text(String),
    Updater(tauri_plugin_updater::Error),
}

impl CheckErr {
    fn failure(self, ctx: &attempts::Ctx) -> Failure {
        match self {
            CheckErr::Text(s) => attempts::of_text(attempts::STEP_CHECK, s, ctx),
            CheckErr::Updater(e) => attempts::of_updater(attempts::STEP_CHECK, &e, ctx),
        }
    }
}

/// The update a feed offers this app: `exact` (feed, version) a release's own feed for
/// exactly that version, None the app's own endpoints. A Core app asks for its own key
/// first and takes the Full key when the feed has none of its own (flavour::check).
async fn check_feed(
    app: &AppHandle,
    exact: Option<(&str, &str)>,
) -> Result<Option<Update>, CheckErr> {
    let core = shell(app).core_feed_key.clone();
    flavour::check(
        core.as_deref(),
        |target: Option<String>| async move {
            let b = match exact {
                Some((feed, version)) => {
                    exact_updater(app, feed, version).map_err(CheckErr::Text)?
                }
                None => app.updater_builder().timeout(DOWNLOAD_TIMEOUT),
            };
            let b = match target {
                Some(t) => b.target(t),
                None => b,
            };
            b.build()
                .map_err(CheckErr::Updater)?
                .check()
                .await
                .map_err(CheckErr::Updater)
        },
        |e: &CheckErr| {
            matches!(
                e,
                CheckErr::Updater(tauri_plugin_updater::Error::TargetNotFound(_))
            )
        },
    )
    .await
}

/// stage_order downloads the ordered release's app update from its own feed (checked
/// with this app's key), keeps it, and says staged (the tray shows it); or failed.
/// A failure of the staging is recorded as a failed attempt of the order (attempts.rs),
/// told in an OS notification and in the menu, and said in the order for the server.
fn stage_order(app: AppHandle, path: PathBuf, req: autoinstall::Request, staged: PathBuf) {
    tauri::async_runtime::spawn(async move {
        let ctx = attempts::Ctx::here();
        let run = async {
            // what would keep the install from going in without a person, said now: the
            // updater's password prompt never comes at the home's go
            #[cfg(target_os = "macos")]
            if let Some(f) = swap_blocker() {
                return Err(f);
            }
            let update = check_feed(&app, Some((&req.feed, &req.version)))
                .await
                .map_err(|e| e.failure(&ctx))?
                .ok_or_else(|| {
                    Failure::new(
                        attempts::STEP_CHECK,
                        attempts::FEED_INVALID,
                        format!("no app update for {} in its feed", req.version),
                    )
                })?;
            if !autoinstall::same_version(&update.version, &req.version) {
                return Err(Failure::new(
                    attempts::STEP_CHECK,
                    attempts::FEED_INVALID,
                    format!("the feed offers {}, not {}", update.version, req.version),
                ));
            }
            let bytes = download_watched(&app, &update)
                .await
                .map_err(|e| attempts::of_updater(attempts::STEP_DOWNLOAD, &e, &ctx))?;
            let io = |e: std::io::Error| {
                let mut f = attempts::of_text(attempts::STEP_DOWNLOAD, e.to_string(), &ctx);
                f.code = attempts::classify_io(attempts::STEP_DOWNLOAD, &e, &ctx);
                f.fix = attempts::fix_for(f.code);
                f
            };
            let part = staged.with_extension("part");
            std::fs::write(&part, &bytes).map_err(io)?;
            std::fs::rename(&part, &staged).map_err(io)?;
            Ok::<(), Failure>(())
        };
        match run.await {
            Ok(()) => {
                order_state(&path, &req, autoinstall::STAGED, "");
            }
            Err(f) => {
                order_state(&path, &req, autoinstall::FAILED, &order_error(&f));
                if let Some(rec) = attempts_path() {
                    attempts::record_failed(
                        &rec,
                        attempts::TRIGGER_ORDER,
                        &own_version(&app),
                        &req.version,
                        &f,
                    );
                }
                notify_failed(&app, &req.version, f.code);
            }
        }
        shell(&app).staging.store(false, Ordering::SeqCst);
        refresh(&app);
    });
}

/// macOS: what keeps this Maktaba.app from being replaced without a person
/// (autoinstall::swap_blocker: translocated, a read-only volume, a folder that needs an
/// administrator, App Management or a lock), as the install's failure; None when this user
/// can replace it, or outside a bundle.
#[cfg(target_os = "macos")]
fn swap_blocker() -> Option<Failure> {
    let exe = std::env::current_exe().ok()?;
    let bundle = autoinstall::app_bundle_of(&exe)?;
    let (code, why) = autoinstall::swap_blocker(&bundle, &autoinstall::Probe::here())?;
    Some(Failure::new(attempts::STEP_INSTALL, code, why))
}

/// Downloads `update` with its progress in the tray's update item. A download that gets no
/// byte for DOWNLOAD_STALL stops, with words the reasons read as no network (the updater's
/// own timeout, DOWNLOAD_TIMEOUT, bounds the whole of it).
async fn download_watched(
    app: &AppHandle,
    update: &tauri_plugin_updater::Update,
) -> Result<Vec<u8>, tauri_plugin_updater::Error> {
    use std::sync::atomic::AtomicU64;
    use std::sync::Arc;
    let now = || {
        std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_secs())
            .unwrap_or(0)
    };
    let last = Arc::new(AtomicU64::new(now()));
    let version = update.version.clone();
    *shell(app).downloading.locked() = Some((version.clone(), 0, None));
    let (task_app, task_last, task_update) = (app.clone(), last.clone(), update.clone());
    let task = tauri::async_runtime::spawn(async move {
        let mut got = 0u64;
        task_update
            .download(
                move |n, total| {
                    got += n as u64;
                    task_last.store(now(), Ordering::SeqCst);
                    *shell(&task_app).downloading.locked() = Some((version.clone(), got, total));
                },
                || {},
            )
            .await
    });
    let stalled = loop {
        if task.inner().is_finished() {
            break false;
        }
        if now().saturating_sub(last.load(Ordering::SeqCst)) >= DOWNLOAD_STALL.as_secs() {
            task.abort();
            break true;
        }
        // a second, off the async runtime's threads
        let _ = tauri::async_runtime::spawn_blocking(|| std::thread::sleep(Duration::from_secs(1)))
            .await;
    };
    *shell(app).downloading.locked() = None;
    if stalled {
        return Err(tauri_plugin_updater::Error::Network(format!(
            "the download stalled: no data for {} s (timed out)",
            DOWNLOAD_STALL.as_secs()
        )));
    }
    task.await
        .map_err(|e| tauri_plugin_updater::Error::Network(e.to_string()))?
}

/// An install the home ordered: where to say how it went, what to install, and where
/// it was staged.
struct Ordered {
    path: PathBuf,
    req: autoinstall::Request,
    version: String,
    feed: String,
    staged: PathBuf,
}

/// What an install installs.
enum Source {
    /// The newest release the app's own feed offers (an app in client mode).
    Own,
    /// Exactly this release, from its own feed (the Linux app older than its server).
    Release { version: String, feed: String },
    /// The release the home ordered (no dialog: the server's run reports how it went).
    Ordered(Box<Ordered>),
}

impl Source {
    /// The one version this install takes (None: the newest its feed offers).
    fn version(&self) -> Option<&str> {
        match self {
            Source::Own => None,
            Source::Release { version, .. } => Some(version),
            Source::Ordered(o) => Some(&o.version),
        }
    }

    fn ordered(&self) -> Option<&Ordered> {
        match self {
            Source::Ordered(o) => Some(o),
            _ => None,
        }
    }

    /// The install may go on: the home's order still says go for its run (read again
    /// now: a cancel, a newer run or a skip stops it); any other install may.
    fn still_go(&self) -> bool {
        self.ordered()
            .map_or(true, |o| autoinstall::still_go(&o.path, &o.req.run_id))
    }
}

/// How an install ended without an error.
enum Done {
    /// Installed: the app restarts on it.
    Installed,
    /// The app's own feed offers nothing newer.
    NoUpdate,
    /// The home's order no longer says go: nothing was installed.
    Withdrawn,
}

/// Recompute the status; rebuild the tray menu only when it changed.
fn refresh(app: &AppHandle) {
    let sh = shell(app);
    // Held until the menu update is queued: two refreshes (the poller and
    // a tray click) must reach the main thread in the order they computed.
    let _one_at_a_time = sh.refresh_lock.locked();
    let server = sh.server_side();
    let (view, model) = if server {
        sh.compute_status()
    } else {
        let view = StatusView {
            status: ServerStatus::SetupNeeded,
            detail: None,
        };
        (view, None)
    };
    if server {
        install_requested(app);
    }
    let order = if server {
        autoinstall::shown(sh.order.locked().as_ref())
    } else {
        None
    };
    let update_ready = sh.update_ready.load(Ordering::SeqCst);
    // the server's English detail, for a tray that shows it (lang.rs)
    let detail = view
        .detail
        .as_ref()
        .map(|d| d.text.as_str())
        .filter(|t| !t.is_empty());
    let (status, lang) = (&view.status, sh.lang);
    let entries = tray::entries_with_order(
        lang,
        server,
        status,
        update_ready,
        order.as_ref(),
        model.as_deref(),
        detail,
    );
    // the recovery page, and the launcher's can't-start choices (Epic 53, 53.04/53.05)
    let cant = if server {
        agent::state_root().and_then(|r| recovery::cant_start(&r))
    } else {
        None
    };
    let entries = tray::with_recovery(entries, lang, server, cant.as_ref());
    // the last update attempt, when it failed: its reason until the next attempt
    let last = attempts_path().and_then(|p| attempts::newest(&p));
    let entries = tray::with_failed_update(
        entries,
        tray::failed_line(lang, last.as_ref(), &own_version(app)),
        lang,
        server && matches!(sh.mode(), Some(AppMode::Server { .. })),
    );
    // the portable app's update is a new zip, not the setup beside it
    let entries = match sh.update_version.locked().clone() {
        Some(v) if !server && sh.portable => tray::with_label(
            entries,
            "update",
            &lang::fill(lang.words().update_out_portable, &[("version", &v)]),
            true,
        ),
        _ => entries,
    };
    // a download under way: its progress in the update item
    let entries = match sh.downloading.locked().clone() {
        Some((v, got, total)) => tray::with_label(
            entries,
            "update",
            &tray::download_label(lang, &v, got, total),
            false,
        ),
        None => entries,
    };
    // the Mac's menu-bar item keeps its plain icon; an app that runs no server shows only
    // its own update
    let badge = if cfg!(target_os = "macos") {
        None
    } else if server {
        tray::badge_color(status, update_ready || order.is_some())
    } else {
        tray::client_badge(update_ready)
    };
    let tooltip = if server {
        tray::tooltip(&tray::status_line(lang, status, detail))
    } else {
        lang.words().brand.into()
    };
    *sh.status.locked() = view.clone();
    // story 13.13: an open status window follows each refresh
    ownwindows::status_changed(app);
    let mut last = sh.menu.locked();
    let mut last_badge = sh.badge.locked();
    let new_badge = *last_badge != badge;
    if *last == entries && !new_badge {
        return;
    }
    *last = entries.clone();
    *last_badge = badge;
    drop((last, last_badge));
    // story 13.12: an open tray panel says what the menu says
    crate::traypanel::emit_state(app);
    // the icon with this badge (the plain icon without one)
    let icon = if new_badge {
        let plain = sh.plain_icon.locked();
        plain.as_ref().map(|(rgba, w, h)| match badge {
            Some(c) => Image::new_owned(tray::badge(rgba, *w, *h, c), *w, *h),
            None => Image::new_owned(rgba.clone(), *w, *h),
        })
    } else {
        None
    };
    // the window's Server menu says what the tray says (Linux)
    #[cfg(target_os = "linux")]
    let window_line = if server {
        tray::status_line(lang, status, detail)
    } else {
        lang.words().brand.to_string()
    };
    #[cfg(target_os = "linux")]
    let window_update = tray::window_update_label(lang, order.as_ref());
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        #[cfg(target_os = "linux")]
        sync_window_menu(&handle, &entries, &window_line, &window_update);
        let menu = match build_tray_menu(&handle, &entries) {
            Ok(menu) => Some(menu),
            Err(e) => {
                applog::warn("the tray's menu could not be rebuilt", e);
                None
            }
        };
        if let (Some(t), Some(menu)) = (handle.tray_by_id(TRAY_ID), menu) {
            if let Err(e) = t.set_menu(Some(menu)) {
                applog::warn("the tray's menu could not be set", e);
            }
            let _ = t.set_tooltip(Some(tooltip));
            if let Some(icon) = icon {
                let _ = t.set_icon(Some(icon));
            }
        }
    });
}

/// The window menu's Server items (lib.rs adds them on Linux when no tray
/// shows) follow the tray's: the status line, the update item's words (the
/// home's order as the tray says it), and each item enabled when the tray
/// would offer it.
#[cfg(target_os = "linux")]
fn sync_window_menu(app: &AppHandle, entries: &[Entry], status_line: &str, update_label: &str) {
    let Some(sub) = app
        .menu()
        .and_then(|m| m.get(tray::WINDOW_MENU_ID))
        .and_then(|k| k.as_submenu().cloned())
    else {
        return;
    };
    if let Some(item) = sub
        .get(tray::WINDOW_STATUS_ID)
        .and_then(|k| k.as_menuitem().cloned())
    {
        let _ = item.set_text(status_line);
    }
    for id in tray::WINDOW_ITEMS.iter().flatten() {
        let window_id = format!("{}{id}", tray::WINDOW_PREFIX);
        if let Some(item) = sub
            .get(window_id.as_str())
            .and_then(|k| k.as_menuitem().cloned())
        {
            if *id == "update" {
                let _ = item.set_text(update_label);
            }
            let _ = item.set_enabled(tray::window_enabled(entries, id));
        }
    }
}

/// A click on one of the window menu's Server items: the tray item's action.
#[cfg(target_os = "linux")]
pub fn on_window_menu(app: &AppHandle, tray_id: &str) {
    on_tray_event(app, tray_id);
}

/// Tray clicks arrive on the main thread; the work (launchctl,
/// SMAppService, a status probe) runs on its own thread so the UI never
/// waits on it.
fn on_tray_event(app: &AppHandle, id: &str) {
    let (app, id) = (app.clone(), id.to_string());
    std::thread::spawn(move || {
        applog::keep_going(&format!("the tray item {id}"), || {
            handle_tray_event(&app, &id)
        });
    });
}

fn handle_tray_event(app: &AppHandle, id: &str) {
    let sh = shell(app);
    let result = match id {
        "show" => {
            focus_main(app);
            Ok(())
        }
        // story 13.13: the server's status in its own window
        "show-status" => {
            ownwindows::show(app, Kind::Status);
            Ok(())
        }
        // Transport controls, Settings and Report a problem go to the web shell through the
        // same "menu" channel as the menu bar (web/src/lib/desktop.ts); all but the
        // transport controls bring the window forward first.
        _ if web_menu_id(id).is_some() => {
            let to = web_menu_id(id).unwrap_or(id);
            if !id.starts_with("media-") {
                focus_main(app);
            }
            app.emit("menu", to).map_err(|e| e.to_string())
        }
        "server-pause" => {
            sh.mark_paused();
            agent::control(Action::Pause)
        }
        "server-resume" => {
            sh.mark_started();
            // unregistered (or turned off) login item: registering starts it
            if agent::login_item() == LoginItem::Enabled {
                agent::control(Action::Resume)
            } else {
                agent::register()
            }
        }
        "open-logs" | "update-log-folder" => agent::open_logs(),
        "open-components" => open_components(app),
        "open-recovery" => open_recovery(app),
        "start-retry" => start_choice("retry"),
        "start-safe" => start_choice("safe"),
        "start-rollback" => start_choice("rollback"),
        "update-logs" => see_logs(app),
        // story 13.13: the setup in its own window, the main window hidden until it is done
        // (marked first: the main window's page asks again, and must not show it too)
        "change-server" => sh.clear_mode().and_then(|()| {
            ownwindows::claim_setup(app);
            if let Some(w) = app.get_webview_window(webcache::MAIN) {
                let _ = w.hide();
            }
            ownwindows::show(app, Kind::Setup);
            navigate_main(app, &bundled_url(app))
        }),
        "update" => update_clicked(app),
        "quit" => {
            app.exit(0);
            Ok(())
        }
        "stop-and-quit" => {
            sh.mark_paused();
            let r = agent::control(Action::Pause);
            if r.is_ok() {
                app.exit(0);
            }
            r
        }
        _ => Ok(()),
    };
    if let Err(e) = result {
        show_error(app, tray::action_failed(sh.lang, id), &[&e]);
    }
    refresh(app);
}

/// The tray's update item (autoinstall::click). The home's order is no button (it
/// installs by itself at the home's go: decision D1, 2026-10-27), and an app that
/// runs the server installs nothing else of its own, but the Linux app older than its
/// server, which catches up with exactly the server's release; a client installs its
/// own feed's update.
fn update_clicked(app: &AppHandle) -> Result<(), String> {
    let sh = shell(app);
    let catch_up = sh.catch_up.locked().clone();
    match autoinstall::click(sh.server_side(), catch_up.as_deref()) {
        // the portable app installs nothing: the release page has its new zip
        autoinstall::Click::OwnFeed if sh.portable => agent::open_path(std::ffi::OsStr::new(
            &format!("{}/releases/latest", sh.repo),
        )),
        // one install at a time (a second click while one runs does nothing)
        _ if sh.installing.load(Ordering::SeqCst) || sh.staging.load(Ordering::SeqCst) => Ok(()),
        autoinstall::Click::OwnFeed => {
            if !sh.installing.swap(true, Ordering::SeqCst) {
                install_update_from(app.clone(), Source::Own);
            }
            Ok(())
        }
        autoinstall::Click::Release(version) => {
            if !sh.installing.swap(true, Ordering::SeqCst) {
                let feed = autoinstall::release_feed(&sh.repo, &version);
                install_update_from(app.clone(), Source::Release { version, feed });
            }
            Ok(())
        }
        // the order moved on since the menu was drawn: the next refresh redraws it
        autoinstall::Click::Nothing => Ok(()),
    }
}

/// Story 36.8 replaces the whole app (shell + server payload): install,
/// restart the server so it runs the new payload, then relaunch. On Windows
/// (Epic 38 contract-update) the payload's files are in use while the server
/// runs, so the server stops first; the installer replaces them, its
/// POSTINSTALL hook starts the server again and it relaunches this window.
/// When the stop times out or the install fails, the server is started again
/// (unless it was paused): asked to stop, it would stay down. Of the release
/// the home ordered (Source::Ordered: from that release's own feed, only while
/// the order still says go, and with no dialog: the server's run reports how it
/// went), exactly a release (Source::Release), or the newest of the app's own
/// feed (Source::Own).
fn install_update_from(app: AppHandle, source: Source) {
    tauri::async_runtime::spawn(async move {
        // the server was asked to stop for the install
        #[cfg(any(windows, target_os = "macos"))]
        let stopped = AtomicBool::new(false);
        let ctx = attempts::Ctx::here();
        // the attempt's record (attempts.rs): every step, and why it failed
        let rec = attempts_path();
        let trigger = if source.ordered().is_some() {
            attempts::TRIGGER_ORDER
        } else {
            attempts::TRIGGER_BADGE
        };
        let id = rec.as_deref().map(|p| {
            attempts::begin(
                p,
                trigger,
                &own_version(&app),
                source.version().unwrap_or(""),
            )
        });
        let step = |name: &str| {
            if let (Some(p), Some(id)) = (rec.as_deref(), id.as_deref()) {
                attempts::set_step(p, id, name);
            }
        };
        let failed = |f: Failure| (false, f);
        let mut to = source.version().unwrap_or("").to_string();
        let run = async {
            // a locally built app can verify no release
            if attempts::local_build() {
                return Err(failed(attempts::local_build_failure(
                    attempts::STEP_CHECK,
                    &own_version(&app),
                )));
            }
            let exact = match &source {
                Source::Own => None,
                Source::Release { version, feed } => Some((feed.as_str(), version.as_str())),
                Source::Ordered(o) => Some((o.feed.as_str(), o.version.as_str())),
            };
            let update = check_feed(&app, exact)
                .await
                .map_err(|e| failed(e.failure(&ctx)))?;
            let Some(update) = update else {
                return match source.version() {
                    Some(v) => Err(failed(Failure::new(
                        attempts::STEP_CHECK,
                        attempts::FEED_INVALID,
                        format!("no app update for {v} in its feed"),
                    ))),
                    None => Ok(Done::NoUpdate),
                };
            };
            if let Some(v) = source.version() {
                if !autoinstall::same_version(&update.version, v) {
                    return Err(failed(Failure::new(
                        attempts::STEP_CHECK,
                        attempts::FEED_INVALID,
                        format!("the feed offers {}, not {v}", update.version),
                    )));
                }
            }
            if to.is_empty() {
                to = update.version.clone();
                if let (Some(p), Some(id)) = (rec.as_deref(), id.as_deref()) {
                    attempts::set_to(p, id, &to);
                }
            }
            // a machine joined to a home never goes ahead of it (the rule of
            // 2026-10-28): what its server says of the home, asked before anything stops
            let server_side = shell(&app).server_side();
            let joined = local_web_url(&app).and_then(|u| status::joined(&u));
            if let Some(why) = autoinstall::past_home(
                &update.version,
                joined.as_ref(),
                server_side,
                source.ordered().is_some(),
            ) {
                return Err(failed(Failure::new(
                    attempts::STEP_CHECK,
                    attempts::PAST_HOME,
                    why,
                )));
            }
            // what was staged at the order (install checks it again), else downloaded now
            let bytes = match source.ordered().and_then(|o| std::fs::read(&o.staged).ok()) {
                Some(b) => b,
                None => {
                    step(attempts::STEP_DOWNLOAD);
                    download_watched(&app, &update).await.map_err(|e| {
                        failed(attempts::of_updater(attempts::STEP_DOWNLOAD, &e, &ctx))
                    })?
                }
            };
            // checked before anything stops: a staged file that does not verify is no
            // reason to take the server down (install checks it again)
            step(attempts::STEP_VERIFY);
            update
                .verify(&bytes)
                .map_err(|e| failed(attempts::of_updater(attempts::STEP_VERIFY, &e, &ctx)))?;
            #[cfg(windows)]
            if matches!(shell(&app).mode(), Some(AppMode::Server { .. })) {
                if !source.still_go() {
                    return Ok(Done::Withdrawn);
                }
                // no room for it: said before anything stops (the installer would refuse too,
                // once the server has stopped and this app has closed)
                let (file, unpacked) = (bytes.len() as u64, crate::room::unpacked_kb(&bytes));
                let short = tauri::async_runtime::spawn_blocking(move || {
                    crate::room::short_here(file, unpacked?)
                });
                if let Ok(Some(why)) = short.await {
                    return Err(failed(Failure::new(
                        attempts::STEP_INSTALL,
                        attempts::DISK_FULL,
                        why,
                    )));
                }
                // stop the server and wait for it (the install hold keeps the
                // task's watchdog from starting it meanwhile); the update is
                // not installed when it does not stop in time
                step(attempts::STEP_INSTALL);
                stopped.store(true, Ordering::SeqCst);
                let stop_failed = |e: String| {
                    (
                        true,
                        Failure::new(attempts::STEP_INSTALL, attempts::SERVER_STOP_FAILED, e),
                    )
                };
                tauri::async_runtime::spawn_blocking(agent::stop_for_install)
                    .await
                    .map_err(|e| stop_failed(e.to_string()))?
                    .map_err(stop_failed)?;
            }
            if !source.still_go() {
                return Ok(Done::Withdrawn);
            }
            // macOS: the updater's password prompt and its replacing of the app are one
            // step, so an ordered install that would prompt is not tried (checked at the
            // staging, and again now): answered after the server stopped waiting, it would
            // install a release no run watches
            #[cfg(target_os = "macos")]
            if source.ordered().is_some() {
                if let Some(f) = swap_blocker() {
                    return Err(failed(f));
                }
            }
            // macOS: the server stops before the bundle is swapped (stop_before_swap); the
            // restart after the install starts it on the new one, a failure starts it again
            #[cfg(target_os = "macos")]
            if let Some(AppMode::Server { supervisor_url, .. }) = shell(&app).mode() {
                if !shell(&app).paused.load(Ordering::SeqCst) {
                    step(attempts::STEP_INSTALL);
                    stopped.store(true, Ordering::SeqCst);
                    let stop_failed = |e: String| {
                        (
                            true,
                            Failure::new(attempts::STEP_INSTALL, attempts::SERVER_STOP_FAILED, e),
                        )
                    };
                    tauri::async_runtime::spawn_blocking(move || stop_before_swap(&supervisor_url))
                        .await
                        .map_err(|e| stop_failed(e.to_string()))?
                        .map_err(stop_failed)?;
                }
            }
            // recorded before: on Windows the installer ends this app; the next start
            // settles the attempt (installed, or relaunch_failed)
            step(attempts::STEP_INSTALL);
            update
                .install(bytes)
                .map_err(|e| failed(attempts::of_updater(attempts::STEP_INSTALL, &e, &ctx)))?;
            // the error: whether the server would not stop for it, and why
            Ok::<Done, (bool, Failure)>(Done::Installed)
        };
        let outcome = run.await;
        match outcome {
            Ok(Done::Installed) => {
                if let Some(o) = source.ordered() {
                    let _ = std::fs::remove_file(&o.staged);
                }
                let sh = shell(&app);
                // a paused server stays paused; it runs the new payload on Resume.
                // Linux: the server runs a copy of the payload, which the new
                // app switches to when it starts (agent::linux::sync_runtime).
                // A restart that fails is noted in the attempt: the new app waits for its
                // server on the release, and says it when the server does not come back.
                if cfg!(not(target_os = "linux"))
                    && matches!(sh.mode(), Some(AppMode::Server { .. }))
                    && !sh.paused.load(Ordering::SeqCst)
                {
                    if let (Err(e), Some(p), Some(id)) = (
                        agent::control(Action::Restart),
                        rec.as_deref(),
                        id.as_deref(),
                    ) {
                        attempts::note(
                            p,
                            id,
                            &format!("the server's restart after the install failed: {e}"),
                        );
                    }
                }
                // the new app settles the attempt when it starts (attempts::settle_newest)
                step(attempts::STEP_RELAUNCH);
                app.restart();
            }
            Ok(Done::NoUpdate) => {
                if let (Some(p), Some(id)) = (rec.as_deref(), id.as_deref()) {
                    attempts::discard(p, id);
                }
                let sh = shell(&app);
                sh.update_ready.store(false, Ordering::SeqCst);
                sh.installing.store(false, Ordering::SeqCst);
            }
            Ok(Done::Withdrawn) => {
                if let (Some(p), Some(id)) = (rec.as_deref(), id.as_deref()) {
                    attempts::cancel(p, id);
                }
                // cancelled, replaced or skipped before the install: nothing to say in an
                // order that is not this run's any more; a server stopped for it starts
                shell(&app).installing.store(false, Ordering::SeqCst);
                #[cfg(any(windows, target_os = "macos"))]
                if stopped.load(Ordering::SeqCst) {
                    let handle = app.clone();
                    let _ = tauri::async_runtime::spawn_blocking(move || {
                        start_after_failed_update(&handle)
                    })
                    .await;
                }
            }
            Err((at_stop, f)) => {
                if let (Some(p), Some(id)) = (rec.as_deref(), id.as_deref()) {
                    attempts::fail(p, id, &f);
                }
                notify_failed(&app, &to, f.code);
                if let Some(o) = source.ordered() {
                    // the server's run says it; no dialog at the update's hour (the
                    // notification and the menu say why)
                    order_state(&o.path, &o.req, autoinstall::FAILED, &order_error(&f));
                    shell(&app).installing.store(false, Ordering::SeqCst);
                    #[cfg(any(windows, target_os = "macos"))]
                    if stopped.load(Ordering::SeqCst) {
                        let handle = app.clone();
                        let _ = tauri::async_runtime::spawn_blocking(move || {
                            start_after_failed_update(&handle)
                        })
                        .await;
                    }
                    let _ = at_stop;
                    refresh(&app);
                    return;
                }
                shell(&app).installing.store(false, Ordering::SeqCst);
                let lang = shell(&app).lang;
                // what happened and why, in the tray's language, then the updater's own
                // words and the fix
                let head = if at_stop {
                    lang.words().update_stop_failed
                } else {
                    lang.words().update_failed
                };
                let why = tray::failed_line(
                    lang,
                    Some(&attempts::Attempt {
                        to: to.clone(),
                        outcome: attempts::FAILED.into(),
                        code: f.code.into(),
                        ..attempts::Attempt::default()
                    }),
                    &own_version(&app),
                )
                .unwrap_or_default();
                let sentence = format!(
                    "{head}
{why}"
                );
                #[cfg(any(windows, target_os = "macos"))]
                if stopped.load(Ordering::SeqCst) {
                    let w = lang.words();
                    let handle = app.clone();
                    let (again, why) = tauri::async_runtime::spawn_blocking(move || {
                        start_after_failed_update(&handle)
                    })
                    .await
                    .unwrap_or_else(|e| (w.update_start_failed, Some(e.to_string())));
                    let sentence = format!(
                        "{sentence}
{again}"
                    );
                    let why = why.unwrap_or_default();
                    refresh(&app);
                    return show_error(&app, &sentence, &[&f.detail, &f.fix, &why]);
                }
                refresh(&app);
                show_error(&app, &sentence, &[&f.detail, &f.fix])
            }
        }
    });
}

/// The client's own feed offers `version`: the update item and badge show it, and the Mac
/// (whose menu-bar item has no badge) says it once per release in an OS notification.
fn client_update_found(app: &AppHandle, version: &str) {
    let sh = shell(app);
    sh.update_ready.store(true, Ordering::SeqCst);
    let new = sh.update_version.locked().replace(version.to_string()) != Some(version.to_string());
    if new && cfg!(target_os = "macos") {
        let shown = app
            .notification()
            .builder()
            .title(sh.lang.words().brand)
            .body(lang::fill(
                sh.lang.words().update_ready_notice,
                &[("version", version)],
            ))
            .show();
        if let Err(e) = shown {
            attempts::log(&format!("no notification for Maktaba {version}: {e}"));
        }
    }
}

/// An update the home ordered that failed after the app's relaunch (its server did not come
/// back on the release): the order says so now, so the home's run fails at once with the
/// reason instead of waiting for it.
fn tell_the_order(failed: &attempts::Attempt) {
    if failed.trigger != attempts::TRIGGER_ORDER {
        return;
    }
    let Some(root) = agent::state_root() else {
        return;
    };
    let path = autoinstall::request_path(&root);
    let Some(r) = autoinstall::read(&path) else {
        return;
    };
    if autoinstall::same_version(&r.version, &failed.to)
        && matches!(r.state.as_str(), autoinstall::GO | autoinstall::INSTALLING)
    {
        order_state(
            &path,
            &r,
            autoinstall::FAILED,
            &autoinstall::order_error(&failed.code, &failed.detail),
        );
    }
}

/// macOS: how long the server may take to stop for an install (the launcher's 60 s grace to
/// drain its roles, and a little more).
#[cfg(target_os = "macos")]
const SWAP_STOP_WAIT: Duration = Duration::from_secs(75);

/// macOS: the server stopped before the app's bundle is swapped (B6). Its processes open the
/// payload's files by path, so a swap under them would mix two payloads: a Python minor or a
/// Postgres major of another release loaded half from each. Stopping costs only the swap's
/// seconds (the server restarts after any update). A server that does not stop in time
/// leaves the app as it is (server_stop_failed).
#[cfg(target_os = "macos")]
fn stop_before_swap(supervisor_url: &str) -> Result<(), String> {
    agent::control(Action::Pause)?;
    let Some(addr) = status::addr_of(supervisor_url) else {
        return Ok(());
    };
    let began = Instant::now();
    while began.elapsed() < SWAP_STOP_WAIT {
        if matches!(status::probe(&addr), Probe::Unreachable) {
            return Ok(());
        }
        std::thread::sleep(Duration::from_millis(500));
    }
    Err(format!(
        "the server did not stop within {} s for the install",
        SWAP_STOP_WAIT.as_secs()
    ))
}

/// macOS: how long the server may stay silent after the app's update before its login item
/// is registered again (an app signed ad hoc) or its registered job started (a Developer ID
/// release, whose registration stays valid: agent::login_item_step).
#[cfg(target_os = "macos")]
const LOGIN_ITEM_RECHECK: Duration = Duration::from_secs(30);

/// macOS: the server's login item registered for the app that is now `to` (the contract's
/// "plist changed: unregister + register", agent::register_login_item): for this build when
/// another build registered it, or again with `force`; why not, as the attempt's failure
/// (login_item_unsigned when macOS refuses an app without its signature). A refusal while
/// launchd has the job is no failure: the job is started (agent::on_refusal).
#[cfg(target_os = "macos")]
fn register_again(to: &str, force: bool) -> Result<(), Failure> {
    let before = agent::login_item();
    let said = login_item_after_update(to, before, agent::register_login_item(force))?;
    if let Some(line) = said {
        attempts::log(&line);
    }
    Ok(())
}

/// What the login item's sync after the update to `to` means for the attempt (it was
/// `before`): a failure, or the line for its log (None when nothing was done). A
/// registration macOS refused while launchd had the job comes back as Synced::Started, and
/// is no failure (agent::on_refusal).
#[cfg_attr(not(target_os = "macos"), allow(dead_code))]
fn login_item_after_update(
    to: &str,
    before: LoginItem,
    synced: Result<agent::Synced, String>,
) -> Result<Option<String>, Failure> {
    match synced {
        Err(e) => {
            let code = if e.starts_with(attempts::LOGIN_ITEM_UNSIGNED) {
                attempts::LOGIN_ITEM_UNSIGNED
            } else {
                attempts::RELAUNCH_FAILED
            };
            Err(Failure::new(
                attempts::STEP_RELAUNCH,
                code,
                format!(
                    "after the update to {to}, macOS would not register the server's login item \
                     again (it was {before:?}): {e}"
                ),
            ))
        }
        // this build registered it already (at the app's start), or it stays valid
        Ok(agent::Synced::Unchanged) => Ok(None),
        Ok(agent::Synced::NeedsApproval) => Err(Failure::new(
            attempts::STEP_RELAUNCH,
            attempts::RELAUNCH_FAILED,
            format!(
                "after the update to {to}, the server's login item is turned off in System \
                 Settings › Login Items"
            ),
        )),
        Ok(agent::Synced::Registered) => Ok(Some(format!(
            "update to {to}: the server's login item registered again (it was {before:?})"
        ))),
        Ok(agent::Synced::Started) => Ok(Some(format!(
            "update to {to}: the server's registered job started (it was {before:?})"
        ))),
    }
}

/// Linux: every CATCH_UP_EVERY, whether the server runs a newer release than this app (the
/// server updates its own runtime, decision D3): the tray offers the catch-up, or
/// stops offering it once this app is that release. Never at start (sync_runtime does it).
#[cfg(target_os = "linux")]
fn recheck_catch_up(app: &AppHandle) {
    let sh = shell(app);
    if !matches!(sh.mode(), Some(AppMode::Server { .. })) {
        return;
    }
    {
        let mut at = sh.catch_up_at.locked();
        match *at {
            None => {
                *at = Some(Instant::now());
                return;
            }
            Some(t) if t.elapsed() < CATCH_UP_EVERY => return,
            Some(_) => *at = Some(Instant::now()),
        }
    }
    if sh.installing.load(Ordering::SeqCst) {
        return;
    }
    let release = match crate::agent::linux::runtime_older() {
        Ok(Some((app_v, server, running))) => autoinstall::catch_up(&app_v, &running, &server),
        Ok(None) => None,
        Err(e) => {
            applog::warn(
                "whether the server runs a newer release could not be read",
                e,
            );
            return;
        }
    };
    sh.update_ready.store(release.is_some(), Ordering::SeqCst);
    *sh.catch_up.locked() = release;
}

/// After an update that failed once the server was asked to stop (Windows):
/// start it again unless it was paused. The sentence for the message, and the
/// error when it could not start.
#[cfg(any(windows, target_os = "macos"))]
fn start_after_failed_update(app: &AppHandle) -> (&'static str, Option<String>) {
    let sh = shell(app);
    let w = sh.lang.words();
    if sh.paused.load(Ordering::SeqCst) {
        return (w.update_stays_paused, None);
    }
    sh.mark_started();
    match agent::control(Action::Resume) {
        Ok(()) => (w.update_starting_again, None),
        Err(e) => (w.update_start_failed, Some(e)),
    }
}

/// Build the tray, open the right page, start the status poller and the
/// update check. Called from lib.rs setup().
pub fn init(app: &AppHandle) -> tauri::Result<()> {
    app.manage(Shell::new(app));
    // story 13.11: Maktaba's own dialog for the shell's errors
    app.manage(crate::shelldialog::Dialog::default());

    let sh = shell(app);
    // the failed update's notification: its button and a click on it see the logs (the
    // plugin reports desktop clicks once a handler exists, before any notification shows)
    let notices = app.notification();
    let registered =
        notices.register_action_types(vec![ActionType::builder(FAILED_NOTICE_ACTIONS)
            .actions(vec![NoticeAction::builder(
                SEE_LOGS_ACTION,
                sh.lang.words().see_logs,
            )
            .build()])
            .build()]);
    if let Err(e) = registered {
        applog::warn(
            "the failed update's notification has no See the logs button",
            e,
        );
    }
    let handle = app.clone();
    if let Err(e) = notices.on_action(move |performed| {
        let notice = performed.notification().map(|n| n.id());
        notice_action(&handle, performed.action_id(), notice);
    }) {
        applog::warn("a click on a notification will not open the logs", e);
    }
    let entries = tray::entries(sh.lang, sh.server_side(), &ServerStatus::Starting, false);
    let mut tray = TrayIconBuilder::with_id(TRAY_ID)
        .menu(&build_tray_menu(app, &entries)?)
        .tooltip(sh.lang.words().brand)
        .on_menu_event(|app, event| on_tray_event(app, event.id().as_ref()));
    let icon = tray_icon();
    *sh.plain_icon.locked() = Some((icon.rgba().to_vec(), icon.width(), icon.height()));
    tray = tray.icon(icon);
    // Windows and the Mac (story 13.12, D2): a left click opens the tray's panel; the menu is
    // on the right button. Linux keeps its panel's own menu (StatusNotifier).
    #[cfg(any(windows, target_os = "macos"))]
    {
        use tauri::tray::{MouseButton, MouseButtonState, TrayIconEvent};
        tray = tray
            .show_menu_on_left_click(false)
            .on_tray_icon_event(|tray, event| {
                if let TrayIconEvent::Click {
                    button: MouseButton::Left,
                    button_state: MouseButtonState::Up,
                    rect,
                    ..
                } = event
                {
                    crate::traypanel::toggle(tray.app_handle(), rect);
                }
            });
    }
    tray.build(app)?;
    // story 13.12: the tray's panel, made hidden now so a click only shows it
    #[cfg(any(windows, target_os = "macos"))]
    crate::traypanel::prepare(app);

    // macOS: after an update or a reinstall the server's login item is still the old
    // build's, which launchd refuses to start (agent::register_for_this_build); this
    // build registers it. Not while paused: registering starts the server.
    #[cfg(target_os = "macos")]
    if matches!(sh.mode(), Some(AppMode::Server { .. })) && !agent::paused_flag() {
        let handle = app.clone();
        std::thread::spawn(move || {
            if let Err(e) = agent::register_for_this_build() {
                let sh = shell(&handle);
                show_error(&handle, sh.lang.words().server_start_failed, &[&e]);
            }
        });
    }

    if let Target::Remote(url) = sh.target() {
        // Epic 46: Start in Big Screen opens the page at /big
        let start = app.state::<crate::bigscreen::BigScreen>().start();
        if let Err(e) = navigate_main(app, &crate::bigscreen::entry_url(&url, start)) {
            let sentence = lang::fill(sh.lang.words().open_failed, &[("url", &url)]);
            show_error(app, &sentence, &[&e]);
        }
    }

    // Windows: the server runs whenever this PC is set up and not paused.
    // The sign-in task starts it, and its watchdog trigger starts an agent
    // that died; one ended by hand (Task Scheduler's End) also starts again
    // when the window opens, as does one an install left stopped (Resume ends
    // the install hold). A task of the old shared name becomes this user's.
    // The Run value starts the app in its tray at sign-in (run_entry.rs).
    // (Off the main thread: schtasks takes a moment.)
    #[cfg(windows)]
    {
        let handle = app.clone();
        std::thread::spawn(move || {
            let sh = shell(&handle);
            if !matches!(sh.mode(), Some(AppMode::Server { .. })) {
                return;
            }
            if let Err(e) = agent::replace_old_task() {
                show_error(&handle, sh.lang.words().task_move_failed, &[&e]);
            }
            // the tray at sign-in: the Run value, for a PC set up before it (or an
            // install that moved); written once, never back after the user removed it
            if let Err(e) = agent::sync_autostart() {
                attempts::log(&format!("the tray at sign-in: {e}"));
            }
            if !sh.paused.load(Ordering::SeqCst)
                && agent::agent_alive() == Some(false)
                && agent::login_item() == LoginItem::Enabled
            {
                sh.mark_started();
                if let Err(e) = agent::control(Action::Resume) {
                    show_error(&handle, sh.lang.words().server_start_failed, &[&e]);
                }
            }
        });
    }

    // Linux: the server runs a copy of the payload (the runtime). After an app
    // update this app's payload is newer: copy it in and switch the unit to it
    // (stopped while `current` moves). A paused server stays paused across
    // the switch: only Resume (or the next boot) starts it. An app older than
    // the server installs nothing and says so. Then a unit that is not running
    // starts again, unless paused; and the tray's autostart entry follows the
    // AppImage if it moved (never to an older app, never back after the user
    // removed it).
    #[cfg(target_os = "linux")]
    {
        use crate::agent::linux::{self, Synced};

        let handle = app.clone();
        std::thread::spawn(move || {
            let sh = shell(&handle);
            if !matches!(sh.mode(), Some(AppMode::Server { .. })) {
                return;
            }
            let alive = agent::agent_alive();
            // the unit runs although the app paused it: started at boot (linger)
            // or by hand, which ends the pause
            if sh.paused.load(Ordering::SeqCst) && alive == Some(true) {
                sh.mark_started();
            }
            // Some(older) once the runtime is known to hold this app's payload
            // (or a newer one); None when that could not be told, and then the
            // autostart entry is left as it is
            // the server's own address: whether its automatic updates are on (an updater
            // then switches it to a newer payload, not this app)
            let web_url = match sh.mode() {
                Some(AppMode::Server { web_url, .. }) => Some(web_url),
                _ => None,
            };
            let known: Option<bool> = match linux::sync_runtime(web_url.as_deref()) {
                Ok(Synced::Switched) => {
                    sh.restart_grace();
                    Some(false)
                }
                Ok(Synced::Current) => Some(false),
                Ok(Synced::Older {
                    app,
                    server,
                    running,
                }) => {
                    // the server updates its own runtime (Epic 35, decision D3):
                    // this app catches up with exactly the release the server runs,
                    // offered in the tray (never the channel's newest, which can be
                    // newer than the server)
                    attempts::log(&format!(
                        "the server runs {server}, newer than this app ({app})"
                    ));
                    let release = autoinstall::catch_up(&app, &running, &server);
                    sh.update_ready.store(release.is_some(), Ordering::SeqCst);
                    *sh.catch_up.locked() = release;
                    Some(true)
                }
                Err(e) => {
                    show_error(&handle, sh.lang.words().switch_failed, &[&e]);
                    None
                }
            };
            if !sh.paused.load(Ordering::SeqCst)
                && agent::agent_alive() == Some(false)
                && agent::login_item() != LoginItem::NotRegistered
            {
                sh.mark_started();
                if let Err(e) = agent::control(Action::Resume) {
                    show_error(&handle, sh.lang.words().server_start_failed, &[&e]);
                }
            }
            if let Some(older) = known {
                if linux::tray_available() {
                    if let Err(e) = linux::sync_autostart(older) {
                        applog::warn("the tray at sign-in (autostart entry)", e);
                    }
                }
            }
        });
    }

    // the update attempt this app's last run ended with its restart (or left when it
    // quit): installed when the app now is its release (and, for an app that runs the
    // server, once its server is back on it), failed otherwise (attempts.rs)
    let handle = app.clone();
    std::thread::spawn(move || {
        let Some(rec) = attempts_path() else {
            return;
        };
        let sh = shell(&handle);
        // Windows: the server agent settles what it installed for the home's orders
        // (agent_orders.rs); this window, opened while one runs, must not fail it
        if cfg!(windows)
            && matches!(sh.mode(), Some(AppMode::Server { .. }))
            && attempts::newest(&rec).is_some_and(|a| a.trigger == attempts::TRIGGER_ORDER)
        {
            return;
        }
        let server = match sh.mode() {
            Some(AppMode::Server {
                web_url,
                supervisor_url,
            }) if !sh.paused.load(Ordering::SeqCst) => Some((web_url, supervisor_url)),
            _ => None,
        };
        let mut back = |a: &attempts::Attempt| -> Result<(), Failure> {
            let Some((web_url, supervisor_url)) = server.as_ref() else {
                return Ok(());
            };
            // macOS: the login item is bound to the build that registered it (an app signed
            // ad hoc is its code hash): this build's is made at once when another build's is
            // there (agent::register_login_item, as the app's start does), and once more if
            // the server stays silent LOGIN_ITEM_RECHECK into the wait; what macOS says then
            // is the failure
            #[cfg(target_os = "macos")]
            let login: std::cell::RefCell<(bool, Option<Failure>)> =
                std::cell::RefCell::new((false, register_again(&a.to, false).err()));
            #[cfg(target_os = "macos")]
            if let Some(f) = login.borrow().1.clone() {
                return Err(f);
            }
            let began = std::time::Instant::now();
            #[cfg_attr(not(target_os = "macos"), allow(unused_mut))]
            let mut silent_since: Option<Instant> = None;
            let res = attempts::wait_for_server(
                &a.to,
                || {
                    let seen = server_seen(web_url, supervisor_url);
                    #[cfg(target_os = "macos")]
                    {
                        let since = *silent_since.get_or_insert_with(Instant::now);
                        if seen != attempts::Seen::Silent {
                            silent_since = None;
                        } else if since.elapsed() >= LOGIN_ITEM_RECHECK && !login.borrow().0 {
                            let out = register_again(&a.to, true).err();
                            *login.borrow_mut() = (true, out);
                        }
                    }
                    #[cfg(not(target_os = "macos"))]
                    let _ = &mut silent_since;
                    seen
                },
                || began.elapsed(),
                std::thread::sleep,
            );
            #[cfg(target_os = "macos")]
            if let (Err(_), Some(f)) = (&res, login.borrow().1.clone()) {
                return Err(f);
            }
            res.map_err(|last| server_not_back(&a.to, &last))
        };
        let back: Option<attempts::ServerBack<'_>> = if server.is_some() {
            Some(&mut back)
        } else {
            None
        };
        if let Some(failed) =
            attempts::settle_newest(&rec, &own_version(&handle), &attempts::Ctx::here(), back)
        {
            tell_the_order(&failed);
            notify_failed(&handle, &failed.to, &failed.code);
            refresh(&handle);
        }
    });

    // a round that panics is logged and the next one runs: the tray never freezes on
    // one bad poll (applog::keep_going)
    let handle = app.clone();
    std::thread::spawn(move || loop {
        applog::keep_going("the server's status poll", || {
            refresh(&handle);
            #[cfg(target_os = "linux")]
            recheck_catch_up(&handle);
        });
        std::thread::sleep(POLL_EVERY);
    });

    // an app that runs the server installs what its home orders (decision D1),
    // not what its own feed offers: its own check is a client's (and the Linux app's when
    // older than the server, set above)
    let handle = app.clone();
    std::thread::spawn(move || loop {
        applog::keep_going("the app's update check", || {
            // a locally built app can verify no release: it offers none
            if !shell(&handle).server_side() && !attempts::local_build() {
                check_own_feed(&handle);
            }
        });
        std::thread::sleep(UPDATE_CHECK_EVERY);
    });
    Ok(())
}

/// A client's check of its own feed: an update found shows in the tray; a check that
/// failed is logged (with the updater's error chain), and the next check is in
/// UPDATE_CHECK_EVERY.
fn check_own_feed(app: &AppHandle) {
    match tauri::async_runtime::block_on(check_feed(app, None)) {
        Ok(Some(u)) => client_update_found(app, &u.version),
        Ok(None) => {}
        Err(CheckErr::Updater(e)) => {
            applog::warn("the app's update check", attempts::error_chain(&e))
        }
        Err(CheckErr::Text(e)) => applog::warn("the app's update check", e),
    }
}

// ---------------------------------------------------------------------------
// Commands for the setup screens (bundled web app only; the remote
// capability does not grant them).
// ---------------------------------------------------------------------------

#[derive(Serialize)]
pub struct AppState {
    #[serde(flatten)]
    target: Target,
    server_available: bool,
    login_item: LoginItem,
    /// The user chose "Connect to another Maktaba…": setup must not adopt
    /// an already configured server on its own.
    reset: bool,
    /// The OS the app runs on ("macos", "windows", "linux"): the setup
    /// screens' words follow it ("this Mac" / "this PC", the menu bar / the
    /// tray; Epic 38 story 38.6).
    platform: &'static str,
    /// Story 13.13: the setup screens run in their own window, not this one (the main
    /// window's page shows nothing then).
    setup_window: bool,
}

#[tauri::command(async)]
pub fn app_state(app: AppHandle, window: tauri::WebviewWindow) -> AppState {
    let sh = shell(&app);
    let apart = app.state::<ownwindows::SetupApart>();
    let setup_window = ownwindows::setup_elsewhere(apart.get(), window.label());
    // the main window's page shows nothing from now on: it must ask again before it shows
    if setup_window && window.label() == webcache::MAIN {
        apart.tell_main();
    }
    AppState {
        setup_window,
        target: sh.target(),
        server_available: sh.server_bin.is_some(),
        login_item: agent::login_item(),
        reset: sh.force_setup.load(Ordering::SeqCst),
        platform: std::env::consts::OS,
    }
}

/// The main window's handle, the owner of a consent prompt a step raises
/// (Windows; setup::OWNER_WINDOW_ENV). None elsewhere, or with no window.
#[cfg(windows)]
fn owner_window(app: &AppHandle) -> Option<isize> {
    // story 13.13: the setup window, while the setup runs in it
    let window = app
        .get_webview_window(ownwindows::SETUP)
        .or_else(|| app.get_webview_window(webcache::MAIN))?;
    let hwnd = window.hwnd().ok()?;
    Some(hwnd.0 as isize)
}

#[cfg(not(windows))]
fn owner_window(_: &AppHandle) -> Option<isize> {
    None
}

/// Run one `maktaba-server setup --json` step. Progress lines go to
/// `on_progress`; the input (which may hold a password or token) is
/// passed on stdin and never logged.
#[tauri::command]
pub async fn setup_step(
    app: AppHandle,
    step: String,
    input: Value,
    on_progress: Channel<Progress>,
) -> Result<Value, StepError> {
    let bin = shell(&app).server_bin.clone().ok_or_else(|| StepError {
        code: "server_missing".into(),
        message: "This build of Maktaba does not include the server.".into(),
        field: None,
        params: None,
        details: Vec::new(),
    })?;
    let owner = setup::owner_env(owner_window(&app));
    let name = step.clone();
    let result = tauri::async_runtime::spawn_blocking(move || {
        let send = |p: Progress| {
            let _ = on_progress.send(p);
        };
        // Linux: status and check from this app's payload; a check that
        // passed installs the runtime, and every later step runs from its
        // copy (the venv must not be built against this app's AppImage mount
        // or package files)
        #[cfg(target_os = "linux")]
        let (bin, mut envs) = agent::linux::setup_server(&step, &bin, send)?;
        #[cfg(not(target_os = "linux"))]
        let mut envs: Vec<(String, String)> = Vec::new();
        // the owner of a consent prompt the step raises (Windows)
        envs.extend(owner);
        let result = setup::run_step(&bin, &envs, &step, &input, send)?;
        #[cfg(target_os = "linux")]
        agent::linux::after_step(&step, &result, send)?;
        Ok(result)
    })
    .await
    .unwrap_or_else(|e| {
        Err(StepError {
            code: "internal".into(),
            message: e.to_string(),
            field: None,
            params: None,
            details: Vec::new(),
        })
    });
    // the screen shows it in the reader's words; app.log keeps the step's code and English
    // (never its input, which may hold a password or token)
    if let Err(e) = &result {
        applog::warn(
            &format!("setup step {name} failed ({})", e.code),
            &e.message,
        );
    }
    result
}

/// After the `finish` step: register the login item (which starts the
/// server), then remember server mode. Async commands run off the main
/// thread (SMAppService and the status probe can take seconds).
#[tauri::command(async)]
pub fn finish_setup(
    app: AppHandle,
    web_url: String,
    supervisor_url: Option<String>,
) -> Result<LoginItem, String> {
    let web_url =
        mode::valid_local_url(&web_url).ok_or("the server's web address must be on this Mac")?;
    let supervisor_url = supervisor_url
        .and_then(|u| mode::valid_local_url(&u))
        .unwrap_or_else(|| format!("http://{}", status::DEFAULT_SUPERVISOR_ADDR));
    let sh = shell(&app);
    sh.mark_started();
    // Registered first: if it fails, no server mode is saved, and the next
    // launch shows setup again instead of waiting on a server that never starts.
    agent::register()?;
    sh.set_mode(AppMode::Server {
        web_url,
        supervisor_url,
    })?;
    refresh(&app);
    Ok(agent::login_item())
}

/// This app runs the server (its saved mode): the permissions reminder shows only then.
pub fn server_mode(app: &AppHandle) -> bool {
    matches!(shell(app).mode(), Some(AppMode::Server { .. }))
}

#[tauri::command(async)]
pub fn open_login_items(app: AppHandle) {
    // Windows: this turns the task on and starts the server, a Resume
    #[cfg(windows)]
    shell(&app).mark_started();
    #[cfg(not(windows))]
    let _ = app;
    agent::open_login_items_settings();
}

#[tauri::command(async)]
pub fn server_status(app: AppHandle) -> StatusView {
    shell(&app).status.locked().clone()
}

/// What open_local_server says while the server's processes run but its web app does not
/// answer yet (the starting screen keeps waiting on it, then says so with a retry).
const PAGE_NOT_ANSWERING: &str = "page_not_answering";

/// The starting screen calls this once the server is running: the window opens the local
/// web app once its page and its api answer (status::web_answers); until then it stays on
/// the starting screen, never on a page that cannot load.
#[tauri::command(async)]
pub fn open_local_server(app: AppHandle) -> Result<(), String> {
    match shell(&app).mode() {
        Some(AppMode::Server { web_url, .. }) => {
            if !status::web_answers(&web_url) {
                return Err(format!(
                    "{PAGE_NOT_ANSWERING}: the web app at {web_url} does not answer yet"
                ));
            }
            // Epic 46: Start in Big Screen opens the page at /big
            let start = app.state::<crate::bigscreen::BigScreen>().start();
            navigate_main(&app, &crate::bigscreen::entry_url(&web_url, start))?;
            // story 13.13: the setup window's server is open: the main window shows it
            ownwindows::setup_done(&app);
            Ok(())
        }
        _ => Err("this Mac does not run the server".into()),
    }
}

/// Client mode: connect the window to another Maktaba.
#[tauri::command(async)]
pub fn use_remote_server(app: AppHandle, url: String) -> Result<(), String> {
    let url = mode::valid_server_url(&url)
        .ok_or("enter an address that starts with http:// or https://")?;
    // this Mac no longer runs a server: take the login item out
    if matches!(
        agent::login_item(),
        LoginItem::Enabled | LoginItem::RequiresApproval
    ) {
        agent::unregister()?;
    }
    shell(&app).set_mode(AppMode::Client {
        server_url: url.clone(),
    })?;
    refresh(&app);
    navigate_main(&app, &url)?;
    ownwindows::setup_done(&app);
    Ok(())
}

/// Pages the setup screens may open in the browser (Plex link, the
/// Hugging Face token and model pages).
pub fn allowed_external(url: &str) -> bool {
    [
        "https://plex.tv/",
        "https://app.plex.tv/",
        "https://huggingface.co/",
    ]
    .iter()
    .any(|p| url.starts_with(p))
}

#[tauri::command(async)]
pub fn open_external(url: String) -> Result<(), String> {
    if !allowed_external(&url) {
        return Err(format!("not opening {url}"));
    }
    agent::open_path(std::ffi::OsStr::new(&url))
}

/// The tray's own icon (icons/tray.png, tools/icons/make-icons.py): the flat mark, 32 px,
/// which reads at menu-bar size where the app icon's thin lines do not. The status badges
/// are drawn on it (tray::badge).
fn tray_icon() -> Image<'static> {
    tauri::include_image!("icons/tray.png")
}

#[cfg(test)]
mod tests {

    #[test]
    fn the_error_dialog_offers_the_logs_only_where_the_server_runs() {
        let sentence = "The Maktaba server could not start.";
        let server = tray::entries(Lang::En, true, &ServerStatus::Running, false);
        let c = error_content(Lang::En, sentence, &["bind: in use"], &server);
        assert!(c.logs);
        assert_eq!(c.errors, vec!["bind: in use"]);
        // an app connected to another Maktaba has no logs of a server here
        let client = tray::entries(Lang::En, false, &ServerStatus::Running, false);
        assert!(!error_content(Lang::En, sentence, &[], &client).logs);
    }

    #[test]
    fn the_tray_panel_s_colour_follows_the_server() {
        assert_eq!(panel_tone(true, &ServerStatus::Running), "ok");
        assert_eq!(panel_tone(true, &ServerStatus::Starting), "busy");
        assert_eq!(panel_tone(true, &ServerStatus::Paused), "idle");
        assert_eq!(
            panel_tone(
                true,
                &ServerStatus::NotAnswering {
                    reason: "port".into()
                }
            ),
            "error"
        );
        // an app connected to another Maktaba runs no server here: no colour
        assert_eq!(panel_tone(false, &ServerStatus::Running), "none");
    }
    use super::*;

    /// On Windows the app's own update looks for room on the disk before it stops the server for
    /// it (the installer would refuse too, with the server stopped and the app closed): the
    /// order is in the source, as no test runs an update.
    #[test]
    fn an_update_looks_for_room_before_it_stops_the_server() {
        let src = include_str!("shell.rs");
        let run = &src[src.find("step(attempts::STEP_VERIFY)").expect("the verify")..];
        let room = run
            .find("room::short_here(file, unpacked?)")
            .expect("the look");
        let stop = run
            .find("spawn_blocking(agent::stop_for_install)")
            .expect("the stop");
        assert!(room < stop);
        let between = &run[room..stop];
        let refused = between
            .find("return Err(failed(Failure::new(")
            .expect("the refusal");
        assert!(between[refused..].contains("attempts::DISK_FULL"));
        // the server was not stopped for it: nothing has to start it again
        assert!(!run[..room].contains("stopped.store(true"));
    }

    #[test]
    fn the_status_window_says_the_home_s_order_else_an_update_to_click() {
        // story 13.13: the home's order installs by itself, by its time or shortly
        let order = autoinstall::Shown::Ready {
            version: "0.3.113".into(),
            by: "03:00".into(),
        };
        let v = update_view(Some(&order), true, Some("9.9.9".into()), false).unwrap();
        assert_eq!((v.version.as_str(), v.by.as_str()), ("0.3.113", "03:00"));
        assert!(!v.install, "an order is never a button");
        // the Linux app catching up with its server: a button, until it installs
        let v = update_view(None, true, Some("0.3.113".into()), false).unwrap();
        assert!(v.install && !v.installing && v.by.is_empty());
        assert!(update_view(None, true, None, true).unwrap().installing);
        // nothing on its way
        assert_eq!(
            update_view(None, false, Some("0.3.113".into()), false),
            None
        );
    }

    #[test]
    fn the_tray_icon_is_the_flat_mark_on_its_rounded_navy_tile() {
        let icon = tray_icon();
        assert_eq!((icon.width(), icon.height()), (32, 32));
        let px = |x: u32, y: u32| {
            let i = ((y * 32 + x) * 4) as usize;
            &icon.rgba()[i..i + 4]
        };
        // a rounded tile: the corners are clear, the edges' middles opaque navy
        assert_eq!(px(0, 0)[3], 0);
        let edge = px(16, 1);
        assert_eq!(edge[3], 255);
        assert!(edge[0] < 0x20 && edge[2] < 0x40, "{edge:?}");
        // and the gold mark in the middle
        let gold = (0..32u32)
            .flat_map(|y| (0..32u32).map(move |x| (x, y)))
            .filter(|&(x, y)| {
                let p = px(x, y);
                p[3] == 255 && p[0] > 0xb0 && p[1] > 0x80 && p[2] < 0x80
            })
            .count();
        assert!(gold >= 40, "{gold} gold pixels");
    }

    #[test]
    fn a_refused_login_item_whose_job_started_is_no_update_failure() {
        let to = "0.3.96";
        // 2026-11-08: Enabled, macOS refused the register, the registered job was started
        let started = login_item_after_update(to, LoginItem::Enabled, Ok(agent::Synced::Started));
        assert!(started.unwrap().unwrap().contains("registered job started"));
        assert_eq!(
            login_item_after_update(to, LoginItem::Enabled, Ok(agent::Synced::Unchanged)).unwrap(),
            None
        );
        assert!(login_item_after_update(
            to,
            LoginItem::NotRegistered,
            Ok(agent::Synced::Registered)
        )
        .unwrap()
        .unwrap()
        .contains("registered again"));
        // turned off in System Settings: the attempt says so
        let off = login_item_after_update(
            to,
            LoginItem::RequiresApproval,
            Ok(agent::Synced::NeedsApproval),
        )
        .unwrap_err();
        assert_eq!(off.code, attempts::RELAUNCH_FAILED);
        assert!(
            off.detail.contains("turned off in System"),
            "{}",
            off.detail
        );
        // a refusal with nothing to start stands, and an unsigned app keeps its code
        let refused = login_item_after_update(
            to,
            LoginItem::NotRegistered,
            Err("Operation not permitted (SMAppServiceErrorDomain 1)".into()),
        )
        .unwrap_err();
        assert_eq!(refused.code, attempts::RELAUNCH_FAILED);
        let unsigned = login_item_after_update(
            to,
            LoginItem::Enabled,
            Err(agent::login_item_error(
                "Codesigning failure (SMAppServiceErrorDomain 3)",
            )),
        )
        .unwrap_err();
        assert_eq!(unsigned.code, attempts::LOGIN_ITEM_UNSIGNED);
    }

    #[test]
    fn only_the_setup_sites_open_externally() {
        assert!(allowed_external("https://plex.tv/link"));
        assert!(allowed_external("https://huggingface.co/settings/tokens"));
        assert!(!allowed_external("https://plex.tv.evil.com/"));
        assert!(!allowed_external("http://plex.tv/link"));
        assert!(!allowed_external("file:///Applications"));
    }

    #[test]
    fn the_trays_web_items_are_ids_the_web_shell_resolves() {
        let known = std::fs::read_to_string(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../web/src/lib/desktop.ts"
        ))
        .unwrap();
        for tray in [
            "media-play",
            "media-pause",
            "tray-settings",
            "report-problem",
        ] {
            let id = web_menu_id(tray).unwrap();
            assert!(
                known.contains(&format!("\"{id}\"")),
                "{tray} forwards {id}, which desktop.ts must know"
            );
        }
        assert_eq!(web_menu_id("report-problem"), Some("report-problem"));
        assert_eq!(
            web_menu_id("server-pause"),
            None,
            "the shell acts on it itself"
        );
    }

    #[test]
    fn open_components_opens_the_components_settings_page() {
        assert_eq!(
            components_url("http://127.0.0.1:8088"),
            "http://127.0.0.1:8088/settings/components"
        );
        assert_eq!(
            components_url("http://127.0.0.1:8088/"),
            "http://127.0.0.1:8088/settings/components"
        );
    }

    // Epic 53 story 53.04: without a one-time link the tray opens the page itself, on the
    // same web address as the Components page
    #[test]
    fn the_recovery_page_is_on_the_servers_web_address() {
        assert_eq!(
            crate::recovery::page_url("http://127.0.0.1:8088"),
            components_url("http://127.0.0.1:8088").replace("/settings/components", "/recovery")
        );
    }
}
