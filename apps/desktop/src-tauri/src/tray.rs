// The menu-bar (tray) menu as data (Epic 36, story 36.5).
//
// `entries` decides what the menu shows for the app's mode and the
// server's status; lib.rs turns the list into a tauri Menu and rebuilds it
// only when the list changes. Keeping the decision pure keeps it testable
// without a running app.
//
// The ids are matched in lib.rs `on_tray_event`; `media-play`,
// `media-pause` and `preferences` are also forwarded to the web shell
// (web/src/lib/desktop.ts KNOWN_MENU_IDS). The words are the system's UI
// language's, English or Arabic (lang.rs).
use crate::attempts::{self, Attempt};
use crate::autoinstall::Shown;
use crate::lang::{fill, update_reason, Lang};
use crate::status::{ServerStatus, NO_ANSWER};

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Entry {
    Item {
        id: &'static str,
        label: String,
        enabled: bool,
    },
    Separator,
}

fn item(id: &'static str, label: impl Into<String>) -> Entry {
    Entry::Item {
        id,
        label: label.into(),
        enabled: true,
    }
}

fn note(label: impl Into<String>) -> Entry {
    Entry::Item {
        id: "status",
        label: label.into(),
        enabled: false,
    }
}

/// The one-line status shown at the top of the menu and as the tooltip.
/// `detail` is what the server reports it waits on (status::waiting_on: the
/// venv being built, the backup before an update, or why that failed), in
/// its English: the English tray shows it, a tray in another language says
/// the status in its own words without it. A server that does not answer has
/// no processes to wait on: the line of server.log that says why (cut to fit
/// the tooltip), as the log has it, is the reason.
pub fn status_line(lang: Lang, status: &ServerStatus, detail: Option<&str>) -> String {
    let w = lang.words();
    match status {
        ServerStatus::SetupNeeded => w.setup_needed.into(),
        ServerStatus::Paused => w.paused.into(),
        ServerStatus::Stopped => w.stopped.into(),
        ServerStatus::Running => w.running.into(),
        ServerStatus::Starting => match (detail, w.starting_on) {
            (Some(d), Some(line)) => fill(line, &[("detail", d)]),
            _ => w.starting.into(),
        },
        ServerStatus::Problem { roles } => {
            let roles = roles.join(w.list_sep);
            match (detail, w.cannot_start) {
                (Some(d), Some(line)) => fill(line, &[("roles", &roles), ("detail", d)]),
                (Some(_), None) => fill(w.cannot_start_plain, &[("roles", &roles)]),
                (None, _) => fill(w.keeps_stopping, &[("roles", &roles)]),
            }
        }
        ServerStatus::NotAnswering { reason } => {
            let reason = if reason == NO_ANSWER {
                w.no_answer
            } else {
                reason
            };
            fill(w.has_a_problem, &[("reason", reason)])
        }
    }
}

/// The longest tooltip Windows shows (NOTIFYICONDATA's 128 UTF-16 units,
/// with its terminator).
const TOOLTIP_MAX: usize = 127;

/// The tooltip: the status line, shortened with an ellipsis to what the
/// tray can show.
pub fn tooltip(line: &str) -> String {
    if line.encode_utf16().count() <= TOOLTIP_MAX {
        return line.to_string();
    }
    let mut out = String::new();
    let mut units = 0;
    for c in line.chars() {
        units += c.len_utf16();
        if units > TOOLTIP_MAX - 1 {
            break;
        }
        out.push(c);
    }
    out.push('…');
    out
}

/// The badge of a problem: processes that keep failing, or a server whose
/// agent runs but that does not answer (the tray says "Maktaba has a problem"
/// for both).
const BADGE_PROBLEM: [u8; 3] = [0xd3, 0x3a, 0x2c];
/// The badge of an update ready: violet, far in hue from the tray icon's navy
/// and gold (icons/tray.png, the flat mark: #050D1F, #E3B252; a blue badge once
/// vanished into the old blue icon at 16 px) and from the other badges.
const BADGE_UPDATE: [u8; 3] = [0xc7, 0x52, 0xe8];
const BADGE_RUNNING: [u8; 3] = [0x2e, 0x9d, 0x4f];
/// A deep amber: a light one (#E0A100) was 2:1 on a light taskbar.
const BADGE_STARTING: [u8; 3] = [0xb9, 0x7d, 0x00];
const BADGE_STOPPED: [u8; 3] = [0x8a, 0x8a, 0x8a];

/// The status badge on the tray icon (Windows and Linux; the Mac's menu-bar
/// item keeps its plain icon): red a problem, then violet an update ready,
/// else green running, amber starting, grey paused or stopped; none before
/// setup. A problem outranks the update: it is what needs the user first.
/// Every badge has 3:1 contrast or more on a light and on a dark taskbar.
pub fn badge_color(status: &ServerStatus, update_ready: bool) -> Option<[u8; 3]> {
    match status {
        ServerStatus::SetupNeeded => None,
        ServerStatus::Problem { .. } | ServerStatus::NotAnswering { .. } => Some(BADGE_PROBLEM),
        _ if update_ready => Some(BADGE_UPDATE),
        ServerStatus::Running => Some(BADGE_RUNNING),
        ServerStatus::Starting => Some(BADGE_STARTING),
        ServerStatus::Paused | ServerStatus::Stopped => Some(BADGE_STOPPED),
    }
}

/// The badge of an app that runs no server (Windows and Linux): violet while its own feed
/// offers an update, else none (it has no server status to show).
pub fn client_badge(update_ready: bool) -> Option<[u8; 3]> {
    update_ready.then_some(BADGE_UPDATE)
}

/// The entries with item `id`'s label (and whether it can be clicked) replaced: the update
/// item while its download runs, or the portable app's. Entries without it stay as they are.
pub fn with_label(mut entries: Vec<Entry>, id: &str, label: &str, clickable: bool) -> Vec<Entry> {
    for e in &mut entries {
        if let Entry::Item {
            id: this,
            label: l,
            enabled,
        } = e
        {
            if *this == id {
                *l = label.to_string();
                *enabled = clickable;
            }
        }
    }
    entries
}

