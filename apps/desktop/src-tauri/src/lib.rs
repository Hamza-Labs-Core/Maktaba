// Tauri 2 application entry point (library form so platform shims —
// notably mobile — can call run() without re-declaring main).
//
// Wires:
//   - the native menu bar with all custom items + accelerators
//     (Story 13.1 AC-1, Story 13.7) AND an app-level `on_menu_event`
//     handler that emits a `menu` event carrying the clicked item id.
//     The shared web bundle (web/src/lib/desktop.ts) subscribes and
//     routes it (navigate / scan / open-picker / …). Before this, every
//     custom item was a dead no-op — the headline Epic 13 gap.
//   - the system-tray icon + menu (Story 13.4) with Show / Hide / Quit
//     and a window-close interception so closing hides to tray instead
//     of quitting (Story 13.4 AC-5).
//   - window-state persistence (Story 13.1 AC-2), the auto-update
//     plugin (Story 13.8) and the notification plugin (Epic 35: a release
//     the home ordered is ready to install here).
//   - `discover_servers` — passive mDNS browse for `_maktaba._tcp.local.`
//     (Story 13.5) and `app_version` for the Settings→About skew check
//     (Story 13.8), both exposed via the invoke handler.
//   - Epic 36: the menu-bar item with the server's status, the server
//     login item and the first-run setup commands (shell.rs), and the
//     `--server-agent` mode the LaunchAgent runs (agent.rs).
use std::time::Duration;

use serde::Serialize;
use tauri::{
    menu::{CheckMenuItem, Menu, MenuItem, PredefinedMenuItem, Submenu},
    Emitter, Manager, WindowEvent,
};
use tauri_plugin_deep_link::DeepLinkExt;

mod agent;
mod applog;
mod attempts;
mod autoinstall;
mod bigscreen;
mod crashes;
mod flavour;
mod frame;
mod lang;
mod mode;
mod ownwindows;
mod permissions;
mod recovery;
mod redact;
mod room;
mod run_entry;
mod setup;
mod shell;
mod shelldialog;
mod status;
mod statusview;
mod tray;
mod traypanel;
mod webcache;

use shell::focus_main;

#[tauri::command]
fn app_version() -> String {
    env!("CARGO_PKG_VERSION").to_string()
}

#[derive(Debug, Clone, Serialize)]
pub struct DiscoveredServer {
    pub name: String,
    pub host: String,
    pub port: u16,
    pub addresses: Vec<String>,
}

/// Passive mDNS discovery of Maktaba servers on the LAN (Story 13.5).
///
/// Browses `_maktaba._tcp.local.` for `timeout_ms` (default 2s — a
/// short, low-bandwidth passive scan, not a continuous advertiser) and
/// returns the resolved instances. The first-launch wizard / "Switch
/// server" picker calls this via `invoke('discover_servers')`.
#[tauri::command]
async fn discover_servers(timeout_ms: Option<u64>) -> Result<Vec<DiscoveredServer>, String> {
    use mdns_sd::{ServiceDaemon, ServiceEvent};

    let daemon = ServiceDaemon::new().map_err(|e| e.to_string())?;
    let service_type = "_maktaba._tcp.local.";
    let receiver = daemon.browse(service_type).map_err(|e| e.to_string())?;

    let deadline = std::time::Instant::now()
        + Duration::from_millis(timeout_ms.unwrap_or(2000).clamp(250, 10_000));
    let mut found: Vec<DiscoveredServer> = Vec::new();

    while std::time::Instant::now() < deadline {
        let remaining = deadline.saturating_duration_since(std::time::Instant::now());
        match receiver.recv_timeout(remaining) {
            Ok(ServiceEvent::ServiceResolved(info)) => {
                let addresses: Vec<String> =
                    info.get_addresses().iter().map(|a| a.to_string()).collect();
                found.push(DiscoveredServer {
                    name: info.get_fullname().to_string(),
                    host: info.get_hostname().to_string(),
                    port: info.get_port(),
                    addresses,
                });
            }
            Ok(_) => {}
            Err(_) => break, // timeout / channel closed → stop scanning
        }
    }

    // Best-effort shutdown; ignore errors (daemon drops anyway).
    let _ = daemon.shutdown();
    Ok(found)
}

