// Epic 62 story 62.05 §6: a plugin's data page, at /settings/plugins/<id>/data (admins). It
// works for a plugin that is on, off or removed: the categories come from the manifest the
// release carries, not from the plugin's code.
//
// One card per category the plugin declares (its name, what it is, the rows and size of
// each table, examples, groups) and the built-in Action records. Every number here is an
// estimate and says "about": the page never counts a large table. Deleting is a separate
// choice the admin makes: nothing is ticked at first; Count exactly asks the queue for the
// exact rows (Counting…, or Waiting behind another deletion), and only the confirm dialog,
// with the exact rows per table, the size and what deleting does, deletes. An item over
// 10,000 rows asks for its name to be typed. Below the cards are the deletions running or
// waiting, with Cancel, and the history.
//
// A plugin's own text (its category names, sentences, examples) is data: shown as text,
// isolated for bidi.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Badge } from "@ds/components/Badge/Badge";
import { Button } from "@ds/components/Button/Button";
import { Checkbox } from "@ds/components/Choice/Checkbox";
import { Input } from "@ds/components/Input/Input";
import { Modal } from "@ds/components/Modal/Modal";
import { bidiIsolate, useI18n } from "../../lib/i18n";
import { pluralKey } from "../../lib/plural";
import {
  LIVE,
  itemKey,
  pluginDataApi,
  total,
  type DataCategory,
  type Deletion,
  type DeletionItem,
  type PluginData as Inventory,
} from "../../lib/pluginDataApi";
import { refusalWords } from "./pluginWords";
import "./plugins.css";

/** Items over this many rows ask for their name to be typed before they are deleted. */
export const TYPE_NAME_OVER = 10_000;
/** The built-in category of the plugin's action records (audit_log rows). */
export const ACTION_RECORDS = "action_records";

const POLL_MS = 1500;