/// The update item while `version` downloads: the share of `total` when it is known, else
/// the megabytes so far.
pub fn download_label(lang: Lang, version: &str, got: u64, total: Option<u64>) -> String {
    let progress = match total.filter(|t| *t > 0) {
        Some(t) => format!("{}%", (got.saturating_mul(100) / t).min(100)),
        None => format!("{} MB", got / (1 << 20)),
    };
    fill(
        lang.words().update_downloading,
        &[("version", version), ("progress", &progress)],
    )
}

/// The icon (RGBA, `width` × `height`) with a round badge of `color` in its
/// bottom-right corner, ringed in white so it reads on a dark or light
/// taskbar, its edge anti-aliased. Drawn at run time: no icon file per state.
pub fn badge(rgba: &[u8], width: u32, height: u32, color: [u8; 3]) -> Vec<u8> {
    let mut out = rgba.to_vec();
    let (w, h) = (width as f32, height as f32);
    let r = (w.min(h) * 0.22).max(2.0);
    let ring = (r / 4.0).max(1.0);
    let (cx, cy) = (w - r - ring, h - r - ring);
    let px = |x: u32, y: u32| ((y * width + x) * 4) as usize;
    for y in 0..height {
        for x in 0..width {
            let d = ((x as f32 + 0.5 - cx).powi(2) + (y as f32 + 0.5 - cy).powi(2)).sqrt();
            // coverage of the badge (with its ring) and of its colored disc
            let outer = (r + ring + 0.5 - d).clamp(0.0, 1.0);
            if outer == 0.0 {
                continue;
            }
            let inner = (r + 0.5 - d).clamp(0.0, 1.0);
            let i = px(x, y);
            if i + 3 >= out.len() {
                continue;
            }
            for (k, c) in color.iter().enumerate() {
                let fill = *c as f32 * inner + 255.0 * (1.0 - inner);
                out[i + k] = (fill * outer + out[i + k] as f32 * (1.0 - outer)).round() as u8;
            }
            out[i + 3] = (255.0 * outer + out[i + 3] as f32 * (1.0 - outer)).round() as u8;
        }
    }
    out
}

/// The error dialog's sentence when the tray item `id` failed, in `lang`.
pub fn action_failed(lang: Lang, id: &str) -> &'static str {
    let w = lang.words();
    match id {
        "server-pause" => w.pause_failed,
        "server-resume" => w.resume_failed,
        "stop-and-quit" => w.stop_failed,
        "open-logs" | "update-logs" | "update-log-folder" => w.logs_failed,
        "change-server" => w.setup_failed,
        _ => w.action_failed,
    }
}

/// The tray menu, in `lang`. `server` is false in client mode (the window
/// connects to another Maktaba and this Mac runs no server): then the menu
/// has no server items and Quit is a plain Quit.
pub fn entries(lang: Lang, server: bool, status: &ServerStatus, update_ready: bool) -> Vec<Entry> {
    entries_with_model(lang, server, status, update_ready, None, None)
}

/// The tray menu with what the server waits on in its status line (`detail`,
/// status::waiting_on: the venv being built, the backup before an update)
/// and the language model's line (status::model_line) under it: ready, or
/// downloading with its progress.
pub fn entries_with_model(
    lang: Lang,
    server: bool,
    status: &ServerStatus,
    update_ready: bool,
    model: Option<&str>,
    detail: Option<&str>,
) -> Vec<Entry> {
    entries_with_order(lang, server, status, update_ready, None, model, detail)
}

/// entries_with_model with the release the home ordered: its item in the update's place,
/// saying when Maktaba updates and restarts (by the window's end, shortly, or now at the
/// home's go). It is no button: the order installs by itself (decision D1,
/// 2026-10-27).
pub fn entries_with_order(
    lang: Lang,
    server: bool,
    status: &ServerStatus,
    update_ready: bool,
    order: Option<&Shown>,
    model: Option<&str>,
    detail: Option<&str>,
) -> Vec<Entry> {
    let w = lang.words();
    let mut out = Vec::new();
    if server {
        out.push(note(status_line(lang, status, detail)));
        if let Some(line) = model {
            out.push(Entry::Item {
                id: "model-status",
                label: line.to_string(),
                enabled: false,
            });
        }
        match order {
            Some(o) => out.push(Entry::Item {
                id: "update",
                label: order_label(lang, o),
                enabled: false,
            }),
            None if update_ready => out.push(item("update", w.update_ready)),
            None => {}
        }
        out.push(Entry::Separator);
    } else if update_ready {
        // an app that runs no server updates from its own feed (the Intel Mac app, an app
        // connected to another Maktaba, the Windows portable: decision D1)
        out.push(item("update", w.update_ready));
        out.push(Entry::Separator);
    }
    out.push(item("show", w.open));
    // the server's status in its own window (story 13.13), once there is a server
    if server && *status != ServerStatus::SetupNeeded {
        out.push(item("show-status", w.show_status));
    }
    if !server {
        // client mode: the way back to the setup screens (another address,
        // or this Mac when the build carries the server)
        out.push(item("change-server", w.change_server));
    }
    if server {
        match status {
            ServerStatus::SetupNeeded => {}
            ServerStatus::Paused | ServerStatus::Stopped => {
                out.push(item("server-resume", w.resume))
            }
            _ => out.push(item("server-pause", w.pause)),
        }
        out.push(item("open-logs", w.open_logs));
        // the Components page of this machine's home, in the browser (story 51.10)
        if *status != ServerStatus::SetupNeeded {
            out.push(item("open-components", w.open_components));
        }
    }
    out.push(Entry::Separator);
    out.push(item("media-play", w.play));
    out.push(item("media-pause", w.pause_playback));
    out.push(Entry::Separator);
    out.push(item("tray-settings", w.settings));
    // Epic 53 story 53.15: the web app's Report a problem, in the window
    out.push(item("report-problem", w.report_problem));
    out.push(Entry::Separator);
    if server && *status != ServerStatus::SetupNeeded {
        out.push(item("quit", w.quit_server_runs));
        out.push(item("stop-and-quit", w.stop_and_quit));
    } else {
        out.push(item("quit", w.quit));
    }
    out
}

