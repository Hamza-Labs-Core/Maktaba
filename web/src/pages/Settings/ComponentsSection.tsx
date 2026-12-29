// Epic 51 (story 51.10): Settings → Components (admins). Every part of the home in its
// catalog group, with its phase and why in words, an On/Off switch (want enabled or
// installed), one Stop button that holds it until an admin starts it again, a Restart
// button for the parts that run (process and loop kinds), the ⋯ drawer, and a Machines link
// when a machine of the home differs. A part the home's plan does not include (story 51.19)
// shows its switch locked with "Needs a plan"; one that waits for the plan links to
// Settings → Subscription. The head makes and imports offline files (51.16, ComponentOffline),
// and the drawer's Reset settings asks first (51.13, ComponentResetSettings).
//
// Every change asks POST /api/components/preview first. A change that touches only its own
// row and parks nothing applies at once with a 5 s undo toast; anything else waits in the
// confirm dialog (ComponentConfirm). Writes send the generation the page read; a 409
// stale_generation reloads the list and says someone else changed it.
//
// Live: the list is read every POLL_MS while the tab is visible, at once after a write, and
// at once when /ws/home says the capabilities changed (story 51.09: a component changed);
// the poll stays as the fallback.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { Badge } from "@ds/components/Badge/Badge";
import { Button } from "@ds/components/Button/Button";
import { ErrorState } from "@ds/components/ErrorState/ErrorState";
import { IconButton } from "@ds/components/IconButton/IconButton";
import { Toggle } from "@ds/components/Choice/Toggle";
import { useToast } from "@ds/components/Toast/Toast";
import { useAuth } from "../../lib/auth";
import { subscribe as subscribeServer } from "../../lib/ws";
import {
  componentsApi,
  refusalOf,
  type ComponentView,
  type ListView,
  type Preview,
} from "../../lib/componentsApi";
import { LANGUAGE_PACKS_PATH } from "../../lib/capabilities";
import { errorText } from "../../lib/errorText";
import { useI18n } from "../../lib/i18n";
import { HelpLink } from "../../help/HelpLink";
import { LinesPlaceholder } from "../../components/Placeholders";
import { useBytes } from "../../components/queue/offline";
import { ComponentConfirm, isSimple, type Action, type Plan } from "./ComponentConfirm";
import { ComponentDrawer } from "./ComponentDrawer";
import { BundleDialog } from "./BundleDialog";
import { ComponentPluginLink, ComponentSettingsLink } from "./ComponentSettingsLink";
import { ComponentResetSettings } from "./ComponentResetSettings";
import { OfflineDownload, OfflineImport } from "./ComponentOffline";
import {
  BUSY_PHASES,
  LOCKED_PHASES,
  groupRows,
  joinNames,
  machinesApart,
  phaseTone,
  descText,
  detailText,
  phaseWord,
  reasonText,
  titleFinder,
} from "./componentWords";
import { useFlag } from "../../lib/flags";
import "./components.css";
import { PanelTitle } from "./PanelTitle";

/** How often the open page reads the list. */
export const POLL_MS = 5_000;
/** How long the undo toast of a change that applied at once stays. */
export const UNDO_MS = 5_000;
/** More model.llm.* rows than this fold under one line. */
const FOLD_AFTER = 3;

export function ComponentsSection({ pollMs = POLL_MS }: { pollMs?: number } = {}) {
  const { user } = useAuth();
  const { t } = useI18n();
  if (!user?.is_admin) {
    return (
      <ErrorState
        kind="permission"
        title={t("common.forbidden.title")}
        description={t("common.forbidden.desc")}
      />
    );
  }
  return <ComponentsInner pollMs={pollMs} />;
}

