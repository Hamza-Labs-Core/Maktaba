// Submitting a version (story 54.15 §8): the signed package and its source archive are read
// here, the submission is started (a factor confirmed in the last 5 minutes), both files go
// straight to the store's private bucket by presigned URL, and the checks start. An upload that
// stops can go on from here with the same URLs, for the hour they work.
import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { ApiError, api } from "../api";
import { useShell } from "../App";
import { PACKAGE_MAX, type PackageHead, SOURCE_MAX, isSourceArchive, putFile, readHead, sha256 } from "../package";
import { useReauth } from "./Auth";

type Part = "package" | "source";
interface Started {
  id: string;
  upload: Record<Part, string>;
}

const megabytes = (n: number, lang: string) =>
  new Intl.NumberFormat(lang, { style: "unit", unit: n < 1e6 ? "kilobyte" : "megabyte", maximumFractionDigits: 1, numberingSystem: "latn" }).format(
    n < 1e6 ? n / 1e3 : n / 1e6,
  );

/** A file input in the page's own words: the browser's own button speaks the browser's language. */
function FileField({ label, accept, file, disabled, onPick }: {
  label: string;
  accept: string;
  file: File | null;
  disabled: boolean;
  onPick: (f: File | null) => void;
}) {
  const s = useShell();
  const id = useId();
  return (
    <label>
      <span id={id}>{label}</span>
      <span className="file">
        <input type="file" aria-labelledby={id} accept={accept} disabled={disabled} onChange={(e) => onPick(e.target.files?.[0] ?? null)} />
        <span className="pick">{s.t("dev.submit.choose")}</span>
        {file ? (
          <span>
            <bdi>{file.name}</bdi> · <bdi>{megabytes(file.size, s.lang)}</bdi>
          </span>
        ) : (
          <span className="muted">{s.t("dev.submit.none")}</span>
        )}
      </span>
    </label>
  );
}

export function Submit() {
  const s = useShell();
  const { run, dialog } = useReauth();
  const [pkg, setPkg] = useState<File | null>(null);
  const [head, setHead] = useState<PackageHead | null | undefined>(undefined);
  const [src, setSrc] = useState<File | null>(null);
  const [srcOK, setSrcOK] = useState(true);
  const [id, setId] = useState("");
  const [version, setVersion] = useState("");
  const [notesEn, setNotesEn] = useState("");
  const [notesAr, setNotesAr] = useState("");
  const [started, setStarted] = useState<Started | null>(null);
  const [sent, setSent] = useState<Record<Part, number>>({ package: 0, source: 0 });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // the package picked last: a slower read of an earlier one is dropped
  const picked = useRef<File | null>(null);

  // leaving the page mid-upload loses the upload's URLs
  useEffect(() => {
    if (!started) return;
    const stay = (e: BeforeUnloadEvent) => e.preventDefault();
    addEventListener("beforeunload", stay);
    return () => removeEventListener("beforeunload", stay);
  }, [started]);

  const pickPackage = async (f: File | null) => {
    picked.current = f;
    setPkg(f);
    setHead(undefined);
    if (!f) return;
    const h = await readHead(f);
    if (picked.current !== f) return;
    setHead(h);
    setId(h?.id ?? "");
    setVersion(h?.version ?? "");
  };
  const pickSource = async (f: File | null) => {
    setSrc(f);
    setSrcOK(!f || (await isSourceArchive(f)));
  };

  const problem = !pkg
    ? ""
    : pkg.size > PACKAGE_MAX
      ? s.t("dev.submit.package.big")
      : head && !head.signed
        ? s.t("dev.submit.package.unsigned")
        : head && !head.bounded
          ? s.t("dev.submit.package.unbounded")
          : "";
  const srcProblem = !src ? "" : src.size > SOURCE_MAX ? s.t("dev.submit.source.big") : srcOK ? "" : s.t("dev.submit.source.kind");
  const ready = pkg && head !== undefined && src && !problem && !srcProblem && id.trim() && version.trim() && notesEn.trim() && notesAr.trim();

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
      s.go(`/developers/submissions/${to.id}`);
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
    // not awaited: the dialog that confirmed it's you is done
    void upload(to, { package: 0, source: 0 });
  };

  const bar = (part: Part, label: string) => (
    <label>
      {label}
      <progress max={1} value={sent[part]} />
    </label>
  );

  return (
    <section>
      <p>
        <a
          href="/developers"
          onClick={(e) => {
            if (started) return; // a full load: the browser asks before the upload is lost
            e.preventDefault();
            s.go("/developers");
          }}
        >
          {s.t("dev.back")}
        </a>
      </p>
      <h1>{s.t("dev.submit.title")}</h1>
      <p className="note">{s.t("dev.submit.intro")}</p>
      {dialog}
      {started ? (
        <div>
          <p>
            <code dir="ltr">
              {id} {version}
            </code>
          </p>
          {bar("package", s.t("dev.submit.sending.package"))}
          {bar("source", s.t("dev.submit.sending.source"))}
          {error ? (
            <>
              <p role="alert">{error}</p>
              <button type="button" disabled={busy} onClick={() => void upload(started, sent)}>
                {s.t("dev.submit.again")}
              </button>
            </>
          ) : (
            <p className="note">{s.t("dev.submit.stay")}</p>
          )}
        </div>
      ) : (
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            void run(start);
          }}
        >
          <FileField label={s.t("dev.submit.package")} accept=".mkplugin" file={pkg} disabled={busy} onPick={(f) => void pickPackage(f)} />
          {problem && <p role="alert">{problem}</p>}
          {head === null && <p className="warn">{s.t("dev.submit.package.unread")}</p>}
          {pkg && head !== undefined && (
            <>
              <label>
                {s.t("dev.submit.id")}
                <input dir="ltr" value={id} readOnly={head !== null} required onChange={(e) => setId(e.target.value)} />
              </label>
              <label>
                {s.t("dev.submit.version")}
                <input dir="ltr" value={version} readOnly={head !== null} required onChange={(e) => setVersion(e.target.value)} />
              </label>
            </>
          )}
          <FileField label={s.t("dev.submit.source")} accept=".zst,.gz,.tgz,.tar" file={src} disabled={busy} onPick={(f) => void pickSource(f)} />
          <p className="note">{s.t("dev.submit.source.help")}</p>
          {srcProblem && <p role="alert">{srcProblem}</p>}
          <label>
            {s.t("dev.submit.notes.en")}
            <textarea dir="ltr" lang="en" rows={5} maxLength={4000} required value={notesEn} onChange={(e) => setNotesEn(e.target.value)} />
          </label>
          <label>
            {s.t("dev.submit.notes.ar")}
            <textarea dir="rtl" lang="ar" rows={5} maxLength={4000} required value={notesAr} onChange={(e) => setNotesAr(e.target.value)} />
          </label>
          <p className="note">{s.t("dev.submit.notes.help")}</p>
          {error && <p role="alert">{error}</p>}
          <button type="submit" disabled={!ready || busy}>
            {s.t("dev.submit.send")}
          </button>
        </form>
      )}
    </section>
  );
}