/// The windows whose state is not kept (the window-state plugin leaves them alone): each has a
/// size and a place of its own. The plugin restores a window inside its build, whatever the
/// builder says: one with no state kept yet is shown with the focus, and one with a state gets
/// its size in physical pixels back, the wrong size on a screen of another scale.
const UNSAVED_WINDOWS: [&str; 4] = [
    traypanel::LABEL,
    shelldialog::LABEL,
    ownwindows::SETUP,
    ownwindows::STATUS,
];

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    // every panic, in any mode and any thread, is a line in app.log (applog.rs): a Windows
    // release has no console, and a thread's panic otherwise ends it without a word
    applog::install_panic_hook();

    // The LaunchAgent (macOS) or the sign-in task (Windows) runs this
    // executable as `Maktaba --server-agent`: become the server's agent
    // instead of opening a window. The Windows installer's hooks run it with
    // --server-start / --server-stop / --server-remove.
    match std::env::args().nth(1).as_deref() {
        Some(agent::AGENT_FLAG) => match agent::run_server_agent() {
            Ok(code) => std::process::exit(code),
            Err(e) => {
                // launchd and Task Scheduler keep no stderr: app.log says why
                eprintln!("maktaba --server-agent: {e}");
                applog::error("the server agent could not start the server", &e);
                std::process::exit(1);
            }
        },
        #[cfg(windows)]
        Some(flag @ (agent::START_FLAG | agent::STOP_FLAG | agent::REMOVE_FLAG)) => {
            std::process::exit(agent::installer_hook(flag))
        }
        _ => {}
    }
    // macOS: this build, before an install can swap the bundle under it (the login item
    // is then the new build's to register, agent::login_item_step)
    #[cfg(target_os = "macos")]
    agent::remember_this_build();

    // Linux (Epic 39): without a StatusNotifier host there is no tray to come
    // back from. Closing the window then quits the app (the server is a
    // systemd unit and keeps running), and the window's menu carries the
    // tray's server items.
    #[cfg(target_os = "linux")]
    let keep_in_tray = agent::linux::tray_available();
    #[cfg(not(target_os = "linux"))]
    let keep_in_tray = true;
    // Started at sign-in (the Linux autostart entry, the Windows Run value:
    // `--hidden`): the window is made hidden, and only the tray shows; the
    // saved window state keeps its size and place but does not show it.
    let hidden = keep_in_tray && std::env::args().any(|a| a == agent::HIDDEN_FLAG);
    let mut window_state =
        tauri_plugin_window_state::Builder::default().with_denylist(&UNSAVED_WINDOWS);
    if hidden {
        use tauri_plugin_window_state::StateFlags;
        window_state = window_state.with_state_flags(StateFlags::all() - StateFlags::VISIBLE);
    }

    let mut builder = tauri::Builder::default();

    // single-instance is desktop-only and MUST be the first plugin
    // registered (Tauri requirement). On a second launch — e.g. the OS
    // spawning a new process to deliver a `maktaba://` URL on
    // Windows/Linux — this focuses the already-running window instead of
    // opening a new one; the `deep-link` feature forwards the URL to
    // on_open_url.
    #[cfg(desktop)]
    {
        builder = builder.plugin(tauri_plugin_single_instance::init(|app, argv, _cwd| {
            // the server asking for an app update it ordered (Epic 35): no window
            if argv.iter().any(|a| a.starts_with(autoinstall::INSTALL_URL)) {
                shell::install_requested(app);
                return;
            }
            focus_main(app);
        }));
    }

    builder
        .plugin(tauri_plugin_deep_link::init())
        .plugin(window_state.build())
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_fs::init())
        .plugin(tauri_plugin_shell::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        // the OS notification of a release the home ordered, ready here (shell.rs)
        .plugin(tauri_plugin_notification::init())
        .setup(move |app| {
            // Deep links (`maktaba://…`, Story 13.x). At runtime we
            // register the scheme (no-op when the bundle already owns it
            // via tauri.conf.json; required for `cargo tauri dev` on
            // Linux) and forward every opened URL to the frontend as a
            // `deep-link` event. The shared web shell maps it to an SPA
            // route via deepLinkToPath() (web/src/lib/native.ts), reusing
            // the exact same parser the Capacitor shell uses.
            {
                let handle = app.handle().clone();
                // Runtime scheme registration is a desktop concern (on
                // mobile the scheme is declared in the manifest). Best-
                // effort: dev builds may lack registration rights.
                #[cfg(desktop)]
                if let Err(e) = app.deep_link().register_all() {
                    applog::warn("maktaba:// links could not be registered", e);
                }
                app.deep_link().on_open_url(move |event| {
                    let urls: Vec<String> = event.urls().iter().map(|u| u.to_string()).collect();
                    if urls.iter().any(|u| u.starts_with(autoinstall::INSTALL_URL)) {
                        shell::install_requested(&handle);
                        return;
                    }
                    if !urls.is_empty() {
                        focus_main(&handle);
                        if let Err(e) = handle.emit("deep-link", urls) {
                            applog::warn("a maktaba:// link could not reach the window", e);
                        }
                    }
                });
            }

            // Menu bar (Story 13.1 AC-1 / Story 13.7).
            let handle = app.handle();
            // Epic 46: big screen's setting, read before the menu shows its mark
            app.manage(bigscreen::BigScreen::new(&shell::state_dir(handle)));
            // story 13.10: the page's claim on the window's frame (frame.rs)
            app.manage(frame::Frame::default());
            // story 13.13: the setup and status windows (ownwindows.rs)
            app.manage(ownwindows::SetupApart::default());
            app.manage(ownwindows::Pending::default());
            app.manage(ownwindows::KeepInTray(keep_in_tray));
            let menu = build_menu(handle, !keep_in_tray)?;
            app.set_menu(menu)?;

            // App-level menu handler (Story 13.1 / 13.7) — emit the
            // clicked item id to the frontend, which owns the routing.
            // Predefined items (quit/close/copy/…) are handled natively
            // and never reach here, so this is purely the custom set. The
            // window's Server items (Linux without a tray) act here.
            app.on_menu_event(|app, event| menu_event(app, event.id().as_ref()));

            // The window (tauri.conf.json's, made here): on a release's first
            // start its web caches are cleared before it loads (webcache.rs),
            // whichever way the app started; hidden when started at sign-in.
            shell::open_window(handle, hidden)?;
            // Epic 46: Start in Big Screen opens it full screen (the server's
            // page loads at /big: bigscreen::entry_url)
            // (story 13.13: not while the setup runs; its end applies it)
            if bigscreen::full_screen_at_start(
                app.state::<bigscreen::BigScreen>().start(),
                hidden,
                shell::launch_setup(handle),
            ) {
                if let Err(e) = bigscreen::set_full_screen(handle, true) {
                    applog::warn("Start in Big Screen could not go full screen", e);
                }
            }

            // System tray / menu-bar item (Story 13.4, Epic 36 story
            // 36.5): server status, Open Maktaba, Pause/Resume server,
            // Open logs, the player's Play / Pause, Settings, Quit (the
            // window only) and Stop server and quit. See shell.rs/tray.rs.
            shell::init(handle)?;
            // story 13.13: a machine not set up shows its setup window, the main one hidden
            shell::setup_at_start(handle, hidden);

            // Close-to-tray (Story 13.4 AC-5): closing the window hides
            // it instead of terminating the app; Quit (tray/menu) still
            // exits. In server mode the server keeps running either way.
            // Linux without a tray: closing it quits, with any other window of the app's open
            // (the status window, a dialog) too.
            if let Some(main) = app.get_webview_window(webcache::MAIN) {
                let win = main.clone();
                main.on_window_event(move |event| match event {
                    WindowEvent::CloseRequested { api, .. } => {
                        match ownwindows::on_close(webcache::MAIN, keep_in_tray) {
                            ownwindows::Closing::Hide => {
                                api.prevent_close();
                                let _ = win.hide();
                            }
                            ownwindows::Closing::Quit => win.app_handle().exit(0),
                            ownwindows::Closing::Close => {}
                        }
                    }
                    // story 13.10: the title bar's maximize button follows the window
                    WindowEvent::Resized(_) => frame::on_resized(&win),
                    _ => {}
                });
            }

            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            app_version,
            discover_servers,
            shell::app_state,
            shell::setup_step,
            shell::finish_setup,
            shell::open_login_items,
            shell::server_status,
            shell::open_local_server,
            shell::use_remote_server,
            shell::open_external,
            permissions::host_permissions,
            permissions::open_privacy_pane,
            permissions::permissions_seen,
            bigscreen::big_screen_state,
            bigscreen::set_big_screen,
            bigscreen::set_big_screen_start,
            crashes::shell_crashes,
            crashes::shell_crashes_sent,
            frame::frame_claim,
            frame::frame_action,
            frame::frame_menu_items,
            frame::frame_menu,
            ownwindows::status_window_state,
            ownwindows::status_window_action,
            traypanel::tray_panel_state,
            traypanel::tray_panel_choose,
            traypanel::tray_panel_hide,
            shelldialog::shell_dialog_content,
            shelldialog::shell_dialog_choose,
        ])
        .run(tauri::generate_context!())
        .unwrap_or_else(|e| {
            // the app could not start (its window, its tray, a plugin): app.log says why
            applog::error("Maktaba could not start", &e);
            eprintln!("maktaba: {e}");
            std::process::exit(1);
        });
}

