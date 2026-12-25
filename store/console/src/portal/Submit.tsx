// Submitting a version (story 54.15 §8) in steps: the signed package, its source archive, the
// release notes in both languages, a last look, then both files go straight to the store's
// private bucket by presigned URL (the submission started with a factor confirmed in the last 5
// minutes) and the checks start. An upload that stops can go on from here with the same URLs,
// for the hour they work. Everything read from the files here, the store checks again.
import { type DragEvent, type FormEvent, useEffect, useId, useRef, useState } from "react";
import { ApiError, api } from "../api";
import { useShell } from "../App";
import { PACKAGE_MAX, type PackageHead, SOURCE_MAX, isSourceArchive, putFile, readHead, sha256 } from "../package";
import { useReauth } from "../pages/Auth";
import { Go, Ltr, Pid, SectionHead, setupOf, useDev } from "./kit";

type Part = "package" | "source";
interface Started {
  id: string;
  upload: Record<Part, string>;
}

const ID = /^[a-z][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*){2,}$/;
const VERSION = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?$/;
const NOTES_MAX = 4000;

export const STEPS = ["package", "source", "notes", "review"] as const;
type Step = (typeof STEPS)[number] | "sending";

export const sizeText = (n: number, lang: string) =>
  new Intl.NumberFormat(lang, {
    style: "unit",
    unit: n < 1e6 ? "kilobyte" : "megabyte",
    maximumFractionDigits: 1,
    numberingSystem: "latn",
  }).format(n < 1e6 ? n / 1e3 : n / 1e6);

/** A file field that takes a dropped file too; the input itself is there for the keyboard and screen readers. */
function DropField({
  label,
  hint,
  accept,
  file,
  disabled,
  invalid,
  describedBy,
  onPick,
}: {
  label: string;
  hint: string;
  accept: string;
  file: File | null;
  disabled: boolean;
  invalid: boolean;
  describedBy?: string;
  onPick: (f: File | null) => void;
}) {
  const s = useShell();
  const id = useId();
  const [over, setOver] = useState(false);
  const drop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    if (!disabled) onPick(e.dataTransfer.files?.[0] ?? null);
  };
  return (
    <div
      className={["drop", over && "over", file && "has-file", invalid && "invalid"].filter(Boolean).join(" ")}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={drop}
    >
      <span id={id} className="drop-label">
        {label}
      </span>
      <input
        type="file"
        aria-labelledby={id}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        accept={accept}
        disabled={disabled}
        onChange={(e) => onPick(e.target.files?.[0] ?? null)}
      />
      <svg
        width="28"
        height="28"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
        focusable="false"
      >
        <path d="M12 16V4M7 9l5-5 5 5M5 20h14" />
      </svg>
      {file ? (
        <span className="drop-file">
          <bdi className="strong">{file.name}</bdi> · <bdi>{sizeText(file.size, s.lang)}</bdi>
        </span>
      ) : (
        <span className="drop-hint">{hint}</span>
      )}
      <span className="pick">{file ? s.t("portal.submit.replace") : s.t("dev.submit.choose")}</span>
    </div>
  );
}