/** The list, read now and every pollMs while the tab is visible; the last answer stays on error. */
function useComponentList(pollMs: number) {
  const [list, setList] = useState<ListView | null>(null);
  const [error, setError] = useState<unknown>(null);
  const alive = useRef(true);
  const last = useRef("");

  const reload = useCallback(async () => {
    try {
      const v = await componentsApi.list();
      if (!alive.current) return;
      const key = JSON.stringify(v);
      if (key !== last.current) {
        last.current = key;
        setList(v);
      }
      setError(null);
    } catch (e) {
      if (alive.current) setError(e);
    }
  }, []);

  useEffect(() => {
    alive.current = true;
    let timer: number | null = null;
    const start = () => {
      if (timer === null) timer = window.setInterval(() => void reload(), pollMs);
    };
    const stop = () => {
      if (timer !== null) window.clearInterval(timer);
      timer = null;
    };
    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        void reload();
        start();
      } else {
        stop();
      }
    };
    void reload();
    if (document.visibilityState === "visible") start();
    document.addEventListener("visibilitychange", onVisibility);
    const off = subscribeServer("home", (ev) => {
      if (ev.type === "capabilities_changed") void reload();
    });
    return () => {
      alive.current = false;
      stop();
      off();
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [reload, pollMs]);

  return { list, error, reload };
}