/// The words for the home's order (the tray's item, the window menu's on Linux, and the
/// OS notification, once when it is staged here and once at its go: the Mac's menu-bar
/// item has no badge to show it): Maktaba updates and restarts by itself, by the window's
/// end, shortly, or now.
pub fn order_label(lang: Lang, order: &Shown) -> String {
    let w = lang.words();
    match order {
        Shown::Ready { version, by } if by.is_empty() => {
            fill(w.order_soon, &[("version", version)])
        }
        Shown::Ready { version, by } => fill(w.order_by, &[("version", version), ("time", by)]),
        Shown::Installing { version } => fill(w.order_now, &[("version", version)]),
    }
}

/// The menu's line about the last update attempt when it failed (update-attempts.md: until
/// the next attempt): "Update to <v> failed: <reason>". None when it did not fail, or when
/// this app (`own`) reached its release another way since (a newer release, or that one
/// installed by hand); a failure at the relaunch on the release the app runs stays: the app
/// came back on it, its server did not.
pub fn failed_line(lang: Lang, last: Option<&Attempt>, own: &str) -> Option<String> {
    let a = last.filter(|a| a.outcome == attempts::FAILED)?;
    let reached = !a.to.is_empty() && attempts::at_least(own, &a.to);
    let its_server = a.step == attempts::STEP_RELAUNCH && attempts::at_least(&a.to, own);
    if reached && !its_server {
        return None;
    }
    let version = if a.to.is_empty() { "?" } else { a.to.as_str() };
    Some(fill(
        lang.words().update_failed_line,
        &[
            ("version", version),
            ("reason", update_reason(lang, &a.code)),
        ],
    ))
}

/// The OS notification's text for an update to `version` that failed with `code`.
pub fn failed_notice(lang: Lang, version: &str, code: &str) -> String {
    let version = if version.is_empty() { "?" } else { version };
    fill(
        lang.words().update_failed_notice,
        &[("version", version), ("reason", update_reason(lang, code))],
    )
}

/// The menu with the failed update's line (failed_line) under the status line (on top in
/// client mode, which has none), and under it the way to its details: "See the logs" (the
/// web logs page of this machine's server at the attempt's time; `see_logs`: there is a
/// server here to show them) and "Open the log folder" (app.log and server.log).
pub fn with_failed_update(
    mut entries: Vec<Entry>,
    line: Option<String>,
    lang: Lang,
    see_logs: bool,
) -> Vec<Entry> {
    let Some(label) = line else {
        return entries;
    };
    let w = lang.words();
    let at = usize::from(matches!(
        entries.first(),
        Some(Entry::Item { id: "status", .. })
    ));
    let mut add = vec![Entry::Item {
        id: "update-failed",
        label,
        enabled: false,
    }];
    if see_logs {
        add.push(item("update-logs", w.see_logs));
    }
    add.push(item("update-log-folder", w.open_log_folder));
    entries.splice(at..at, add);
    entries
}

/// The window menu's Server submenu (Linux without a tray, Epic 39 story
/// 39.8; lib.rs builds it, shell.rs keeps it in step): the tray's server
/// items under ids prefixed with WINDOW_PREFIX. Every menu's events reach
/// both the tray's and the app's handler, so the ids must differ.
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub const WINDOW_PREFIX: &str = "window-";
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub const WINDOW_MENU_ID: &str = "window-server";
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub const WINDOW_STATUS_ID: &str = "window-status";

/// The tray with the recovery console's item after Open Components (a machine that runs
/// the server, Epic 53 story 53.04) and, when the launcher cut the server off (story
/// 53.05), what it says and its choices at the top.
pub fn with_recovery(
    mut entries: Vec<Entry>,
    lang: Lang,
    server: bool,
    cant: Option<&crate::recovery::CantStart>,
) -> Vec<Entry> {
    if !server {
        return entries;
    }
    let w = lang.words();
    let after = |want: &str| {
        entries
            .iter()
            .position(|e| matches!(e, Entry::Item { id, .. } if *id == want))
    };
    let at = after("open-components")
        .or_else(|| after("open-logs"))
        .map(|i| i + 1)
        .unwrap_or(entries.len());
    entries.insert(
        at.min(entries.len()),
        item("open-recovery", w.open_recovery),
    );
    if let Some(c) = cant {
        let mut top = vec![
            Entry::Item {
                id: "cant-start",
                label: fill(w.cant_start, &[("count", &c.exits.len().to_string())]),
                enabled: false,
            },
            item("start-retry", w.cant_start_retry),
            item("start-safe", w.cant_start_safe),
        ];
        if let Some(v) = c.rollback.as_deref().filter(|v| !v.is_empty()) {
            top.push(item(
                "start-rollback",
                fill(w.cant_start_rollback, &[("version", v)]),
            ));
        }
        top.push(Entry::Separator);
        let rest = std::mem::take(&mut entries);
        entries = top;
        entries.extend(rest);
    }
    entries
}

/// The submenu's items, in order: a tray item's id (its label is
/// window_label's), or None for a separator.
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub const WINDOW_ITEMS: &[Option<&str>] = &[
    // the status window (story 13.13): without a tray, the way to the server's status
    Some("show-status"),
    None,
    Some("update"),
    None,
    Some("server-pause"),
    Some("server-resume"),
    Some("open-logs"),
    Some("open-components"),
    None,
    Some("stop-and-quit"),
];

/// The submenu's title in `lang`.
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub fn window_menu_title(lang: Lang) -> &'static str {
    lang.words().window_menu
}

/// A window item's label in `lang`: the tray item's, the update said as what
/// it does from a menu.
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub fn window_label(lang: Lang, id: &str) -> Option<&'static str> {
    let w = lang.words();
    Some(match id {
        "show-status" => w.show_status,
        "update" => w.install_update,
        "server-pause" => w.pause,
        "server-resume" => w.resume,
        "open-logs" => w.open_logs,
        "open-components" => w.open_components,
        "stop-and-quit" => w.stop_and_quit,
        _ => return None,
    })
}

/// The window menu's update item: the home's order said as the tray says it, else
/// window_label's (what the update does from a menu).
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub fn window_update_label(lang: Lang, order: Option<&Shown>) -> String {
    match order {
        Some(o) => order_label(lang, o),
        None => lang.words().install_update.to_string(),
    }
}

