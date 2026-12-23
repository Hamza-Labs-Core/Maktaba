// The review guide on the admin pages: a pill for each reason or warning (its label, its meaning
// as a tooltip and a description, a link to its guide entry), the submission's "What to check"
// box (each reason with its guidance and its evidence), and the Review guide page itself.
import { type ReactNode, useEffect } from "react";
import { splitLinks } from "../../../checks/links";
import { CHECK_IDS, CHECKS, CODES, type CheckId, type Guidance, OUTCOMES, REASONS, type WhyItem, anchorFor, whyItems } from "./guide";
import { Ltr, SectionHead, useAdmin } from "./kit";
import type { Check, Detail } from "./Review";

const guideHref = (it: Pick<WhyItem, "kind" | "key">) => `/admin/guide#${anchorFor(it.kind, it.key)}`;

/** A reason or warning as a pill: its plain label, its meaning on hover and to a screen reader, its guide entry on a click. */
export function WhyPill({ item, idBase }: { item: WhyItem; idBase: string }) {
  const { lang, t, go } = useAdmin();
  const g = item.guide;
  const label = g ? g.label[lang] : item.key;
  const meaning = g ? g.meaning[lang] : t("guide.unknown");
  const id = `${idBase}-${anchorFor(item.kind, item.key)}`;
  const href = guideHref(item);
  return (
    <>
      <a
        className={item.kind === "code" ? "badge why-pill warn-pill" : "badge why-pill"}
        href={href}
        title={meaning}
        aria-describedby={id}
        onClick={(e) => {
          e.preventDefault();
          go(href);
        }}
      >
        {label}
      </a>
      <span className="visually-hidden" id={id}>
        {meaning} {t("guide.learn_more_about", { label })}
      </span>
    </>
  );
}

/** A text with its links, emails and phone numbers marked (C6's own rule). */
export function Linked({ text }: { text: string }) {
  return (
    <>
      {splitLinks(text).map((p, n) => (p.link ? <mark key={n}>{p.text}</mark> : <span key={n}>{p.text}</span>))}
    </>
  );
}

/** A check's plain name, and a code's plain label, for the checks list. */
export function checkName(id: string, lang: "en" | "ar"): string {
  return (CHECK_IDS as readonly string[]).includes(id) ? CHECKS[id as CheckId].name[lang] : "";
}

function Guide3({ g }: { g: Guidance }) {
  const { lang, t } = useAdmin();
  return (
    <dl className="guidance">
      <div>
        <dt>{t("guide.means")}</dt>
        <dd>{g.meaning[lang]}</dd>
      </div>
      <div className="to-check">
        <dt>{t("guide.check")}</dt>
        <dd>{g.check[lang]}</dd>
      </div>
      <div>
        <dt>{t("guide.outcome")}</dt>
        <dd>{g.outcome[lang]}</dd>
      </div>
    </dl>
  );
}