function ComponentsInner({ pollMs }: { pollMs: number }) {
  const { t, locale } = useI18n();
  const toast = useToast();
  const { list, error, reload } = useComponentList(pollMs);
  const [plan, setPlan] = useState<Plan | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [drawerId, setDrawerId] = useState<string | null>(null);
  const [flash, setFlash] = useState<string | null>(null);
  const [bundleOpen, setBundleOpen] = useState(false);
  const [offlineOpen, setOfflineOpen] = useState(false);
  const [resetId, setResetId] = useState<string | null>(null);

  const views = useMemo(() => list?.components ?? [], [list]);
  const titleOf = useMemo(() => titleFinder(t, views, locale), [t, views, locale]);
  // broadcasting's components only while the licence carries the broadcast flag (off by
  // default, 2026-11-24): no locked row for a feature that isn't offered
  const broadcastOn = useFlag("broadcast");
  const groups = useMemo(
    () => groupRows(views.filter((v) => broadcastOn || v.licence !== "broadcast")),
    [views, broadcastOn]
  );
  const offline = error !== null && list !== null;
  const byId = useMemo(() => new Map(views.map((v) => [v.id, v])), [views]);

  const fail = useCallback(
    async (e: unknown, id: string) => {
      const r = refusalOf(e);
      if (r?.code === "stale_generation") {
        await reload();
        setFlash(id);
        toast.show({ tone: "warn", message: t("components.stale") });
        return;
      }
      if (r && r.code !== "stale_generation") {
        const blockers = r.required_by ?? r.conflicts ?? [];
        const key = `components.refused.${r.code}`;
        const text = t(key, {
          name: titleOf(r.id ?? id),
          components: joinNames(locale, blockers.map(titleOf)),
        });
        toast.show({ tone: "error", message: text === key ? errorText(e, t) : text });
        void reload();
        return;
      }
      toast.show({ tone: "error", message: errorText(e, t) });
    },
    [reload, t, titleOf, toast, locale]
  );

  /** Writes the change; answers the generation after it, for an undo. */
  const write = useCallback(async (v: ComponentView, action: Action, withConflicts: boolean) => {
    switch (action) {
      case "on":
        return componentsApi.setWant(v.id, "enabled", v.generation, withConflicts);
      case "off":
        return componentsApi.setWant(v.id, "installed", v.generation);
      case "remove":
        return componentsApi.setWant(v.id, "absent", v.generation);
      case "install":
      case "retry":
        return componentsApi.install(v.id);
      case "stop":
        return componentsApi.stop(v.id);
      case "start":
        return componentsApi.start(v.id);
    }
  }, []);

  const undoOf = useCallback((before: ComponentView, action: Action, generation: number) => {
    switch (action) {
      case "on":
      case "off":
        return () => componentsApi.setWant(before.id, before.want, generation);
      case "stop":
        return () => componentsApi.start(before.id);
      case "start":
        return () => componentsApi.stop(before.id);
      default:
        return null;
    }
  }, []);

  const commit = useCallback(
    async (v: ComponentView, action: Action, withConflicts: boolean, offerUndo: boolean) => {
      setBusy(v.id);
      try {
        const after = await write(v, action, withConflicts);
        setPlan(null);
        await reload();
        const undo = offerUndo ? undoOf(v, action, after.generation) : null;
        const name = titleOf(v.id);
        const id = toast.show({
          tone: "success",
          durationMs: UNDO_MS,
          message: (
            <span className="mkt-comp-toast">
              {t(`components.done.${action}`, { name })}
              {undo && (
                <Button
                  variant="link"
                  onClick={() => {
                    toast.dismiss(id);
                    undo()
                      .then(() => reload())
                      .catch((e: unknown) => fail(e, v.id));
                  }}
                >
                  {t("components.undo")}
                </Button>
              )}
            </span>
          ),
        });
      } catch (e) {
        setPlan(null);
        await fail(e, v.id);
      } finally {
        setBusy(null);
      }
    },
    [write, reload, undoOf, titleOf, toast, t, fail]
  );

  const act = useCallback(
    async (v: ComponentView, action: Action) => {
      if (busy) return;
      setFlash(null);
      // an asset the home wants but has not got (or whose install failed): the install
      // route asks for it again and nothing else changes, so there is nothing to preview
      if (action === "retry" || (action === "install" && v.want !== "absent")) {
        await commit(v, action, false, false);
        return;
      }
      setBusy(v.id);
      let preview: Preview;
      try {
        preview = await componentsApi.preview({
          changes: [
            action === "stop" || action === "start"
              ? { id: v.id, hold: action === "stop", generation: v.generation }
              : {
                  id: v.id,
                  want:
                    action === "on"
                      ? "enabled"
                      : action === "off"
                        ? "installed"
                        : action === "remove"
                          ? "absent"
                          : "installed",
                  generation: v.generation,
                },
          ],
          with_conflicts: action === "on",
        });
      } catch (e) {
        setBusy(null);
        await fail(e, v.id);
        return;
      }
      setBusy(null);
      const stale = preview.refused.find((r) => r.code === "stale_generation");
      if (stale) {
        await reload();
        setFlash(v.id);
        toast.show({ tone: "warn", message: t("components.stale") });
        return;
      }
      // removing deletes files: it always asks, and has no undo
      if (action !== "remove" && isSimple(preview, v.id)) {
        await commit(v, action, false, true);
        return;
      }
      setPlan({ action, view: v, preview });
    },
    [busy, commit, fail, reload, toast, t]
  );

  /** A restart changes no desired state: no preview, no generation, no undo. */
  const restart = useCallback(
    async (v: ComponentView) => {
      if (busy) return;
      setFlash(null);
      setBusy(v.id);
      try {
        const res = await componentsApi.restart(v.id);
        // only asked of another process (streaming, the pipeline): not confirmed here
        const askedOnly = !!res && res.restarted === 0 && (res.requested?.length ?? 0) > 0;
        toast.show({
          tone: "success",
          message: t(askedOnly ? "components.done.restartAsked" : "components.done.restart", {
            name: titleOf(v.id),
          }),
        });
        await reload();
      } catch (e) {
        await fail(e, v.id);
      } finally {
        setBusy(null);
      }
    },
    [busy, fail, reload, t, titleOf, toast]
  );

  const show = useCallback((id: string) => {
    setPlan(null);
    setDrawerId(null);
    document.getElementById(rowId(id))?.scrollIntoView?.({ block: "center" });
    setFlash(id);
  }, []);

  // /settings/components#<id> (a plugin's page links here): its row is shown once
  const loaded = !!list;
  useEffect(() => {
    if (!loaded) return;
    const id = decodeURIComponent(window.location.hash.slice(1));
    if (id && document.getElementById(rowId(id))) show(id);
  }, [loaded, show]);

  if (!list) {
    return (
      <div className="mkt-settings__panel mkt-comp">
        <Head />
        {error !== null ? (
          <div role="alert" className="mkt-comp__error">
            <p>{errorText(error, t)}</p>
            <Button variant="secondary" onClick={() => void reload()}>
              {t("common.retry")}
            </Button>
          </div>
        ) : (
          <LinesPlaceholder lines={8} />
        )}
      </div>
    );
  }

  return (
    <div className={`mkt-settings__panel mkt-comp${offline ? " is-offline" : ""}`}>
      <Head
        list={list}
        titleOf={titleOf}
        onChangeBundle={offline ? undefined : () => setBundleOpen(true)}
        onOffline={offline ? undefined : () => setOfflineOpen(true)}
        onImported={() => void reload()}
      />
      {/* the language packs, which word review checks with (moved here from
          /review/languages, Epic 62 story 62.11) */}
      <p className="mkt-comp__packs">
        <Link to={LANGUAGE_PACKS_PATH}>{t("wordReview.packs.title")}</Link>
      </p>
      {offlineOpen && (
        <OfflineDownload basedOn={list.bundle?.base ?? ""} onClose={() => setOfflineOpen(false)} />
      )}
      {bundleOpen && (
        <BundleDialog
          basedOn={list.bundle?.base ?? ""}
          titleOf={titleOf}
          onClose={() => setBundleOpen(false)}
          onApplied={(b) => {
            setBundleOpen(false);
            void reload();
            toast.show({
              tone: "success",
              message: t("components.bundle.done", { bundle: t(`components.bundle.${b}`) }),
            });
          }}
        />
      )}
      {offline && (
        <p role="alert" className="mkt-comp__offline">
          {errorText(error, t)}
        </p>
      )}
      {groups.map(([group, rows]) => (
        <Group
          key={group}
          group={group}
          rows={rows}
          titleOf={titleOf}
          disabled={offline || busy !== null}
          busy={busy}
          flash={flash}
          onAction={(v, a) => void act(v, a)}
          onRestart={(v) => void restart(v)}
          onMore={setDrawerId}
        />
      ))}
      <ComponentConfirm
        plan={plan}
        busy={busy !== null}
        titleOf={titleOf}
        onCancel={() => setPlan(null)}
        onConfirm={() => {
          if (plan) void commit(plan.view, plan.action, plan.preview.conflicts.length > 0, false);
        }}
        onShow={show}
      />
      <ComponentDrawer
        view={drawerId ? (byId.get(drawerId) ?? null) : null}
        revision={list.revision}
        titleOf={titleOf}
        disabled={offline || busy !== null}
        onClose={() => setDrawerId(null)}
        onAction={(v, a) => void act(v, a)}
        onResetSettings={(v) => {
          setDrawerId(null);
          setResetId(v.id);
        }}
      />
      {resetId && (
        <ComponentResetSettings
          id={resetId}
          name={titleOf(resetId)}
          onClose={() => setResetId(null)}
        />
      )}
    </div>
  );
}