/// A window item is enabled when the tray menu would offer it.
#[cfg_attr(not(target_os = "linux"), allow(dead_code))]
pub fn window_enabled(entries: &[Entry], id: &str) -> bool {
    entries
        .iter()
        .any(|e| matches!(e, Entry::Item { id: i, enabled: true, .. } if *i == id))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_failed_update_says_why_under_the_status_until_the_next_attempt() {
        let failed = Attempt {
            to: "0.3.0".into(),
            outcome: attempts::FAILED.into(),
            code: attempts::NEEDS_ADMIN.into(),
            ..Attempt::default()
        };
        let line = failed_line(Lang::En, Some(&failed), "0.3.0-rc.5");
        assert_eq!(
            line.as_deref(),
            Some("Update to 0.3.0 failed: replacing the app needs an administrator's password")
        );
        let server = entries(Lang::En, true, &ServerStatus::Running, false);
        let with = with_failed_update(server.clone(), line.clone(), Lang::En, true);
        assert_eq!(
            ids(&with)[..4],
            [
                "status",
                "update-failed",
                "update-logs",
                "update-log-folder"
            ]
        );
        assert!(!window_enabled(&with, "update-failed"));
        assert!(window_enabled(&with, "update-logs") && window_enabled(&with, "update-log-folder"));
        let labels: Vec<&str> = with
            .iter()
            .filter_map(|e| match e {
                Entry::Item {
                    id: "update-logs" | "update-log-folder",
                    label,
                    ..
                } => Some(label.as_str()),
                _ => None,
            })
            .collect();
        assert_eq!(labels, ["See the logs", "Open the log folder"]);
        // client mode: no server here to show the logs page, the folder still
        let client = entries(Lang::Ar, false, &ServerStatus::SetupNeeded, false);
        let with = with_failed_update(client, line.clone(), Lang::Ar, false);
        assert_eq!(ids(&with)[..2], ["update-failed", "update-log-folder"]);
        assert!(!ids(&with).contains(&"update-logs"));
        // the next attempt (running, or installed) takes the line and its items away
        let mut next = failed.clone();
        next.outcome = attempts::RUNNING.into();
        assert_eq!(failed_line(Lang::En, Some(&next), "0.3.0-rc.5"), None);
        // reached another way since (a newer app, or the release installed by hand): gone;
        // the app on the release while its server did not come back: it stays
        assert_eq!(failed_line(Lang::En, Some(&failed), "0.3.1"), None);
        assert_eq!(failed_line(Lang::En, Some(&failed), "0.3.0"), None);
        let mut server_down = failed.clone();
        server_down.step = attempts::STEP_RELAUNCH.into();
        server_down.code = attempts::LOGIN_ITEM_UNSIGNED.into();
        assert!(failed_line(Lang::En, Some(&server_down), "0.3.0").is_some());
        assert_eq!(failed_line(Lang::En, Some(&server_down), "0.3.1"), None);
        let none = with_failed_update(server.clone(), None, Lang::En, true);
        assert_eq!(none, server);
        assert!(!ids(&none).iter().any(|id| id.starts_with("update-")));
        assert_eq!(
            action_failed(Lang::En, "update-logs"),
            Lang::En.words().logs_failed
        );
        assert!(failed_notice(Lang::Ar, "0.3.0", attempts::DISK_FULL).contains("0.3.0"));
        assert_eq!(
            failed_notice(Lang::En, "", attempts::NO_NETWORK),
            "Maktaba could not update to ?: this machine could not reach the internet"
        );
    }

    fn ids(e: &[Entry]) -> Vec<&'static str> {
        e.iter()
            .filter_map(|x| match x {
                Entry::Item { id, .. } => Some(*id),
                Entry::Separator => None,
            })
            .collect()
    }

    #[test]
    fn client_mode_has_no_server_items() {
        let e = entries(Lang::En, false, &ServerStatus::Stopped, false);
        assert_eq!(
            ids(&e),
            [
                "show",
                "change-server",
                "media-play",
                "media-pause",
                "tray-settings",
                "report-problem",
                "quit"
            ]
        );
    }

    /// An app that runs no server shows its own feed's update (the Intel Mac app, an app
    /// connected to another Maktaba, the Windows portable), with its badge on Windows and
    /// Linux; the update item's label follows its download, or the portable's words.
    #[test]
    fn a_client_shows_its_update() {
        let e = entries(Lang::En, false, &ServerStatus::SetupNeeded, true);
        assert_eq!(ids(&e)[..2], ["update", "show"]);
        assert_eq!(client_badge(true), Some(BADGE_UPDATE));
        assert_eq!(client_badge(false), None);
        let e = with_label(e, "update", "Downloading Maktaba 1.5.0: 45%", false);
        assert!(
            matches!(&e[0], Entry::Item { label, enabled: false, .. } if label.ends_with("45%"))
        );
        assert_eq!(
            download_label(Lang::En, "1.5.0", 45, Some(100)),
            "Downloading Maktaba 1.5.0: 45%"
        );
        assert_eq!(
            download_label(Lang::En, "1.5.0", 3 << 20, None),
            "Downloading Maktaba 1.5.0: 3 MB"
        );
        // no update item: nothing changes
        let plain = entries(Lang::En, false, &ServerStatus::SetupNeeded, false);
        assert_eq!(
            ids(&with_label(plain.clone(), "update", "x", true)),
            ids(&plain)
        );
    }

    #[test]
    fn running_server_offers_pause_and_both_quits() {
        let e = entries(Lang::En, true, &ServerStatus::Running, false);
        assert_eq!(
            ids(&e),
            [
                "status",
                "show",
                "show-status",
                "server-pause",
                "open-logs",
                "open-components",
                "media-play",
                "media-pause",
                "tray-settings",
                "report-problem",
                "quit",
                "stop-and-quit"
            ]
        );
        assert!(e.contains(&Entry::Item {
            id: "show-status",
            label: "Server status".into(),
            enabled: true
        }));
        assert_eq!(
            e[0],
            Entry::Item {
                id: "status",
                label: "Maktaba is running".into(),
                enabled: false
            }
        );
    }

    #[test]
    fn stopped_or_paused_server_offers_resume() {
        for s in [ServerStatus::Stopped, ServerStatus::Paused] {
            let e = entries(Lang::En, true, &s, false);
            assert!(ids(&e).contains(&"server-resume"));
            assert!(!ids(&e).contains(&"server-pause"));
        }
    }

    #[test]
    fn starting_and_problem_can_still_be_paused() {
        for s in [
            ServerStatus::Starting,
            ServerStatus::Problem {
                roles: vec!["pipeline".into()],
            },
            ServerStatus::NotAnswering {
                reason: "the server does not answer".into(),
            },
        ] {
            let got = ids(&entries(Lang::En, true, &s, false));
            assert!(got.contains(&"server-pause") && got.contains(&"open-logs"));
        }
    }

    #[test]
    fn setup_needed_has_no_pause_or_stop() {
        let e = entries(Lang::En, true, &ServerStatus::SetupNeeded, false);
        let got = ids(&e);
        assert!(!got.contains(&"server-pause") && !got.contains(&"server-resume"));
        assert!(!got.contains(&"stop-and-quit"));
        // no server yet: no status window (story 13.13)
        assert!(!got.contains(&"show-status"));
        assert!(e.contains(&Entry::Item {
            id: "quit",
            label: "Quit".into(),
            enabled: true
        }));
    }

    #[test]
    fn the_language_model_line_sits_under_the_status() {
        let line = "Language model: downloading qwen2.5:7b (42%)";
        let e = entries_with_model(
            Lang::En,
            true,
            &ServerStatus::Running,
            true,
            Some(line),
            None,
        );
        assert_eq!(ids(&e)[..3], ["status", "model-status", "update"]);
        assert_eq!(
            e[1],
            Entry::Item {
                id: "model-status",
                label: line.into(),
                enabled: false
            }
        );
        // client mode shows no server lines
        let e = entries_with_model(
            Lang::En,
            false,
            &ServerStatus::Stopped,
            false,
            Some(line),
            None,
        );
        assert!(!ids(&e).contains(&"model-status"));
    }

    #[test]
    fn update_ready_adds_the_install_item_under_the_status() {
        let e = entries(Lang::En, true, &ServerStatus::Running, true);
        assert_eq!(ids(&e)[..2], ["status", "update"]);
    }

    /// Decision D1 (2026-10-27): the home's order is said, never a button: Maktaba
    /// updates and restarts by itself, by the window's end, shortly, or now at the go.
    #[test]
    fn the_home_s_order_says_when_it_installs_and_is_no_button() {
        let label = |e: &[Entry]| match &e[1] {
            Entry::Item { label, enabled, .. } => (label.clone(), *enabled),
            Entry::Separator => panic!("no item"),
        };
        let on = |order: Shown| {
            entries_with_order(
                Lang::En,
                true,
                &ServerStatus::Running,
                false,
                Some(&order),
                None,
                None,
            )
        };
        let by = on(Shown::Ready {
            version: "1.5.0".into(),
            by: "07:00".into(),
        });
        assert_eq!(ids(&by)[..2], ["status", "update"]);
        assert_eq!(
            label(&by),
            (
                "Maktaba will update to 1.5.0 and restart by 07:00".into(),
                false
            )
        );
        let soon = on(Shown::Ready {
            version: "1.5.0".into(),
            by: String::new(),
        });
        assert_eq!(
            label(&soon),
            (
                "Maktaba will update to 1.5.0 and restart shortly".into(),
                false
            )
        );
        let now = on(Shown::Installing {
            version: "1.5.0".into(),
        });
        assert_eq!(
            label(&now),
            ("Maktaba is updating to 1.5.0 now".into(), false)
        );
        // no word of a click, in either language
        for lang in [Lang::En, Lang::Ar] {
            let w = lang.words();
            for line in [w.order_by, w.order_soon, w.order_now] {
                assert!(
                    !line.to_lowercase().contains("click") && !line.contains("انقر"),
                    "{line}"
                );
            }
        }
    }

    #[test]
    fn the_window_menu_says_the_order_as_the_tray_does() {
        for lang in [Lang::En, Lang::Ar] {
            for order in [
                Shown::Ready {
                    version: "1.5.0".into(),
                    by: "07:00".into(),
                },
                Shown::Ready {
                    version: "1.5.0".into(),
                    by: String::new(),
                },
                Shown::Installing {
                    version: "1.5.0".into(),
                },
            ] {
                let tray = entries_with_order(
                    lang,
                    true,
                    &ServerStatus::Running,
                    true,
                    Some(&order),
                    None,
                    None,
                );
                let tray_label = tray.iter().find_map(|e| match e {
                    Entry::Item {
                        id: "update",
                        label,
                        ..
                    } => Some(label.clone()),
                    _ => None,
                });
                assert_eq!(
                    Some(window_update_label(lang, Some(&order))),
                    tray_label,
                    "{lang:?} {order:?}"
                );
                // the window's item is no button either
                assert!(!window_enabled(&tray, "update"), "{lang:?} {order:?}");
            }
            // no order: what the update does from a menu
            assert_eq!(
                window_update_label(lang, None),
                window_label(lang, "update").unwrap()
            );
        }
    }

    #[test]
    fn the_notification_says_when_it_installs() {
        let ready = Shown::Ready {
            version: "1.5.0".into(),
            by: "2026-10-28 07:00".into(),
        };
        assert_eq!(
            order_label(Lang::En, &ready),
            "Maktaba will update to 1.5.0 and restart by 2026-10-28 07:00"
        );
        let ar = order_label(Lang::Ar, &ready);
        assert!(
            ar.contains("1.5.0") && ar.contains("2026-10-28 07:00") && ar.contains("مكتبة"),
            "{ar}"
        );
        let now = order_label(
            Lang::Ar,
            &Shown::Installing {
                version: "1.5.0".into(),
            },
        );
        assert!(now.contains("1.5.0") && now != ar, "{now}");
    }

    #[test]
    fn the_window_menu_speaks_both_languages() {
        for lang in [Lang::En, Lang::Ar] {
            for id in WINDOW_ITEMS.iter().flatten() {
                let label = window_label(lang, id).unwrap_or_default();
                assert!(!label.is_empty(), "{lang:?} {id}");
            }
            assert!(!window_menu_title(lang).is_empty());
        }
        assert_eq!(window_menu_title(Lang::Ar), "الخادم");
        assert_eq!(
            window_label(Lang::En, "update"),
            Some("Install update and restart")
        );
        assert_eq!(
            window_label(Lang::Ar, "server-resume"),
            Some("استئناف الخادم")
        );
        assert_eq!(window_label(Lang::En, "show"), None);
        assert_eq!(window_label(Lang::Ar, "show-status"), Some("حالة الخادم"));
        assert_eq!(WINDOW_ITEMS[0], Some("show-status"));
        assert_eq!(
            window_label(Lang::Ar, "open-components"),
            Some("فتح المكوّنات")
        );
        assert_eq!(
            window_label(Lang::En, "open-components"),
            Some("Open Components")
        );
        // the status line lists the roles with Arabic's comma
        assert!(status_line(
            Lang::Ar,
            &ServerStatus::Problem {
                roles: vec!["pipeline".into(), "streaming".into()]
            },
            None
        )
        .contains("pipeline، streaming"));
        assert!(status_line(
            Lang::Ar,
            &ServerStatus::NotAnswering {
                reason: "another launcher runs this install".into()
            },
            None
        )
        .ends_with("another launcher runs this install"));
    }

    #[test]
    fn status_lines() {
        assert_eq!(
            status_line(Lang::En, &ServerStatus::Starting, None),
            "Maktaba is starting…"
        );
        assert_eq!(
            status_line(
                Lang::En,
                &ServerStatus::Problem {
                    roles: vec!["pipeline".into(), "streaming".into()]
                },
                None
            ),
            "Maktaba: pipeline, streaming keeps stopping"
        );
        assert_eq!(
            status_line(
                Lang::En,
                &ServerStatus::NotAnswering {
                    reason: "another launcher runs this install".into()
                },
                None
            ),
            "Maktaba has a problem: another launcher runs this install"
        );
    }

    #[test]
    fn status_lines_say_what_the_server_waits_on() {
        let d = Some("Installing the transcription tools (40%)");
        assert_eq!(
            status_line(Lang::En, &ServerStatus::Starting, d),
            "Maktaba is starting: Installing the transcription tools (40%)"
        );
        assert_eq!(
            status_line(
                Lang::En,
                &ServerStatus::Problem {
                    roles: vec!["api".into()]
                },
                Some("the backup before the update failed")
            ),
            "Maktaba: api cannot start (the backup before the update failed)"
        );
        assert_eq!(
            status_line(Lang::En, &ServerStatus::Running, d),
            "Maktaba is running"
        );
        let e = entries_with_model(Lang::En, true, &ServerStatus::Starting, false, None, d);
        assert_eq!(
            e[0],
            Entry::Item {
                id: "status",
                label: "Maktaba is starting: Installing the transcription tools (40%)".into(),
                enabled: false
            }
        );
    }

    #[test]
    fn a_server_that_does_not_answer_says_why_in_the_menu_and_the_tooltip() {
        let s = ServerStatus::NotAnswering {
            reason: "another launcher runs this install".into(),
        };
        // it has no processes to wait on: the reason is the line, whatever the detail
        assert_eq!(
            status_line(Lang::En, &s, Some("Installing")),
            "Maktaba has a problem: another launcher runs this install"
        );
        let e = entries_with_model(Lang::En, true, &s, false, None, None);
        assert_eq!(
            e[0],
            Entry::Item {
                id: "status",
                label: "Maktaba has a problem: another launcher runs this install".into(),
                enabled: false
            }
        );
        assert!(ids(&e).contains(&"server-pause") && ids(&e).contains(&"open-logs"));
        // the longest reason the log gives fits the tooltip whole, in any script
        for word in ["x", "مكتبة"] {
            let log = format!("Error: {}", [word; 300].join(" "));
            let reason = crate::status::failure_in_log(&log).expect("a reason");
            let line = status_line(Lang::En, &ServerStatus::NotAnswering { reason }, None);
            assert_eq!(tooltip(&line), line, "cut twice: {line}");
            assert!(line.encode_utf16().count() <= TOOLTIP_MAX);
        }
    }

    #[test]
    fn tooltips_fit_the_tray() {
        assert_eq!(tooltip("Maktaba is running"), "Maktaba is running");
        let long = format!("Maktaba is starting: {}", "مكتبة ".repeat(40));
        let t = tooltip(&long);
        assert!(t.encode_utf16().count() <= TOOLTIP_MAX, "{t}");
        assert!(t.ends_with('…') && long.starts_with(t.trim_end_matches('…')));
    }

    #[test]
    fn badge_colors_follow_the_status() {
        assert_eq!(badge_color(&ServerStatus::SetupNeeded, true), None);
        let running = badge_color(&ServerStatus::Running, false);
        let starting = badge_color(&ServerStatus::Starting, false);
        let problem = badge_color(
            &ServerStatus::Problem {
                roles: vec!["api".into()],
            },
            false,
        );
        let not_answering = ServerStatus::NotAnswering {
            reason: "the server does not answer".into(),
        };
        assert_eq!(
            badge_color(&not_answering, false),
            problem,
            "a server that does not answer is a problem"
        );
        let stopped = badge_color(&ServerStatus::Stopped, false);
        assert_eq!(stopped, badge_color(&ServerStatus::Paused, false));
        let update = badge_color(&ServerStatus::Running, true);
        let all = [running, starting, problem, stopped, update];
        for (i, a) in all.iter().enumerate() {
            assert!(a.is_some());
            for b in &all[i + 1..] {
                assert_ne!(a, b, "two states share a badge");
            }
        }
    }

    #[test]
    fn a_problem_outranks_an_update_which_outranks_the_rest() {
        let problems = [
            ServerStatus::Problem {
                roles: vec!["api".into()],
            },
            ServerStatus::NotAnswering {
                reason: "the server does not answer".into(),
            },
        ];
        for s in &problems {
            assert_eq!(badge_color(s, true), Some(BADGE_PROBLEM), "{s:?}");
            assert_eq!(badge_color(s, false), Some(BADGE_PROBLEM), "{s:?}");
        }
        for s in [
            ServerStatus::Running,
            ServerStatus::Starting,
            ServerStatus::Paused,
            ServerStatus::Stopped,
        ] {
            assert_eq!(badge_color(&s, true), Some(BADGE_UPDATE), "{s:?}");
            assert_ne!(badge_color(&s, false), Some(BADGE_UPDATE), "{s:?}");
        }
        assert_eq!(badge_color(&ServerStatus::SetupNeeded, true), None);
    }

    /// WCAG relative luminance.
    fn luminance([r, g, b]: [u8; 3]) -> f64 {
        let lin = |c: u8| {
            let c = c as f64 / 255.0;
            if c <= 0.04045 {
                c / 12.92
            } else {
                ((c + 0.055) / 1.055).powf(2.4)
            }
        };
        0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b)
    }

    fn contrast(a: [u8; 3], b: [u8; 3]) -> f64 {
        let (x, y) = (luminance(a), luminance(b));
        (x.max(y) + 0.05) / (x.min(y) + 0.05)
    }

    fn hue([r, g, b]: [u8; 3]) -> f64 {
        let (r, g, b) = (r as f64, g as f64, b as f64);
        let (max, min) = (r.max(g).max(b), r.min(g).min(b));
        let d = max - min;
        let h = if d == 0.0 {
            0.0
        } else if max == r {
            ((g - b) / d).rem_euclid(6.0)
        } else if max == g {
            (b - r) / d + 2.0
        } else {
            (r - g) / d + 4.0
        };
        h * 60.0
    }

    fn hue_apart(a: [u8; 3], b: [u8; 3]) -> f64 {
        let d = (hue(a) - hue(b)).abs();
        d.min(360.0 - d)
    }

    #[test]
    fn the_update_badge_stands_out_on_the_icon_and_either_taskbar() {
        // the tray icon's navy ground and gold mark (icons/tray.png, the flat mark the
        // badge is drawn on)
        for icon in [[0x05, 0x0d, 0x1f], [0xe3, 0xb2, 0x52]] {
            // a blue badge once sat 4 degrees from the old blue icon at 1.24:1
            assert!(
                hue_apart(BADGE_UPDATE, icon) >= 60.0,
                "{}",
                hue(BADGE_UPDATE)
            );
            assert!(contrast(BADGE_UPDATE, icon) >= 1.5);
        }
        // and it is not read as a problem
        assert!(hue_apart(BADGE_UPDATE, BADGE_PROBLEM) >= 60.0);
    }

    #[test]
    fn every_badge_reads_on_either_taskbar_and_apart_from_the_others() {
        // Windows 11's light and dark taskbars
        let (light, dark) = ([0xf3, 0xf3, 0xf3], [0x20, 0x20, 0x20]);
        let all = [
            ("problem", BADGE_PROBLEM),
            ("update", BADGE_UPDATE),
            ("running", BADGE_RUNNING),
            ("starting", BADGE_STARTING),
            ("stopped", BADGE_STOPPED),
        ];
        for (name, c) in all {
            let (l, d) = (contrast(c, light), contrast(c, dark));
            assert!(l >= 3.0, "{name} on a light taskbar: {l:.2}:1");
            assert!(d >= 3.0, "{name} on a dark taskbar: {d:.2}:1");
        }
        // the coloured ones 30 degrees of hue apart or more (grey has none)
        let coloured = &all[..4];
        for (i, (a, ca)) in coloured.iter().enumerate() {
            for (b, cb) in &coloured[i + 1..] {
                let apart = hue_apart(*ca, *cb);
                assert!(apart >= 30.0, "{a} and {b}: {apart:.0} degrees");
            }
        }
        // amber stays amber, between the red and the green
        let h = hue(BADGE_STARTING);
        assert!((30.0..=50.0).contains(&h), "starting's hue {h:.0}");
        assert!(hue_apart(BADGE_STARTING, BADGE_UPDATE) >= 90.0);
    }

    #[test]
    fn a_failed_tray_item_says_which_in_the_trays_language() {
        assert_eq!(
            action_failed(Lang::En, "server-pause"),
            "The server could not be paused."
        );
        assert_eq!(
            action_failed(Lang::Ar, "server-resume"),
            "تعذّر استئناف الخادم."
        );
        assert_eq!(action_failed(Lang::Ar, "open-logs"), "تعذّر فتح السجلات.");
        // every item that can fail has its own sentence; the rest share one
        let e = entries(Lang::En, true, &ServerStatus::Running, true);
        let own = ["server-pause", "stop-and-quit", "open-logs"];
        for id in ids(&e) {
            let s = action_failed(Lang::En, id);
            assert_eq!(own.contains(&id), s != EN_ACTION_FAILED, "{id}");
        }
        assert_ne!(action_failed(Lang::En, "change-server"), EN_ACTION_FAILED);
        assert_ne!(action_failed(Lang::En, "server-resume"), EN_ACTION_FAILED);
    }

    const EN_ACTION_FAILED: &str = "That did not work.";

    #[test]
    fn an_arabic_tray_says_it_in_arabic() {
        let ar = Lang::Ar;
        let e = entries(ar, true, &ServerStatus::Running, true);
        let labels: Vec<&str> = e
            .iter()
            .filter_map(|x| match x {
                Entry::Item { label, .. } => Some(label.as_str()),
                Entry::Separator => None,
            })
            .collect();
        assert_eq!(
            labels,
            [
                "مكتبة تعمل",
                "التحديث جاهز: أعد التشغيل لتثبيته",
                "فتح مكتبة",
                "حالة الخادم",
                "إيقاف الخادم مؤقتًا",
                "فتح السجلات",
                "فتح المكوّنات",
                "تشغيل",
                "إيقاف التشغيل مؤقتًا",
                "الإعدادات",
                "الإبلاغ عن مشكلة…",
                "خروج (يبقى الخادم عاملًا)",
                "إيقاف الخادم والخروج",
            ]
        );
        // the same ids as in English: lib.rs and the web shell match them
        assert_eq!(
            ids(&e),
            ids(&entries(Lang::En, true, &ServerStatus::Running, true))
        );
        let client = entries(ar, false, &ServerStatus::Stopped, false);
        assert!(client.contains(&item("change-server", "الاتصال بمكتبة أخرى…")));
        assert!(client.contains(&item("quit", "خروج")));
    }

    #[test]
    fn an_arabic_tray_leaves_the_servers_english_out() {
        let d = Some("Installing the transcription tools (40%)");
        assert_eq!(
            status_line(Lang::Ar, &ServerStatus::Starting, d),
            "مكتبة قيد التشغيل…"
        );
        let api = ServerStatus::Problem {
            roles: vec!["api".into()],
        };
        assert_eq!(
            status_line(Lang::Ar, &api, Some("the backup before the update failed")),
            "مكتبة: تعذّر تشغيل api"
        );
        assert_eq!(status_line(Lang::Ar, &api, None), "مكتبة: يتكرر توقف api");
        // the log's own line stays as the log has it; the reason it names
        // when the log says nothing is the tray's
        let lock = ServerStatus::NotAnswering {
            reason: "another launcher runs this install".into(),
        };
        assert_eq!(
            status_line(Lang::Ar, &lock, None),
            "في مكتبة مشكلة: another launcher runs this install"
        );
        let quiet = ServerStatus::NotAnswering {
            reason: NO_ANSWER.into(),
        };
        assert_eq!(
            status_line(Lang::Ar, &quiet, None),
            "في مكتبة مشكلة: الخادم لا يستجيب"
        );
        assert_eq!(
            status_line(Lang::En, &quiet, None),
            "Maktaba has a problem: the server does not answer"
        );
        // the longest reason fits the tooltip in Arabic too
        let log = format!("Error: {}", ["x"; 300].join(" "));
        let reason = crate::status::failure_in_log(&log).expect("a reason");
        let line = status_line(Lang::Ar, &ServerStatus::NotAnswering { reason }, None);
        assert_eq!(tooltip(&line), line);
    }

    #[test]
    fn the_badge_is_drawn_in_the_bottom_right_corner() {
        let (w, h) = (32u32, 32u32);
        let icon: Vec<u8> = (0..w * h).flat_map(|_| [10u8, 20, 30, 255]).collect();
        let out = badge(&icon, w, h, [200, 0, 0]);
        assert_eq!(out.len(), icon.len());
        let at = |x: u32, y: u32| {
            let i = ((y * w + x) * 4) as usize;
            [out[i], out[i + 1], out[i + 2], out[i + 3]]
        };
        assert_eq!(
            at(0, 0),
            [10, 20, 30, 255],
            "the icon is untouched away from the badge"
        );
        assert_eq!(at(w / 2, h / 2), [10, 20, 30, 255]);
        // the disc's middle is the color, its rim white
        let r = 32.0f32 * 0.22;
        let ring = (r / 4.0).max(1.0);
        let c = (32.0 - r - ring) as u32;
        assert_eq!(at(c, c), [200, 0, 0, 255]);
        let rim = (32.0 - ring / 2.0 - 0.5) as u32;
        let p = at(c, rim.min(h - 1));
        assert!(p[0] > 200 && p[1] > 150 && p[2] > 150, "rim {p:?}");
        // a transparent icon gets an opaque badge
        let clear = vec![0u8; (w * h * 4) as usize];
        let out = badge(&clear, w, h, [0, 0, 200]);
        let i = ((c * w + c) * 4) as usize;
        assert_eq!(&out[i..i + 4], &[0, 0, 200, 255]);
        assert_eq!(&out[..4], &[0, 0, 0, 0]);
    }

    #[test]
    fn the_window_menu_offers_what_the_tray_offers() {
        let window_ids: Vec<&str> = WINDOW_ITEMS.iter().flatten().copied().collect();
        assert_eq!(
            window_ids,
            [
                "show-status",
                "update",
                "server-pause",
                "server-resume",
                "open-logs",
                "open-components",
                "stop-and-quit"
            ]
        );
        let running = entries(Lang::En, true, &ServerStatus::Running, false);
        assert!(
            window_enabled(&running, "server-pause")
                && window_enabled(&running, "show-status")
                && window_enabled(&running, "stop-and-quit")
        );
        assert!(!window_enabled(&running, "server-resume") && !window_enabled(&running, "update"));
        let paused = entries(Lang::En, true, &ServerStatus::Paused, true);
        assert!(window_enabled(&paused, "server-resume") && window_enabled(&paused, "update"));
        assert!(!window_enabled(&paused, "server-pause"));
        // client mode: no server items at all
        let client = entries(Lang::En, false, &ServerStatus::SetupNeeded, false);
        assert!(window_ids.iter().all(|id| !window_enabled(&client, id)));
        // the disabled status line is never "offered"
        assert!(!window_enabled(&running, "status"));
        // the window's ids never collide with the tray's (both handlers see every event)
        for id in &window_ids {
            assert!(!ids(&running).contains(&format!("{WINDOW_PREFIX}{id}").as_str()));
        }
    }

    // Epic 53 (53.04, 53.05): a server's tray offers the recovery page after Open
    // Components; a cut-off server's tray says so first, with the launcher's choices.
    #[test]
    fn the_recovery_page_and_the_cant_start_choices() {
        let base = entries(Lang::En, true, &ServerStatus::Running, false);
        let e = with_recovery(base.clone(), Lang::En, true, None);
        let i = ids(&e);
        let at = i.iter().position(|x| *x == "open-components").unwrap();
        assert_eq!(i[at + 1], "open-recovery");
        assert_eq!(
            ids(&with_recovery(base.clone(), Lang::En, false, None)),
            ids(&base)
        );
        let cant = crate::recovery::CantStart {
            version: "0.3.50".into(),
            exits: vec![serde_json::json!({}); 3],
            last_lines: vec![],
            rollback: Some("0.3.49".into()),
        };
        let e = with_recovery(base, Lang::Ar, true, Some(&cant));
        assert_eq!(
            &ids(&e)[..4],
            ["cant-start", "start-retry", "start-safe", "start-rollback"]
        );
        match &e[0] {
            Entry::Item { label, enabled, .. } => {
                assert!(label.contains("تعذّر تشغيل مكتبة") && label.contains('3') && !enabled)
            }
            _ => panic!("the first entry says it"),
        }
        match &e[3] {
            Entry::Item { label, .. } => assert!(label.contains("0.3.49")),
            _ => panic!("the rollback names its version"),
        }
    }
}