/** The evidence for one reason or warning, from the submission's own report. */
function Evidence({ item, d }: { item: WhyItem; d: Detail }) {
  const { lang, t, go } = useAdmin();
  const r = d.report;
  const words = d.capability_words ?? {};
  const caps = (list: string[]) => (
    <ul className="cap-list">
      {list.map((c) => (
        <li key={c}>
          <Ltr>{c}</Ltr>
          {words[c]?.[lang] && <span>{words[c][lang]}</span>}
          {words[c]?.risk && words[c].risk !== "low" && <span className={`badge ${words[c].risk === "high" ? "r-block" : "r-warn"}`}>{t(`guide.risk_${words[c].risk}`)}</span>}
        </li>
      ))}
    </ul>
  );
  const check = item.kind === "code" ? r?.checks.find((c: Check) => c.code === item.key) : undefined;
  let body: ReactNode = null;
  if (item.key === "strings_link") {
    const found = check?.strings ?? [];
    body = found.length ? (
      <ul className="linked-strings">
        {found.map((s) => (
          <li key={s.key}>
            <Ltr>{s.key}</Ltr>
            <div className="pair">
              <p dir="ltr" lang="en">
                <span className="lang-tag">{t("review.notes_en")}</span> <Linked text={s.en} />
              </p>
              <p dir="rtl" lang="ar">
                <span className="lang-tag">{t("review.notes_ar")}</span> <Linked text={s.ar} />
              </p>
            </div>
          </li>
        ))}
      </ul>
    ) : check?.detail ? (
      <p>
        {t("wtc.keys_only")} <Ltr>{check.detail}</Ltr>
      </p>
    ) : null;
  } else if (item.key === "new_capability" && r?.diff?.new_capabilities?.length) {
    body = caps(r.diff.new_capabilities);
  } else if (item.key === "plugin_data_read") {
    const pd = [...(r?.capabilities.required ?? []), ...(r?.capabilities.optional ?? [])].filter((c) => c.startsWith("plugin-data.read:"));
    if (pd.length) body = caps(pd);
  } else if (item.key === "new_panel" && r?.diff?.new_panels?.length) {
    body = (
      <ul className="chips" dir="ltr">
        {r.diff.new_panels.map((p) => (
          <li key={p}>
            <code>{p}</code>
          </li>
        ))}
      </ul>
    );
  } else if (item.key === "diff" && r?.diff) {
    body = (
      <ul className="plain">
        {r.diff.new_stages?.length ? (
          <li>
            {t("review.diff_stages")}: <Ltr>{r.diff.new_stages.join(", ")}</Ltr>
          </li>
        ) : null}
        {r.diff.size_ratio !== undefined && (
          <li>
            {t("review.diff_size")}: <bdi dir="ltr">{t("review.diff_size_value", { n: r.diff.size_ratio })}</bdi>
          </li>
        )}
      </ul>
    );
  } else if (item.key === "open_report") {
    body = (
      <p>
        <a
          href="/admin/reports"
          onClick={(e) => {
            e.preventDefault();
            go("/admin/reports");
          }}
        >
          {t("wtc.see_reports")}
        </a>
      </p>
    );
  } else if (item.key === "trusted_changed") {
    body = (
      <p>
        <a href="#h-files">{t("wtc.see_manifest")}</a>
      </p>
    );
  } else if (check && (check.detail || check.detail_ar)) {
    body =
      lang === "ar" && check.detail_ar ? (
        <p dir="rtl" lang="ar">
          {check.detail_ar}
        </p>
      ) : (
        <p dir="ltr" lang="en">
          {check.detail}
        </p>
      );
  }
  if (!body) return null;
  return (
    <div className="evidence-box">
      <h4>{t("wtc.evidence")}</h4>
      {body}
    </div>
  );
}

/** The submission's "What to check": each reason it waits for a person, with its guidance and its evidence. */
export function WhatToCheck({ d }: { d: Detail }) {
  const { lang, t, go } = useAdmin();
  const parse = (s: string | undefined): string[] => {
    try {
      const v = JSON.parse(s ?? "[]") as unknown;
      return Array.isArray(v) ? (v as string[]) : [];
    } catch {
      return [];
    }
  };
  // the warnings in the report are the evidence too, whether or not they made a reason
  const warned = (d.report?.checks ?? []).filter((c) => c.result === "warn" && c.code).map((c) => `${c.id}:${c.code}`);
  const items = whyItems(parse(d.submission.route_reasons), [...new Set([...parse(d.submission.flags), ...warned])]);
  return (
    <section aria-labelledby="h-wtc" className="what-to-check">
      <h2 id="h-wtc">{t("wtc.title")}</h2>
      {items.length === 0 ? (
        <p className="muted">{t("wtc.none")}</p>
      ) : (
        <>
          <p className="muted small">{t("wtc.lede")}</p>
          <ol>
            {items.map((it) => {
              const href = guideHref(it);
              return (
                <li key={`${it.kind}:${it.key}`} className={it.kind === "code" ? "wtc-item wtc-warn" : "wtc-item"}>
                  <h3>
                    {it.guide ? it.guide.label[lang] : it.key}
                    {it.kind === "code" && it.check && (
                      <span className="from-check small muted">
                        {" "}
                        · {t("wtc.from_check", { id: it.check, name: CHECKS[it.check].name[lang] })} <Ltr>{it.key}</Ltr>
                      </span>
                    )}
                  </h3>
                  {it.guide ? <Guide3 g={it.guide} /> : <p className="muted">{t("guide.unknown")}</p>}
                  <Evidence item={it} d={d} />
                  <p className="small">
                    <a
                      href={href}
                      onClick={(e) => {
                        e.preventDefault();
                        go(href);
                      }}
                    >
                      {t("guide.learn_more")}
                      <span className="visually-hidden"> {t("guide.learn_more_about", { label: it.guide ? it.guide.label[lang] : it.key })}</span>
                    </a>
                  </p>
                </li>
              );
            })}
          </ol>
        </>
      )}
    </section>
  );
}