function Head({
  list,
  titleOf,
  onChangeBundle,
  onOffline,
  onImported,
}: {
  list?: ListView;
  titleOf?: (id: string) => string;
  /** opens the Change bundle dialog (story 51.17) */
  onChangeBundle?: () => void;
  /** opens the Download for offline dialog (story 51.16) */
  onOffline?: () => void;
  /** after an offline file was imported */
  onImported?: () => void;
}) {
  const { t, locale } = useI18n();
  const b = list?.bundle;
  const parts: string[] = [];
  if (b?.base && titleOf) {
    parts.push(t("components.bundle.based", { bundle: t(`components.bundle.${b.base}`) }));
    if (b.plus.length)
      parts.push(
        t("components.bundle.plus", { components: joinNames(locale, b.plus.map(titleOf)) })
      );
    if (b.minus.length)
      parts.push(
        t("components.bundle.minus", { components: joinNames(locale, b.minus.map(titleOf)) })
      );
  }
  return (
    <header className="mkt-comp__head">
      <PanelTitle>{t("components.page.title")}</PanelTitle>
      {parts.length > 0 && (
        <p className="mkt-comp__bundle" data-testid="comp-bundle">
          {parts.join(t("components.bundle.sep"))}
        </p>
      )}
      {(onChangeBundle || onOffline) && (
        <div className="mkt-comp__tools">
          {onChangeBundle && (
            <Button variant="secondary" onClick={onChangeBundle} data-testid="comp-change-bundle">
              {t("components.bundle.change")}
            </Button>
          )}
          {onOffline && (
            <>
              <Button variant="secondary" onClick={onOffline}>
                {t("components.offline.download")}
              </Button>
              <OfflineImport titleOf={titleOf} onImported={onImported} />
            </>
          )}
        </div>
      )}
      <p className="mkt-comp__intro">
        {t("components.page.intro")} <HelpLink to={{ topic: "components" }} />
      </p>
    </header>
  );
}

