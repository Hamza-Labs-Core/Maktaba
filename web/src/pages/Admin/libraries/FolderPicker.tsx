// The folder picker of the Add / Edit library dialogs: browses the server's disk
// through GET /api/libraries/folders. With no folder open it lists the places
// (the path map's targets, [media] roots, the libraries' parent folders, …);
// a folder shows breadcrumbs, Up, and its subfolders. Paths are the database's
// form (what the library stores), always shown left to right. A place on a network share
// that is not connected says so and offers to connect it (NetworkShare.tsx); the picker
// watches the places until it is back, then opens it.
import { useEffect, useState } from "react";
import { Button } from "@ds/components/Button/Button";
import {
  libraryAdminApi,
  problemMessage,
  type FolderEntry,
  type FolderListing,
  type Places,
} from "../../../lib/libraryAdminApi";
import { ApiError } from "../../../lib/api";
import { useI18n } from "../../../lib/i18n";
import { AutoRemountSwitch } from "../../../components/AutoRemountSwitch";
import { AddNetworkFolder, DisconnectedPlace, isConnecting } from "./NetworkShare";

/** how often the places are read again while a share is being connected */
const WATCH_MS = 2000;
/** how long a share is waited for: the API's RemountStale */
const WATCH_FOR_MS = 5 * 60_000;

/** The breadcrumbs of a path: "/a/b" → [/, /a, /a/b]; another form is one crumb. */
export function crumbs(path: string): FolderEntry[] {
  if (!path.startsWith("/")) return [{ name: path, path }];
  const parts = path.split("/").filter(Boolean);
  const out: FolderEntry[] = [{ name: "/", path: "/" }];
  let acc = "";
  for (const p of parts) {
    acc += `/${p}`;
    out.push({ name: p, path: acc });
  }
  return out;
}

/** The folder is on a network share that is not connected. */
const shareGone = (e: unknown) =>
  e instanceof ApiError &&
  e.status === 409 &&
  (e.problem as { reason?: unknown }).reason === "share_disconnected";