/// A menu item chosen, from the menu bar or from the title bar's menu (frame.rs): the
/// shell's own items act here, and every other id goes to the window as a `menu` event,
/// which the web app routes (`resolveMenuAction`).
pub(crate) fn menu_event(app: &tauri::AppHandle, id: &str) {
    let id = id.to_string();
    #[cfg(target_os = "linux")]
    if let Some(tray_id) = id.strip_prefix(tray::WINDOW_PREFIX) {
        shell::on_window_menu(app, tray_id);
        return;
    }
    // story 13.13: during setup the main window is hidden and blank: no big screen for it
    if bigscreen::ignored_in_setup(&id, shell::setup_running(app)) {
        return;
    }
    // Epic 46: Start in Big Screen is the shell's own setting; Big
    // Screen goes full screen here and the page opens /big on the event
    if id == bigscreen::START_MENU_ID {
        bigscreen::on_start_menu(app);
        return;
    }
    // Big Screen on a page already in big screen leaves it, so the
    // one shortcut goes in and out; Leave Big Screen always leaves
    let id = match bigscreen::leaves(&id, bigscreen::in_big_screen(app)) {
        Some(leave) => {
            bigscreen::on_leave_menu(app);
            leave.to_string()
        }
        None => {
            if id == bigscreen::MENU_ID {
                bigscreen::on_menu(app);
            }
            id
        }
    };
    if let Err(e) = app.emit("menu", &id) {
        applog::warn(&format!("the menu item {id} could not reach the window"), e);
    }
}