function Group({
  group,
  rows,
  titleOf,
  disabled,
  busy,
  flash,
  onAction,
  onRestart,
  onMore,
}: {
  group: string;
  rows: ComponentView[];
  titleOf: (id: string) => string;
  disabled: boolean;
  busy: string | null;
  flash: string | null;
  onAction: (v: ComponentView, a: Action) => void;
  onRestart: (v: ComponentView) => void;
  onMore: (id: string) => void;
}) {
  const { t, n } = useI18n();
  const headingId = `mkt-comp-group-${group}`;
  const llm = rows.filter((r) => r.id.startsWith("model.llm."));
  const fold = llm.length > FOLD_AFTER;
  const shown = fold ? rows.filter((r) => !r.id.startsWith("model.llm.")) : rows;
  const row = (v: ComponentView) => (
    <Row
      key={v.id}
      v={v}
      titleOf={titleOf}
      disabled={disabled}
      busy={busy === v.id}
      flash={flash === v.id}
      onAction={onAction}
      onRestart={onRestart}
      onMore={onMore}
    />
  );
  const title = t(`components.group.${group}`);
  return (
    <section className="mkt-comp__group" aria-labelledby={headingId} data-group={group}>
      <h3 id={headingId}>{title === `components.group.${group}` ? group : title}</h3>
      <ul className="mkt-comp__rows">
        {shown.map(row)}
        {fold && (
          <li className="mkt-comp__fold">
            <details>
              <summary>{t("components.page.llmModels", { count: n(llm.length) })}</summary>
              <ul className="mkt-comp__rows">{llm.map(row)}</ul>
            </details>
          </li>
        )}
      </ul>
    </section>
  );
}

const rowId = (id: string) => `component-${id.replace(/[^a-z0-9_-]/gi, "-")}`;

/**
 * The params of the row's reason: the status's own, else those of this machine's install
 * when its failure is the reason the row shows (download_failed {name}, disk_space {need}).
 */
function reasonParams(v: ComponentView): Record<string, unknown> | undefined {
  if (v.reason_params) return v.reason_params;
  const p = v.progress;
  if (p?.reason && p.params && v.reason?.split(":", 1)[0] === p.reason) return p.params;
  return undefined;
}

/** Whether a kind ("process", "stages+process+loop", ...) has a part that runs and restarts. */
export function restartable(kind: string): boolean {
  return kind.split("+").some((k) => k === "process" || k === "loop");
}