export function FolderPicker({
  start,
  onPick,
  onCancel,
}: {
  /** the folder to open first (empty: the places) */
  start?: string;
  onPick: (path: string) => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [places, setPlaces] = useState<Places | null>(null);
  /** the share asked for here (its folder on the server): opened once it is back */
  const [awaited, setAwaited] = useState<{ local: string; until: number } | null>(null);
  const [listing, setListing] = useState<FolderListing | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  /** Opens a folder (null: the places); false when it could not be opened. */
  async function open(path: string | null, keepError = false): Promise<boolean> {
    setBusy(true);
    if (!keepError) setError(null);
    setAwaited(null);
    try {
      if (path === null) {
        setPlaces(await libraryAdminApi.places());
        setListing(null);
      } else {
        setListing(await libraryAdminApi.folder(path));
      }
      return true;
    } catch (e) {
      setError(
        e instanceof ApiError && e.status === 404
          ? t("libraryAdmin.picker.notFound")
          : shareGone(e)
            ? t("libraryAdmin.picker.share.opened")
            : problemMessage(e, t("common.error"))
      );
      // its share dropped: the places say which one, and connect it again
      // (the first folder's failure is the effect's to handle)
      if (shareGone(e) && (listing || places)) void open(null, true);
      return false;
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    // the folder the row holds, else (or when it cannot be opened) the places
    const first = start?.trim() ? start.trim() : null;
    void open(first).then((ok) => {
      if (!ok && first !== null) void open(null, true);
    });
  }, []);

  const watching = !listing && (awaited !== null || !!places?.places.some(isConnecting));
  useEffect(() => {
    if (!watching) return;
    let stopped = false;
    const timer = setTimeout(() => {
      libraryAdminApi
        .places()
        .catch(() => null) // the next look may answer
        .then((got) => {
          if (stopped) return;
          const p = awaited && got?.places.find((x) => x.local_path === awaited.local);
          if (p && p.share?.state !== "disconnected" && p.share?.state !== "not_answering") {
            void open(p.path);
            return;
          }
          const over =
            awaited && (p?.share?.request?.state === "failed" || Date.now() > awaited.until);
          if (over) setAwaited(null);
          // a new object either way: the effect runs again and looks once more
          setPlaces((was) => got ?? (was && { ...was }));
        });
    }, WATCH_MS);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [watching, places, awaited]);

  /** Reads the places now, and opens `local` once its share is connected. */
  async function watch(local: string | null) {
    setAwaited(local === null ? null : { local, until: Date.now() + WATCH_FOR_MS });
    try {
      setPlaces(await libraryAdminApi.places());
    } catch (e) {
      setError(problemMessage(e, t("common.error")));
    }
  }

  const down = (places?.places ?? []).filter(
    (p) => p.share?.state === "disconnected" || p.share?.state === "not_answering"
  );
  const entries: FolderEntry[] = listing
    ? listing.entries
    : (places?.places ?? []).filter((p) => !down.includes(p));
  return (
    <div
      className="mkt-libadmin__picker"
      role="group"
      aria-label={t("libraryAdmin.picker.title")}
      aria-busy={busy}
    >
      <div className="mkt-libadmin__picker-bar">
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => void open(null)}
          disabled={busy}
        >
          {t("libraryAdmin.picker.places")}
        </Button>
        {listing && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => void open(listing.parent ? listing.parent : null)}
            disabled={busy}
          >
            {t("libraryAdmin.picker.up")}
          </Button>
        )}
      </div>
      {listing && (
        <nav aria-label={t("libraryAdmin.picker.breadcrumbs")}>
          <ol className="mkt-libadmin__crumbs" dir="ltr">
            {crumbs(listing.path).map((c, i, all) => (
              <li key={c.path}>
                {i === all.length - 1 ? (
                  <span aria-current="location">{c.name}</span>
                ) : (
                  <button
                    type="button"
                    className="mkt-libadmin__crumb"
                    onClick={() => void open(c.path)}
                  >
                    {c.name}
                  </button>
                )}
              </li>
            ))}
          </ol>
        </nav>
      )}
      {listing?.local_path && listing.local_path !== listing.path && (
        <p className="mkt-muted mkt-libadmin__small">
          {t("libraryAdmin.folder.localPath")}{" "}
          <bdi dir="ltr" className="mkt-libadmin__path">
            {listing.local_path}
          </bdi>
        </p>
      )}
      {error && (
        <p className="mkt-error" role="alert">
          {error}
        </p>
      )}
      {!listing && places === null && busy ? (
        <p className="mkt-loading">{t("common.loading")}</p>
      ) : entries.length === 0 && (listing || down.length === 0) ? (
        <p className="mkt-muted">
          {listing ? t("libraryAdmin.picker.noSubfolders") : t("libraryAdmin.picker.noPlaces")}
        </p>
      ) : entries.length === 0 ? null : (
        <ul className="mkt-libadmin__entries" aria-label={t("libraryAdmin.picker.folders")}>
          {entries.map((e) => (
            <li key={e.path}>
              <button
                type="button"
                className="mkt-libadmin__entry"
                onClick={() => void open(e.path)}
                disabled={busy}
                title={e.path}
              >
                <span aria-hidden="true">▸ </span>
                {listing ? (
                  <bdi dir="ltr">{e.name}</bdi>
                ) : (
                  <>
                    <bdi>{e.name}</bdi>{" "}
                    <bdi dir="ltr" className="mkt-muted mkt-libadmin__path">
                      {e.path}
                    </bdi>
                  </>
                )}
              </button>
            </li>
          ))}
        </ul>
      )}
      {!listing && down.length > 0 && (
        <ul
          className="mkt-libadmin__shares"
          aria-label={t("libraryAdmin.picker.share.disconnectedList")}
        >
          {down.map((p) => (
            <DisconnectedPlace
              key={p.local_path}
              place={p}
              onAsked={() => void watch(p.local_path)}
              onForgotten={() => void watch(null)}
            />
          ))}
        </ul>
      )}
      {!listing && places?.network && (
        <div className="mkt-libadmin__network">
          <AddNetworkFolder
            available={places.network.available}
            code={places.network.code}
            onAdded={(local) => void watch(local)}
          />
          <AutoRemountSwitch on={places.network.auto} />
        </div>
      )}
      {listing?.truncated && <p className="mkt-muted">{t("libraryAdmin.picker.truncated")}</p>}
      <div className="mkt-libadmin__picker-actions">
        <Button type="button" size="sm" variant="ghost" onClick={onCancel}>
          {t("common.cancel")}
        </Button>
        <Button
          type="button"
          size="sm"
          onClick={() => listing && onPick(listing.path)}
          disabled={!listing}
        >
          {t("libraryAdmin.picker.use")}
        </Button>
      </div>
    </div>
  );
}