export function Submit() {
  const s = useShell();
  const dev = useDev();
  const d = dev.data;
  const { run, dialog } = useReauth();
  const [step, setStep] = useState<Step>("package");
  const [pkg, setPkg] = useState<File | null>(null);
  const [head, setHead] = useState<PackageHead | null | undefined>(undefined);
  const [reading, setReading] = useState(false);
  const [src, setSrc] = useState<File | null>(null);
  const [srcOK, setSrcOK] = useState(true);
  const [id, setId] = useState("");
  const [version, setVersion] = useState("");
  const [notesEn, setNotesEn] = useState("");
  const [notesAr, setNotesAr] = useState("");
  const [tried, setTried] = useState<Partial<Record<Step, boolean>>>({});
  const [started, setStarted] = useState<Started | null>(null);
  const [sent, setSent] = useState<Record<Part, number>>({ package: 0, source: 0 });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // the package picked last: a slower read of an earlier one is dropped
  const picked = useRef<File | null>(null);
  const headRef = useRef<HTMLHeadingElement>(null);
  const first = useRef(true);

  // leaving the page mid-upload loses the upload's URLs
  useEffect(() => {
    if (!started) return;
    const stay = (e: BeforeUnloadEvent) => e.preventDefault();
    addEventListener("beforeunload", stay);
    return () => removeEventListener("beforeunload", stay);
  }, [started]);
  // each step's heading takes the focus, so a screen reader hears where it is
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    headRef.current?.focus();
  }, [step]);

  const pickPackage = async (f: File | null) => {
    picked.current = f;
    setPkg(f);
    setHead(undefined);
    setError("");
    if (!f) return;
    setReading(true);
    const h = await readHead(f);
    if (picked.current !== f) return;
    setReading(false);
    setHead(h);
    setId(h?.id ?? "");
    setVersion(h?.version ?? "");
  };
  const pickSource = async (f: File | null) => {
    setSrc(f);
    setSrcOK(!f || (await isSourceArchive(f)));
  };

  // ---- what each step needs ----
  const pkgProblem = !pkg
    ? s.t("portal.submit.need_package")
    : !/\.mkplugin$/i.test(pkg.name) && head === null
      ? s.t("dev.submit.package.unread")
      : pkg.size > PACKAGE_MAX
        ? s.t("dev.submit.package.big")
        : head && !head.signed
          ? s.t("dev.submit.package.unsigned")
          : head && !head.bounded
            ? s.t("dev.submit.package.unbounded")
            : "";
  const idProblem = !id.trim() ? s.t("portal.submit.need_id") : !ID.test(id.trim()) ? s.t("error.plugin_id_invalid") : "";
  const versionProblem = !version.trim()
    ? s.t("portal.submit.need_version")
    : !VERSION.test(version.trim())
      ? s.t("error.version_invalid")
      : "";
  const covered =
    !d ||
    d.prefixes.some(
      (p) =>
        p.verified_at &&
        !p.lapsed_at &&
        (p.kind === "maktaba" ? id.startsWith("tv.maktaba.") && !id.startsWith("tv.maktaba.community.") : id.startsWith(`${p.prefix}.`)),
    );
  const again = d?.submissions.find((x) => x.plugin === id.trim() && x.version === version.trim() && x.status !== "uploading");
  const srcProblem = !src
    ? s.t("portal.submit.need_source")
    : src.size > SOURCE_MAX
      ? s.t("dev.submit.source.big")
      : srcOK
        ? ""
        : s.t("dev.submit.source.kind");
  const notesProblem = !notesEn.trim() || !notesAr.trim() ? s.t("portal.submit.need_notes") : "";
  const okFor: Record<(typeof STEPS)[number], boolean> = {
    package: !!pkg && !reading && head !== undefined && !pkgProblem && !idProblem && !versionProblem && !again,
    source: !srcProblem,
    notes: !notesProblem,
    review: true,
  };
  const ready = STEPS.every((x) => okFor[x]);
  const setup = setupOf(d, s.me!.factors.length, s.me!.roles);

  const goStep = (to: Step) => {
    setError("");
    setStep(to);
  };
  const next = (e: FormEvent) => {
    e.preventDefault();
    if (step === "sending") return;
    if (!okFor[step]) {
      setTried({ ...tried, [step]: true });
      return;
    }
    if (step === "review") {
      void run(start);
      return;
    }
    goStep(STEPS[STEPS.indexOf(step) + 1]!);
  };

  /** Both uploads (a finished one is not sent again), then the checks. */
  const upload = async (to: Started, done: Record<Part, number>) => {
    setError("");
    setBusy(true);
    const parts = { ...done };
    const put = async (part: Part, file: File) => {
      if (parts[part] === 1) return;
      try {
        await putFile(to.upload[part], file, (n) => {
          // the last byte sent is not yet the bucket's answer
          parts[part] = Math.min(n, 0.999);
          setSent({ ...parts });
        });
        parts[part] = 1;
      } catch (e) {
        parts[part] = 0;
        throw e;
      } finally {
        setSent({ ...parts });
      }
    };
    try {
      await put("package", pkg!);
      await put("source", src!);
    } catch {
      setError(s.t("error.upload_failed"));
      setBusy(false);
      return;
    }
    const finish = () => {
      setStarted(null);
      void dev.reload();
      s.go(`/developers/submissions/${to.id}`, s.t("portal.submit.done", { id: id.trim(), version: version.trim() }));
    };
    try {
      await api("POST", `/v1/submissions/${to.id}/uploaded`);
      finish();
    } catch (e) {
      // an earlier try got through and only its answer was lost
      if (e instanceof ApiError && e.code === "submission_state") return finish();
      // the store did not find the files whole: both go again
      if (e instanceof ApiError && e.code.startsWith("upload_")) setSent({ package: 0, source: 0 });
      setError(s.errorText(e));
      setBusy(false);
    }
  };

  const start = async () => {
    setError("");
    setBusy(true);
    let to: Started;
    try {
      to = await api<Started>("POST", "/v1/submissions", {
        plugin_id: id.trim(),
        version: version.trim(),
        package_sha256: await sha256(pkg!),
        package_size: pkg!.size,
        source_size: src!.size,
        notes_en: notesEn.trim(),
        notes_ar: notesAr.trim(),
      });
    } catch (e) {
      setBusy(false);
      if (e instanceof ApiError && e.code === "reauth_required") throw e;
      setError(s.errorText(e));
      return;
    }
    setStarted(to);
    setStep("sending");
    // not awaited: the dialog that confirmed it's you is done
    void upload(to, { package: 0, source: 0 });
  };

  const at = step === "sending" ? STEPS.length : STEPS.indexOf(step);
  const show = (x: Step) => tried[x];
  const pct = (n: number) =>
    new Intl.NumberFormat(s.lang, { style: "percent", maximumFractionDigits: 0, numberingSystem: "latn" }).format(n);
  const bar = (part: Part, label: string) => (
    <div className="send-row">
      <label>
        {label}
        <progress max={1} value={sent[part]} />
      </label>
      <span className="muted small">{sent[part] === 1 ? s.t("portal.submit.sent") : pct(sent[part])}</span>
    </div>
  );
  const fieldError = (text: string, eid: string, when = true) =>
    text && when ? (
      <p id={eid} className="field-error" role="alert">
        {text}
      </p>
    ) : null;

  return (
    <section aria-labelledby="portal-h1" className="submit">
      <SectionHead title={s.t("dev.submit.title")} lead={s.t("dev.submit.intro")} />
      {dialog}
      {d && !setup.ready && step !== "sending" && (
        <div className="warn-box setup-warn" role="note">
          <p className="strong">{s.t("portal.submit.setup")}</p>
          <p>
            {s.t(`portal.setup.${setup.next}`)} · <Go to="/developers">{s.t("portal.submit.setup_go")}</Go>
          </p>
        </div>
      )}

      <div className="wizard-compact">
        <p>
          <strong>{s.t("portal.step.of", { n: at + 1, total: STEPS.length + 1 })}</strong> · {s.t(`portal.step.${step}`)}
        </p>
        <div
          className="meter"
          role="progressbar"
          aria-label={s.t("portal.submit.steps")}
          aria-valuemin={1}
          aria-valuemax={STEPS.length + 1}
          aria-valuenow={at + 1}
          aria-valuetext={s.t("portal.step.of", { n: at + 1, total: STEPS.length + 1 })}
        >
          <span style={{ inlineSize: `${((at + 1) / (STEPS.length + 1)) * 100}%` }} />
        </div>
      </div>
      <ol className="wizard" aria-label={s.t("portal.submit.steps")}>
        {[...STEPS, "sending" as const].map((x, n) => {
          const state = n < at ? "done" : n === at ? "now" : "later";
          const canJump = state === "done" && step !== "sending" && x !== "sending";
          return (
            <li key={x} className={`s-${state}`} aria-current={state === "now" ? "step" : undefined}>
              <span className="s-num" aria-hidden="true">
                {state === "done" ? "✓" : n + 1}
              </span>
              {canJump ? (
                <button type="button" className="quiet s-label" onClick={() => goStep(x)}>
                  {s.t(`portal.step.${x}`)}
                  <span className="visually-hidden"> · {s.t("portal.setup.done")}</span>
                </button>
              ) : (
                <span className="s-label">
                  {s.t(`portal.step.${x}`)}
                  {state === "done" && <span className="visually-hidden"> · {s.t("portal.setup.done")}</span>}
                </span>
              )}
            </li>
          );
        })}
      </ol>

      {step === "sending" && started ? (
        <div className="step-panel" aria-live="polite">
          <h2 ref={headRef} tabIndex={-1}>
            {s.t("portal.step.sending")}
          </h2>
          <p>
            <bdi dir="ltr">
              <Pid id={id} /> <code>{version}</code>
            </bdi>
          </p>
          {bar("package", s.t("dev.submit.sending.package"))}
          {bar("source", s.t("dev.submit.sending.source"))}
          {error ? (
            <>
              <p role="alert" className="outcome bad">
                {error}
              </p>
              <button type="button" className="primary" disabled={busy} onClick={() => void upload(started, sent)}>
                {s.t("dev.submit.again")}
              </button>
            </>
          ) : (
            <p className="note">{s.t("dev.submit.stay")}</p>
          )}
        </div>
      ) : (
        <form className="step-panel" onSubmit={next} noValidate>
          {step === "package" && (
            <>
              <h2 ref={headRef} tabIndex={-1}>
                {s.t("portal.step.package")}
              </h2>
              <p className="muted">{s.t("portal.submit.package_help")}</p>
              <DropField
                label={s.t("dev.submit.package")}
                hint={s.t("portal.submit.drop_package")}
                accept=".mkplugin"
                file={pkg}
                disabled={busy}
                invalid={!!pkg && !!pkgProblem}
                describedBy="pkg-error"
                onPick={(f) => void pickPackage(f)}
              />
              {reading && (
                <p className="admin-state" role="status">
                  <span className="spinner" aria-hidden="true" />
                  {s.t("portal.submit.reading")}
                </p>
              )}
              {fieldError(pkgProblem, "pkg-error", !!pkg || !!show("package"))}
              {pkg && head && (
                <dl className="facts">
                  <div>
                    <dt>{s.t("dev.submit.id")}</dt>
                    <dd>
                      <bdi dir="ltr">
                        <Pid id={head.id} />
                      </bdi>
                    </dd>
                  </div>
                  <div>
                    <dt>{s.t("dev.submit.version")}</dt>
                    <dd>
                      <Ltr>{head.version}</Ltr>
                    </dd>
                  </div>
                  <div>
                    <dt>{s.t("portal.submit.signed")}</dt>
                    <dd className={head.signed ? "ok" : "bad"}>{s.t(head.signed ? "portal.yes" : "portal.no")}</dd>
                  </div>
                  <div>
                    <dt>{s.t("portal.submit.bounded")}</dt>
                    <dd className={head.bounded ? "ok" : "bad"}>{s.t(head.bounded ? "portal.yes" : "portal.no")}</dd>
                  </div>
                </dl>
              )}
              {pkg && head !== undefined && (
                <div className="form-grid">
                  <label>
                    {s.t("dev.submit.id")}
                    <input
                      dir="ltr"
                      value={id}
                      readOnly={head !== null}
                      required
                      aria-invalid={!!idProblem || undefined}
                      onChange={(e) => setId(e.target.value)}
                    />
                  </label>
                  <label>
                    {s.t("dev.submit.version")}
                    <input
                      dir="ltr"
                      value={version}
                      readOnly={head !== null}
                      required
                      aria-invalid={!!versionProblem || undefined}
                      onChange={(e) => setVersion(e.target.value)}
                    />
                  </label>
                </div>
              )}
              {pkg && head === null && <p className="warn-box small">{s.t("dev.submit.package.unread")}</p>}
              {pkg &&
                head !== undefined &&
                fieldError(
                  idProblem || versionProblem,
                  "id-error",
                  !!show("package") || (head !== null && !!(idProblem || versionProblem)),
                )}
              {pkg && again && (
                <p className="field-error" role="alert">
                  {s.t("error.version_exists")}
                </p>
              )}
              {pkg && head !== undefined && !idProblem && !covered && <p className="warn-box small">{s.t("portal.submit.not_covered")}</p>}
            </>
          )}

          {step === "source" && (
            <>
              <h2 ref={headRef} tabIndex={-1}>
                {s.t("portal.step.source")}
              </h2>
              <p className="muted">{s.t("dev.submit.source.help")}</p>
              <DropField
                label={s.t("dev.submit.source")}
                hint={s.t("portal.submit.drop_source")}
                accept=".zst,.gz,.tgz,.tar"
                file={src}
                disabled={busy}
                invalid={!!src && !!srcProblem}
                describedBy="src-error"
                onPick={(f) => void pickSource(f)}
              />
              {fieldError(srcProblem, "src-error", !!src || !!show("source"))}
            </>
          )}

          {step === "notes" && (
            <>
              <h2 ref={headRef} tabIndex={-1}>
                {s.t("portal.step.notes")}
              </h2>
              <p className="muted">{s.t("dev.submit.notes.help")}</p>
              <div className="notes-pair">
                <div>
                  <label>
                    <span>{s.t("dev.submit.notes.en")}</span>
                    <textarea
                      dir="ltr"
                      lang="en"
                      rows={7}
                      maxLength={NOTES_MAX}
                      required
                      aria-invalid={(show("notes") && !notesEn.trim()) || undefined}
                      value={notesEn}
                      onChange={(e) => setNotesEn(e.target.value)}
                    />
                  </label>
                  <p className="muted small count" aria-live="off">
                    {s.t("portal.submit.chars", { n: notesEn.length, max: NOTES_MAX })}
                  </p>
                </div>
                <div>
                  <label>
                    <span>{s.t("dev.submit.notes.ar")}</span>
                    <textarea
                      dir="rtl"
                      lang="ar"
                      rows={7}
                      maxLength={NOTES_MAX}
                      required
                      aria-invalid={(show("notes") && !notesAr.trim()) || undefined}
                      value={notesAr}
                      onChange={(e) => setNotesAr(e.target.value)}
                    />
                  </label>
                  <p className="muted small count" aria-live="off">
                    {s.t("portal.submit.chars", { n: notesAr.length, max: NOTES_MAX })}
                  </p>
                </div>
              </div>
              {fieldError(notesProblem, "notes-error", !!show("notes"))}
            </>
          )}

          {step === "review" && (
            <>
              <h2 ref={headRef} tabIndex={-1}>
                {s.t("portal.step.review")}
              </h2>
              <p className="muted">{s.t("portal.submit.review_help")}</p>
              <dl className="review-list">
                <div>
                  <dt>{s.t("portal.col.version")}</dt>
                  <dd>
                    <bdi dir="ltr">
                      <Pid id={id} /> <code>{version}</code>
                    </bdi>
                  </dd>
                  <dd className="edit">
                    <button type="button" className="quiet" onClick={() => goStep("package")}>
                      {s.t("portal.submit.edit")}
                      <span className="visually-hidden"> · {s.t("portal.step.package")}</span>
                    </button>
                  </dd>
                </div>
                <div>
                  <dt>{s.t("portal.step.package")}</dt>
                  <dd>
                    <bdi>{pkg?.name}</bdi> · <bdi>{pkg && sizeText(pkg.size, s.lang)}</bdi>
                  </dd>
                  <dd className="edit" />
                </div>
                <div>
                  <dt>{s.t("portal.step.source")}</dt>
                  <dd>
                    <bdi>{src?.name}</bdi> · <bdi>{src && sizeText(src.size, s.lang)}</bdi>
                  </dd>
                  <dd className="edit">
                    <button type="button" className="quiet" onClick={() => goStep("source")}>
                      {s.t("portal.submit.edit")}
                      <span className="visually-hidden"> · {s.t("portal.step.source")}</span>
                    </button>
                  </dd>
                </div>
              </dl>
              <div className="notes-pair">
                <figure>
                  <figcaption>{s.t("dev.submit.notes.en")}</figcaption>
                  <blockquote dir="ltr" lang="en">
                    {notesEn}
                  </blockquote>
                </figure>
                <figure>
                  <figcaption>{s.t("dev.submit.notes.ar")}</figcaption>
                  <blockquote dir="rtl" lang="ar">
                    {notesAr}
                  </blockquote>
                </figure>
              </div>
              <p>
                <button type="button" className="quiet" onClick={() => goStep("notes")}>
                  {s.t("portal.submit.edit_notes")}
                </button>
              </p>
              <p className="muted small">{s.t("portal.submit.reauth")}</p>
            </>
          )}

          {error && (
            <p role="alert" className="outcome bad">
              {error}
            </p>
          )}
          <div className="step-actions">
            {step !== "package" && (
              <button type="button" onClick={() => goStep(STEPS[STEPS.indexOf(step as (typeof STEPS)[number]) - 1]!)} disabled={busy}>
                {s.t("portal.submit.back")}
              </button>
            )}
            <button type="submit" disabled={busy || (step === "review" && !ready)}>
              {step === "review" ? (busy ? s.t("portal.working") : s.t("dev.submit.send")) : s.t("portal.submit.continue")}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}