/// The window's menu bar. `server_items`: add the tray's server items as a
/// Server menu (Linux without a tray; shell.rs keeps them in step).
fn build_menu(app: &tauri::AppHandle, server_items: bool) -> tauri::Result<Menu<tauri::Wry>> {
    // CROSS-LANGUAGE CONTRACT: every custom `MenuItem::with_id(...)` id
    // below (and the `format!("library-{slot}")` ids) is the cross-language
    // contract with the web shell. They MUST stay in sync with
    // `resolveMenuAction` / `KNOWN_MENU_IDS` in `web/src/lib/desktop.ts`
    // (the authoritative mirror) — a typo on either side silently makes the
    // menu item a dead no-op (`resolveMenuAction` returns `null`).
    //
    //
    // The words follow the system's language (lang.rs MenuWords, story 13.10): the Mac's
    // menu bar, and the title bar's menu on Windows and Linux (frame.rs), which lists these
    // same items.
    let lang = lang::Lang::system();
    let w = lang.menu();
    // Maktaba menu (macOS: appears as the app name; Win/Linux: leftmost)
    let about = PredefinedMenuItem::about(app, Some(w.about), None)?;
    let prefs = MenuItem::with_id(app, "preferences", w.settings, true, Some("CmdOrCtrl+,"))?;
    let switch_server =
        MenuItem::with_id(app, "switch-server", w.switch_server, true, None::<&str>)?;
    let quit = PredefinedMenuItem::quit(app, Some(w.quit))?;
    let app_menu = Submenu::with_items(
        app,
        w.app,
        true,
        &[
            &about,
            &PredefinedMenuItem::separator(app)?,
            &prefs,
            &switch_server,
            &PredefinedMenuItem::separator(app)?,
            &quit,
        ],
    )?;

    // File menu — New Window (Cmd+N) + New Private Window (Cmd+Shift+N).
    let new_window = MenuItem::with_id(app, "new-window", w.new_window, true, Some("CmdOrCtrl+N"))?;
    let new_private = MenuItem::with_id(
        app,
        "new-private",
        w.new_private,
        true,
        Some("CmdOrCtrl+Shift+N"),
    )?;
    let close = PredefinedMenuItem::close_window(app, Some(w.close_window))?;
    let file_menu = Submenu::with_items(app, w.file, true, &[&new_window, &new_private, &close])?;

    // Edit menu
    let edit_menu = Submenu::with_items(
        app,
        w.edit,
        true,
        &[
            &PredefinedMenuItem::undo(app, Some(w.undo))?,
            &PredefinedMenuItem::redo(app, Some(w.redo))?,
            &PredefinedMenuItem::separator(app)?,
            &PredefinedMenuItem::cut(app, Some(w.cut))?,
            &PredefinedMenuItem::copy(app, Some(w.copy))?,
            &PredefinedMenuItem::paste(app, Some(w.paste))?,
            &PredefinedMenuItem::select_all(app, Some(w.select_all))?,
        ],
    )?;

    // View menu — Find/Focus Search (Cmd+F) + fullscreen.
    let focus_search = MenuItem::with_id(app, "focus-search", w.find, true, Some("CmdOrCtrl+F"))?;
    // Epic 46: big-screen mode, and the app's start in it (bigscreen.rs)
    let big_screen = MenuItem::with_id(
        app,
        bigscreen::MENU_ID,
        w.big_screen,
        true,
        Some(bigscreen::ACCELERATOR),
    )?;
    let big_screen_leave = MenuItem::with_id(
        app,
        bigscreen::LEAVE_MENU_ID,
        w.leave_big_screen,
        true,
        None::<&str>,
    )?;
    let big_screen_start = CheckMenuItem::with_id(
        app,
        bigscreen::START_MENU_ID,
        w.start_big_screen,
        true,
        app.state::<bigscreen::BigScreen>().start(),
        None::<&str>,
    )?;
    app.manage(bigscreen::StartCheck(big_screen_start.clone()));
    let view_menu = Submenu::with_items(
        app,
        w.view,
        true,
        &[
            &focus_search,
            &PredefinedMenuItem::fullscreen(app, Some(w.full_screen))?,
            &PredefinedMenuItem::separator(app)?,
            &big_screen,
            &big_screen_leave,
            &big_screen_start,
        ],
    )?;

    // Library menu — Scan (Cmd+R) + Cmd+1..9 library-slot switching
    // (Story 13.7).
    let scan = MenuItem::with_id(
        app,
        "scan-library",
        w.scan_library,
        true,
        Some("CmdOrCtrl+R"),
    )?;
    let mut lib_items: Vec<MenuItem<tauri::Wry>> = Vec::with_capacity(9);
    for slot in 1..=9u8 {
        lib_items.push(MenuItem::with_id(
            app,
            format!("library-{slot}"),
            lang::fill(w.library_slot, &[("n", &lang.digits(u32::from(slot)))]),
            true,
            Some(format!("CmdOrCtrl+{slot}")),
        )?);
    }
    // Submenu::with_items wants &[&dyn IsMenuItem]; build the slice.
    let mut lib_refs: Vec<&dyn tauri::menu::IsMenuItem<tauri::Wry>> = Vec::new();
    lib_refs.push(&scan);
    let sep = PredefinedMenuItem::separator(app)?;
    lib_refs.push(&sep);
    for it in &lib_items {
        lib_refs.push(it);
    }
    let lib_menu = Submenu::with_items(app, w.library, true, &lib_refs)?;

    // Window menu (macOS gets the system one via predefined items)
    let window_menu = Submenu::with_items(
        app,
        w.window,
        true,
        &[
            &PredefinedMenuItem::minimize(app, Some(w.minimize))?,
            &PredefinedMenuItem::maximize(app, Some(w.zoom))?,
        ],
    )?;

    // Help menu
    let docs = MenuItem::with_id(app, "open-docs", w.documentation, true, None::<&str>)?;
    // Epic 53 story 53.15: the web app's form, to this home's admin
    let report = MenuItem::with_id(app, "report-problem", w.report_problem, true, None::<&str>)?;
    let help_menu = Submenu::with_items(app, w.help, true, &[&docs, &report])?;

    let menu = Menu::with_items(
        app,
        &[
            &app_menu,
            &file_menu,
            &edit_menu,
            &view_menu,
            &lib_menu,
            &window_menu,
            &help_menu,
        ],
    )?;
    if server_items {
        menu.insert(&server_menu(app)?, 1)?;
    }
    Ok(menu)
}

/// The Server menu: the status line (disabled), then the tray's server items,
/// all disabled until the first status refresh enables what applies.
fn server_menu(app: &tauri::AppHandle) -> tauri::Result<Submenu<tauri::Wry>> {
    // the tray's words (lang.rs)
    let lang = lang::Lang::system();
    let sub = Submenu::with_id(
        app,
        tray::WINDOW_MENU_ID,
        tray::window_menu_title(lang),
        true,
    )?;
    sub.append(&MenuItem::with_id(
        app,
        tray::WINDOW_STATUS_ID,
        lang.words().brand,
        false,
        None::<&str>,
    )?)?;
    sub.append(&PredefinedMenuItem::separator(app)?)?;
    for entry in tray::WINDOW_ITEMS {
        match entry {
            Some(id) => sub.append(&MenuItem::with_id(
                app,
                format!("{}{id}", tray::WINDOW_PREFIX),
                tray::window_label(lang, id).unwrap_or(id),
                false,
                None::<&str>,
            )?)?,
            None => sub.append(&PredefinedMenuItem::separator(app)?)?,
        }
    }
    Ok(sub)
}