export function PluginData({ pollMs = POLL_MS }: { pollMs?: number }) {
  const { id = "" } = useParams();
  const { t, n, locale, formatDate } = useI18n();
  const [inv, setInv] = useState<Inventory | null>(null);
  const [deletions, setDeletions] = useState<Deletion[]>([]);
  const [error, setError] = useState("");
  const [picked, setPicked] = useState<Set<string>>(new Set());
  // the preview this page asked for, while it counts, and the one to confirm
  const [preview, setPreview] = useState<Deletion | null>(null);
  const [confirming, setConfirming] = useState<Deletion | null>(null);
  const [typed, setTyped] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const count = useCallback(
    (base: string, c: number) => t(pluralKey(locale, base, c), { count: n(c) }),
    [t, n, locale]
  );
  const rowsAbout = (c: number | null | undefined) =>
    c === null || c === undefined
      ? t("pluginData.rows.unknown")
      : count("pluginData.rowsAbout", Math.max(0, Math.round(c)));
  const size = (b: number | null | undefined) => {
    if (b === null || b === undefined) return "";
    const mb = b / (1024 * 1024);
    const [v, unit] =
      mb >= 1024 ? [mb / 1024, "gigabyte"] : mb >= 1 ? [mb, "megabyte"] : [b / 1024, "kilobyte"];
    return t("pluginData.sizeAbout", {
      size: n(v, { style: "unit", unit, unitDisplay: "short", maximumFractionDigits: 1 }),
    });
  };

  const loadInventory = useCallback(async () => {
    try {
      const got = await pluginDataApi.inventory(id, locale);
      if (!alive.current) return;
      setInv(got);
      setError("");
    } catch (e) {
      if (alive.current) setError(refusalWords(t, e, locale));
    }
  }, [id, locale, t]);
  const loadDeletions = useCallback(async () => {
    try {
      const got = await pluginDataApi.list(id);
      if (alive.current) setDeletions(got.deletions ?? []);
    } catch (e) {
      if (alive.current) setError(refusalWords(t, e, locale));
    }
  }, [id, locale, t]);
  useEffect(() => {
    void loadInventory();
    void loadDeletions();
  }, [loadInventory, loadDeletions]);

  // the deletions running or waiting are polled until they end; then the estimates are read
  // again (the rows they deleted are gone)
  const live = deletions.some((d) => LIVE.includes(d.state));
  useEffect(() => {
    if (!live) return;
    const timer = setTimeout(() => {
      void loadDeletions();
    }, pollMs * 2);
    return () => clearTimeout(timer);
  }, [live, deletions, loadDeletions, pollMs]);
  const wasLive = useRef(false);
  useEffect(() => {
    if (wasLive.current && !live) void loadInventory();
    wasLive.current = live;
  }, [live, loadInventory]);

  // the preview this page started: polled until it is counted
  useEffect(() => {
    if (!preview || preview.state !== "counting") return;
    const timer = setTimeout(() => {
      void pluginDataApi.get(id, preview.id).then(
        (d) => {
          if (!alive.current) return;
          setPreview(d);
          if (d.state === "previewed" && d.token) {
            setTyped({});
            setConfirming(d);
          }
          if (d.state !== "counting") void loadDeletions();
        },
        (e) => alive.current && setError(refusalWords(t, e, locale))
      );
    }, pollMs);
    return () => clearTimeout(timer);
  }, [preview, id, pollMs, loadDeletions, t, locale]);

  const categories = useMemo(() => inv?.categories ?? [], [inv]);
  const byId = useMemo(() => new Map(categories.map((c) => [c.id, c])), [categories]);

  /** The words an item is called by: its group's label, else its category's. */
  const itemName = useCallback(
    (it: DeletionItem): string => {
      if (it.category === ACTION_RECORDS) return t("pluginData.builtin.action_records.title");
      const c = byId.get(it.category);
      if (!c) return it.category;
      if (it.group) {
        const g = c.groups?.find((x) => x.group === it.group);
        return g ? g.label : it.group;
      }
      return c.label;
    },
    [byId, t]
  );

  const start = async (items: DeletionItem[]) => {
    if (items.length === 0) return;
    setBusy(true);
    try {
      const { deletion_id } = await pluginDataApi.preview(id, items);
      const now = new Date().toISOString();
      setPreview({
        id: deletion_id,
        plugin: id,
        state: "counting",
        items,
        counted: null,
        deleted: null,
        cursor: null,
        requested_by: "",
        requested_at: now,
        previewed_at: null,
        confirmed_at: null,
        finished_at: null,
        error: null,
        waiting: false,
      });
      setError("");
      await loadDeletions();
    } catch (e) {
      setError(refusalWords(t, e, locale));
    } finally {
      setBusy(false);
    }
  };

  const pickedItems = (): DeletionItem[] => {
    const out: DeletionItem[] = [];
    for (const k of picked) {
      const i = k.indexOf(":");
      out.push(
        i < 0 ? { category: k, group: null } : { category: k.slice(0, i), group: k.slice(i + 1) }
      );
    }
    return out;
  };

  const toggle = (key: string, on: boolean, category?: DataCategory) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (on) next.add(key);
      else next.delete(key);
      // a whole category takes in its groups
      if (category && on)
        for (const g of category.groups ?? []) next.delete(`${category.id}:${g.group}`);
      return next;
    });
  };

  const needsName = (d: Deletion, it: DeletionItem) =>
    Object.values(d.counted?.[itemKey(it)] ?? {}).reduce((s, v) => s + v, 0) > TYPE_NAME_OVER;
  const namesTyped =
    !!confirming &&
    confirming.items.every(
      (it) => !needsName(confirming, it) || (typed[itemKey(it)] ?? "").trim() === itemName(it)
    );

  const confirm = async () => {
    if (!confirming?.token) return;
    setBusy(true);
    try {
      await pluginDataApi.confirm(id, confirming.id, confirming.token);
      setConfirming(null);
      setPreview(null);
      setPicked(new Set());
      setError("");
    } catch (e) {
      setError(refusalWords(t, e, locale));
      setConfirming(null);
      setPreview(null);
    } finally {
      setBusy(false);
      await loadDeletions();
    }
  };

  const cancel = async (d: Deletion) => {
    try {
      await pluginDataApi.cancel(id, d.id);
      if (preview?.id === d.id) setPreview(null);
      setError("");
    } catch (e) {
      setError(refusalWords(t, e, locale));
    }
    await loadDeletions();
  };

  const back = (
    <Link to={`/settings/plugins/${encodeURIComponent(id)}`} className="mkt-plugins__back">
      {t("pluginData.back")}
    </Link>
  );
  if (!inv) {
    return (
      <div className="mkt-settings__panel mkt-plugins">
        {back}
        {error ? <p role="alert">{error}</p> : <p>{t("pluginData.loading")}</p>}
      </div>
    );
  }
  const name = inv.label || inv.plugin;
  const running = deletions.filter((d) => LIVE.includes(d.state));
  const history = deletions.filter((d) => !LIVE.includes(d.state) && d.state !== "previewed");
  const counting = preview && preview.state === "counting";
  const itemsOf = (d: Deletion) =>
    d.items.map((it) => bidiIsolate(itemName(it))).join(t("pluginData.listSep"));

  return (
    <div className="mkt-settings__panel mkt-plugins mkt-plugins__page mkt-pdata">
      {back}
      <h2>{t("pluginData.title", { name: bidiIsolate(name) })}</h2>
      <p className="mkt-plugins__hint">{t("pluginData.intro")}</p>
      {inv.state !== "enabled" && (
        <p data-testid="plugin-data-state">{t(`pluginData.state.${inv.state}`)}</p>
      )}
      {error && <p role="alert">{error}</p>}

      {categories.length === 0 && (inv.builtin ?? []).length === 0 && <p>{t("pluginData.none")}</p>}

      {categories.map((c) => (
        <section
          key={c.id}
          aria-labelledby={`pd-${c.id}`}
          className="mkt-pdata__card"
          data-testid={`data-category-${c.id}`}
        >
          <h3 id={`pd-${c.id}`}>{bidiIsolate(c.label)}</h3>
          <p>{bidiIsolate(c.what)}</p>
          <p data-testid="category-about">
            {rowsAbout(c.rows_about)}
            {c.bytes_about !== null && c.bytes_about !== undefined && (
              <>
                {t("pluginData.sep")}
                {size(c.bytes_about)}
              </>
            )}
          </p>
          <table className="mkt-plugins__table">
            <thead>
              <tr>
                <th scope="col">{t("pluginData.col.table")}</th>
                <th scope="col">{t("pluginData.col.rows")}</th>
                <th scope="col">{t("pluginData.col.size")}</th>
              </tr>
            </thead>
            <tbody>
              {c.tables.map((tb) => (
                <tr key={tb.table}>
                  <td>
                    <code dir="ltr">{tb.table}</code>
                  </td>
                  <td>{rowsAbout(tb.rows_about)}</td>
                  <td>{size(tb.bytes_about)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {(c.examples ?? []).length > 0 && (
            <>
              <h4>{t("pluginData.examples")}</h4>
              <ul className="mkt-pdata__examples">
                {(c.examples ?? []).map((ex, i) => (
                  <li key={i}>
                    <strong>{bidiIsolate(ex.title)}</strong>
                    {ex.detail && <> {bidiIsolate(ex.detail)}</>}
                    {ex.at && <> · {formatDate(ex.at)}</>}
                  </li>
                ))}
              </ul>
            </>
          )}
          {!c.examples_complete && (
            <p className="mkt-plugins__hint" data-testid="examples-incomplete">
              {t("pluginData.examplesIncomplete")}
            </p>
          )}
          <Checkbox
            label={t("pluginData.pickAll", { name: bidiIsolate(c.label) })}
            checked={picked.has(c.id)}
            onChange={(e) => toggle(c.id, e.target.checked, c)}
          />
          {(c.groups ?? []).length > 0 && (
            <fieldset className="mkt-pdata__groups">
              <legend>{t("pluginData.groups")}</legend>
              {(c.groups ?? []).map((g) => (
                <Checkbox
                  key={g.group}
                  label={bidiIsolate(g.label)}
                  disabled={picked.has(c.id)}
                  checked={picked.has(c.id) || picked.has(`${c.id}:${g.group}`)}
                  onChange={(e) => toggle(`${c.id}:${g.group}`, e.target.checked)}
                />
              ))}
            </fieldset>
          )}
        </section>
      ))}

      {(inv.builtin ?? []).map((b) => (
        <section
          key={b.id}
          aria-labelledby={`pd-${b.id}`}
          className="mkt-pdata__card"
          data-testid={`data-builtin-${b.id}`}
        >
          <h3 id={`pd-${b.id}`}>{t(`pluginData.builtin.${b.id}.title`)}</h3>
          <p>{t(`pluginData.builtin.${b.id}.what`)}</p>
          <p>
            {count("pluginData.rows", b.rows)}
            {b.oldest && b.newest && (
              <>
                {t("pluginData.sep")}
                {t("pluginData.range", {
                  oldest: formatDate(b.oldest),
                  newest: formatDate(b.newest),
                })}
              </>
            )}
          </p>
          <Checkbox
            label={t("pluginData.pickAll", { name: t(`pluginData.builtin.${b.id}.title`) })}
            checked={picked.has(b.id)}
            disabled={b.rows === 0}
            onChange={(e) => toggle(b.id, e.target.checked)}
          />
        </section>
      ))}

      <div className="mkt-plugins__actions">
        <Button
          disabled={picked.size === 0 || busy || !!counting}
          onClick={() => void start(pickedItems())}
        >
          {t("pluginData.countExactly")}
        </Button>
        {counting && (
          <span role="status" data-testid="preview-status">
            {preview.waiting ? t("pluginData.waiting") : t("pluginData.counting")}
          </span>
        )}
        {preview && preview.state === "previewed" && !preview.token && !confirming && (
          <span role="status">{t("pluginData.tokenGone")}</span>
        )}
        {preview && preview.state === "previewed" && preview.token && !confirming && (
          <Button variant="secondary" onClick={() => setConfirming(preview)}>
            {t("pluginData.review")}
          </Button>
        )}
      </div>

      <section aria-labelledby="pd-running" id="running">
        <h3 id="pd-running">{t("pluginData.running")}</h3>
        {running.length === 0 ? (
          <p>{t("pluginData.runningNone")}</p>
        ) : (
          <ul className="mkt-pdata__rows">
            {running.map((d) => (
              <li key={d.id} data-testid={`deletion-${d.id}`}>
                <span>{itemsOf(d)}</span>{" "}
                <Badge tone={d.state === "running" ? "accent" : "neutral"}>
                  {d.waiting ? t("pluginData.waiting") : t(`pluginData.dstate.${d.state}`)}
                </Badge>{" "}
                {d.state === "running" && (
                  <span>
                    {t("pluginData.progress", {
                      done: n(total(d.deleted)),
                      total: n(total(d.counted)),
                    })}
                  </span>
                )}{" "}
                <Button variant="secondary" size="sm" onClick={() => void cancel(d)}>
                  {t("pluginData.cancel")}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="pd-history" id="history">
        <h3 id="pd-history">{t("pluginData.history")}</h3>
        {history.length === 0 ? (
          <p>{t("pluginData.historyNone")}</p>
        ) : (
          <ul className="mkt-pdata__rows">
            {history.map((d) => (
              <li key={d.id} data-testid={`deletion-${d.id}`}>
                <span>{itemsOf(d)}</span>{" "}
                <Badge
                  tone={d.state === "done" ? "success" : d.state === "failed" ? "error" : "neutral"}
                >
                  {t(`pluginData.dstate.${d.state}`)}
                </Badge>{" "}
                <span>{count("pluginData.deletedRows", total(d.deleted))}</span>
                {(d.finished_at || d.requested_at) && (
                  <> · {formatDate(d.finished_at || d.requested_at)}</>
                )}
                {d.state === "failed" && (
                  <p>
                    {d.error === "plugin_role_unusable"
                      ? t("pluginData.error.plugin_role_unusable")
                      : t("pluginData.error.other")}{" "}
                    <Button
                      variant="secondary"
                      size="sm"
                      disabled={busy || !!counting}
                      onClick={() => void start(d.items)}
                    >
                      {t("pluginData.tryAgain")}
                    </Button>
                  </p>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      <Modal
        open={!!confirming}
        onClose={() => setConfirming(null)}
        title={t("pluginData.confirm.title")}
        footer={
          <>
            <Button variant="secondary" onClick={() => setConfirming(null)}>
              {t("pluginData.confirm.keep")}
            </Button>
            <Button
              variant="destructive"
              disabled={!namesTyped || busy}
              onClick={() => void confirm()}
              data-testid="confirm-delete"
            >
              {t("pluginData.confirm.delete")}
            </Button>
          </>
        }
      >
        {confirming && (
          <div data-testid="confirm-dialog">
            <p>{t("pluginData.confirm.intro")}</p>
            {confirming.items.map((it) => {
              const k = itemKey(it);
              const rows = confirming.counted?.[k] ?? {};
              const cat = byId.get(it.category);
              return (
                <div key={k} className="mkt-pdata__confirm-item">
                  <h4>{bidiIsolate(itemName(it))}</h4>
                  <ul>
                    {Object.entries(rows).map(([table, c]) => (
                      <li key={table}>
                        <code dir="ltr">{table}</code>: {count("pluginData.rows", c)}
                      </li>
                    ))}
                  </ul>
                  {cat && !it.group && cat.bytes_about !== null && <p>{size(cat.bytes_about)}</p>}
                  {it.category === ACTION_RECORDS ? (
                    <p>{t("pluginData.builtin.action_records.on_delete")}</p>
                  ) : (
                    cat && <p>{bidiIsolate(cat.on_delete)}</p>
                  )}
                  {needsName(confirming, it) && (
                    <Input
                      label={t("pluginData.confirm.typeName", { name: bidiIsolate(itemName(it)) })}
                      value={typed[k] ?? ""}
                      autoComplete="off"
                      onChange={(e) => setTyped((p) => ({ ...p, [k]: e.target.value }))}
                    />
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Modal>
    </div>
  );
}