function Row({
  v,
  titleOf,
  disabled,
  busy,
  flash,
  onAction,
  onRestart,
  onMore,
}: {
  v: ComponentView;
  titleOf: (id: string) => string;
  disabled: boolean;
  busy: boolean;
  flash: boolean;
  onAction: (v: ComponentView, a: Action) => void;
  onRestart: (v: ComponentView) => void;
  onMore: (id: string) => void;
}) {
  const { t, n, locale } = useI18n();
  const bytes = useBytes();
  const [lockSaid, setLockSaid] = useState(false);
  const name = titleOf(v.id);
  const asset = v.kind === "asset";
  const held = v.hold !== null;
  const locked = LOCKED_PHASES.has(v.phase);
  const off = disabled || locked || busy;
  const apart = machinesApart(v);
  const total = v.machines.length;
  // story 51.19: not in the home's plan. Off, its switch is locked; on, it waits for the plan
  // (the wish is kept) and links to Subscription.
  const unlicensed = !!v.licence && !v.licensed;
  const locks = unlicensed && v.want !== "enabled";
  const planWait =
    (unlicensed && v.want === "enabled") || !!v.reason?.startsWith("licence_missing");
  // the phase word says "Stopped until you turn it on" already; "an admin stopped it" adds nothing
  const why =
    v.reason === "held"
      ? ""
      : planWait
        ? t("components.licence.waiting")
        : v.reason
          ? reasonText(t, locale, v.reason, titleOf, reasonParams(v))
          : // a degraded component keeps Ready true: its reason comes apart (sandbox_partial)
            reasonText(
              t,
              locale,
              v.degraded_reason,
              titleOf,
              v.degraded_reason_params ?? undefined
            );
  const step = v.progress?.busy ? detailText(t, locale, v.progress, bytes) : "";
  const chip = [
    phaseWord(t, v.phase, v.kind),
    step,
    why,
    total > 1
      ? apart.length
        ? t("components.page.machinesOf", { count: n(total - apart.length), total: n(total) })
        : t("components.page.machines", { count: n(total) })
      : "",
    asset && v.install_size_mb > 0 && v.want !== "absent"
      ? bytes(v.install_size_mb * 1024 * 1024)
      : "",
  ].filter(Boolean);

  return (
    <li
      id={rowId(v.id)}
      className={`mkt-comp-row${flash ? " is-flash" : ""}`}
      data-component={v.id}
    >
      <div className="mkt-comp-row__name">
        <span className="mkt-comp-row__title">{name}</span>
        <span className="mkt-comp-row__desc">{descText(t, v, locale)}</span>
      </div>
      <div className="mkt-comp-row__state">
        <Badge tone={phaseTone(v.phase, v.kind)} data-testid="comp-chip">
          {BUSY_PHASES.has(v.phase) && <span className="mkt-comp-spin" aria-hidden="true" />}
          {chip.join(" · ")}
        </Badge>
        {planWait && (
          <Link className="mkt-comp-row__plan" to="/settings/subscription">
            {t("components.licence.openSubscription")}
          </Link>
        )}
        {apart.length > 0 && (
          <Link
            className="mkt-comp-row__machines"
            to={`/admin/machines#components-${apart[0]}`}
            aria-label={t("components.page.machinesLinkOf", { name })}
          >
            {t("components.page.machinesLink")}
          </Link>
        )}
      </div>
      <div className="mkt-comp-row__actions">
        {v.switchable && !asset && locks && (
          <span className="mkt-comp-row__locked">
            <span aria-hidden="true">🔒</span>
            <Toggle
              checked={false}
              disabled={off}
              aria-label={name}
              label={t("components.licence.locked")}
              onChange={() => setLockSaid(true)}
            />
          </span>
        )}
        {v.switchable && !asset && !locks && (
          <Toggle
            checked={v.want === "enabled"}
            disabled={off}
            aria-label={name}
            label={v.want === "enabled" ? t("components.page.on") : t("components.page.off")}
            onChange={() => onAction(v, v.want === "enabled" ? "off" : "on")}
          />
        )}
        {v.switchable && !asset && v.want === "enabled" && !held && (
          <Button
            size="sm"
            variant="secondary"
            disabled={off}
            title={t("components.page.stopUntil")}
            aria-label={t("components.page.stopOf", { name })}
            onClick={() => onAction(v, "stop")}
          >
            {t("components.page.stop")}
          </Button>
        )}
        {v.switchable && held && (
          <Button
            size="sm"
            variant="primary"
            disabled={off}
            aria-label={t("components.page.startOf", { name })}
            onClick={() => onAction(v, "start")}
          >
            {t("components.page.start")}
          </Button>
        )}
        {v.switchable && restartable(v.kind) && v.want === "enabled" && !held && !planWait && (
          <Button
            size="sm"
            variant="secondary"
            disabled={off}
            aria-label={t("components.page.restartOf", { name })}
            onClick={() => onRestart(v)}
          >
            {t("components.page.restart")}
          </Button>
        )}
        <ComponentSettingsLink view={v} name={name} />
        <ComponentPluginLink view={v} name={name} />
        <IconButton
          size="sm"
          variant="ghost"
          label={t("components.page.more", { name })}
          icon={<span aria-hidden="true">⋯</span>}
          onClick={() => onMore(v.id)}
        />
      </div>
      {lockSaid && (
        <p role="alert" className="mkt-comp-row__note" data-testid="comp-licence">
          {t("components.licence.refused")}{" "}
          <Link to="/settings/subscription">{t("components.licence.openSubscription")}</Link>
        </p>
      )}
    </li>
  );
}