/** The Review guide: every check with the codes it can give, then every reason, each with its guidance. */
export function GuidePage() {
  const { lang, t } = useAdmin();
  useEffect(() => {
    // a pill's link lands on its entry
    const h = decodeURIComponent(location.hash.slice(1));
    if (!h) return;
    const timer = setTimeout(() => {
      const el = document.getElementById(h);
      el?.scrollIntoView?.({ block: "start" });
      el?.focus();
    }, 30);
    return () => clearTimeout(timer);
  }, []);
  const byCheck = (id: CheckId) => Object.entries(CODES).filter(([, g]) => g.id === id);
  return (
    <div className="guide-page">
      <SectionHead title={t("guide.title")} lead={t("guide.lede")} />
      <nav className="guide-toc" aria-label={t("guide.contents")}>
        <a href="#guide-reasons">{t("guide.reasons")}</a>
        <a href="#guide-checks">{t("guide.checks")}</a>
        <a href="#guide-outcomes">{t("guide.outcomes")}</a>
      </nav>
      <section aria-labelledby="guide-reasons">
        <h2 id="guide-reasons" tabIndex={-1}>
          {t("guide.reasons")}
        </h2>
        {Object.entries(REASONS).map(([key, g]) => (
          <article key={key} id={anchorFor("reason", key)} tabIndex={-1} className="guide-entry" aria-labelledby={`${anchorFor("reason", key)}-h`}>
            <h3 id={`${anchorFor("reason", key)}-h`}>
              {g.label[lang]} <Ltr>{key}</Ltr>
            </h3>
            <Guide3 g={g} />
          </article>
        ))}
      </section>
      <section aria-labelledby="guide-checks">
        <h2 id="guide-checks" tabIndex={-1}>
          {t("guide.checks")}
        </h2>
        {CHECK_IDS.map((id) => (
          <section key={id} className="guide-check" aria-labelledby={`guide-${id}`}>
            <h3 id={`guide-${id}`}>
              <Ltr code={false}>{id}</Ltr> {CHECKS[id].name[lang]}
            </h3>
            <p className="muted">{CHECKS[id].what[lang]}</p>
            {byCheck(id).length === 0 ? (
              <p className="small muted">{t("guide.no_codes")}</p>
            ) : (
              byCheck(id).map(([code, g]) => (
                <article key={code} id={anchorFor("code", code)} tabIndex={-1} className="guide-entry" aria-labelledby={`${anchorFor("code", code)}-h`}>
                  <h4 id={`${anchorFor("code", code)}-h`}>
                    {g.label[lang]} <Ltr>{code}</Ltr>
                  </h4>
                  <Guide3 g={g} />
                </article>
              ))
            )}
          </section>
        ))}
      </section>
      <section aria-labelledby="guide-outcomes">
        <h2 id="guide-outcomes" tabIndex={-1}>
          {t("guide.outcomes")}
        </h2>
        {Object.entries(OUTCOMES).map(([key, g]) => (
          <article key={key} id={anchorFor("outcome", key)} tabIndex={-1} className="guide-entry" aria-labelledby={`${anchorFor("outcome", key)}-h`}>
            <h3 id={`${anchorFor("outcome", key)}-h`}>
              {g.label[lang]} <Ltr>{key}</Ltr>
            </h3>
            <Guide3 g={g} />
          </article>
        ))}
      </section>
    </div>
  );
}

