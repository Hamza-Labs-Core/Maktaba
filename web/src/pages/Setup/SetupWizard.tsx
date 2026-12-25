// First-run setup in the desktop app (Epic 36 story 36.6 on a Mac, Epic 38
// story 38.6 on Windows and Linux; the words follow the platform).
//
// welcome (this machine or another Maktaba) → what will run + disk/RAM
// check → where its data goes (which disk) → admin account → library folders / NAS path map → models (Hugging
// Face token for the gated Cohere model, or the NAS copy) → optional
// Plex sign-in → on a Mac, the permissions macOS keeps until you allow them
// (Full Disk Access, Local Network, …) → install (pipeline venv, the models download, finish) →
// the server starts. On a PC that already runs Maktaba outside the app
// (Epic 38 story 38.13) welcome offers to move it in instead: its plan →
// the move (venv, the old install stopped, its settings, keys and files
// carried) → the models download → the server starts with them.
//
// Every screen runs one `maktaba-server setup --json` step through the
// SetupApi (lib/desktopSetup.ts). Passwords and tokens are typed by the
// user, sent once on the step's stdin, and dropped from state after.
import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import { Button } from "@ds/components/Button/Button";
import { Input } from "@ds/components/Input/Input";
import { Select } from "@ds/components/Select/Select";
import { Toggle } from "@ds/components/Choice/Toggle";
import { Radio, RadioGroup } from "@ds/components/Choice/Radio";
import { Checkbox } from "@ds/components/Choice/Checkbox";
import { ProgressBar } from "@ds/components/ProgressBar/ProgressBar";
import { bidiIsolate, useI18n } from "../../lib/i18n";
import {
  formatBytes,
  isStepError,
  progressPercent,
  type AdoptPlan,
  type AdoptRecord,
  type AdoptSource,
  type CheckNote,
  type LoginItem,
  type Platform,
  type SetupApi,
  type StepError,
  type StepProgress,
  type StorageChoice,
} from "../../lib/desktopSetup";
import { HOURS, hourLabel, type StorageDisk } from "../../lib/serverSettingsApi";
import { ServerStarting } from "./ServerStarting";
import { DesktopIcon, type DesktopIconName } from "../../components/DesktopIcon";
import { PermissionList, usePermissions } from "../../components/MacPermissions/PermissionList";
import { tauriPermissionsApi, type PermissionsApi } from "../../lib/macPermissions";
import { codedText, diskProblem, type Translate } from "./codedText";
import { platformWords } from "./platform";
import { accessKey, fixText, type RootAccess, type RunsAs } from "../../lib/libraryAccess";

export const PLEX_POLL_MS = 3000;
const HF_TOKENS_URL = "https://huggingface.co/settings/tokens";

/** The example paths of the library screens, as each OS writes them. */
const EXAMPLE_PATHS: Record<Platform, { roots: string; map: string; nas: string }> = {
  macos: {
    roots: "/Volumes/Media/Lectures",
    map: "/mnt/media => /Volumes/Media",
    nas: "/Volumes/Share/maktaba/models",
  },
  windows: {
    roots: String.raw`Y:\Lectures`,
    map: "/Volumes/Media => Y:/",
    nas: String.raw`\\NAS\Share\maktaba\models`,
  },
  linux: {
    roots: "/mnt/media/Lectures",
    map: "/Volumes/Media => /mnt/media",
    nas: "/mnt/share/maktaba/models",
  },
};

export type Screen =
  | "welcome"
  | "check"
  | "storage"
  | "admin"
  | "libraries"
  | "bundle"
  | "models"
  | "plex"
  | "permissions"
  | "install"
  | "move"
  | "starting";
const ORDER: Screen[] = [
  "check",
  "storage",
  "admin",
  "libraries",
  "bundle",
  "models",
  "plex",
  "install",
];
/** A Mac asks for its permissions before the server first starts (a grant
 * reaches only the processes started after it). */
const MAC_ORDER: Screen[] = [
  "check",
  "storage",
  "admin",
  "libraries",
  "bundle",
  "models",
  "plex",
  "permissions",
  "install",
];

/** What the bundle chosen needs of setup (story 51.17): the models screen and the
 * language model only when it holds them. Before the choice: everything, as before. */
export interface BundleNeeds {
  models: boolean;
  llm: boolean;
}
const ALL_NEEDS: BundleNeeds = { models: true, llm: true };

export const orderOf = (platform: Platform, needs: BundleNeeds = ALL_NEEDS): Screen[] =>
  (platform === "macos" ? MAC_ORDER : ORDER).filter((s) => s !== "models" || needs.models);

/** The steps on this platform (the step counter's total). */
const OrderContext = createContext<Screen[]>(ORDER);

interface CheckResult {
  ram_bytes: number;
  disk_free_bytes: number;
  data_dir: string;
  need: { ram_bytes: number; disk_bytes: number };
  /** no problem: Next is allowed */
  ok: boolean;
  problems: CheckNote[];
  warnings: CheckNote[];
  runs: { role: string; what: string; params?: Record<string, unknown> }[];
  /** with the second listen on: whether this machine can run it (no sign-in for its
   * gated model where it cannot; the reason is among the warnings) */
  second_listen?: { runs: boolean; code?: string; params?: Record<string, unknown> };
}

/** The platform's words ({machine}, {tray}) for every coded text. */
const WordsContext = createContext<Record<string, string>>({});

/** What will run, in the app's words: the pipeline by its number of
 * transcription workers and the GPU it transcribes on. */
function runText(
  t: Translate,
  r: CheckResult["runs"][number],
  words: Record<string, string>
): string {
  if (r.role !== "pipeline")
    return codedText(t, "setup.check.run", r.role, r.params, words, r.what);
  const workers = Number(r.params?.workers ?? 0);
  const key = workers > 1 ? "pipelineWorkers" : workers === 1 ? "pipelineOne" : "pipeline";
  let text = codedText(t, "setup.check.run", key, r.params, words, r.what);
  if (text !== r.what && typeof r.params?.gpu === "string")
    text += codedText(t, "setup.check.run", "onGpu", r.params, words, "");
  return text;
}

/** Each part's icon in the list of what will run. */
const RUN_ICONS: Record<string, DesktopIconName> = {
  postgres: "db",
  api: "server",
  streaming: "live",
  pipeline: "sparkle",
};

/** Memory or disk against what Maktaba needs: the bar is full when there is enough. */
function Meter({
  icon,
  label,
  have,
  need,
}: {
  icon: DesktopIconName;
  label: string;
  have: number;
  need: number;
}) {
  const { t } = useI18n();
  const enough = have >= need;
  const share = need > 0 ? Math.min(1, have / need) : 1;
  return (
    <div className={`mkt-setup__meter${enough ? "" : " is-short"}`}>
      <div className="mkt-setup__meter-label">
        <DesktopIcon name={icon} size={16} />
        <span>{label}</span>
      </div>
      <div className="mkt-setup__meter-value">
        {/* each size isolated: "412.0 GB" keeps its order in an Arabic sentence */}
        {t("setup.check.have", {
          have: bidiIsolate(formatBytes(have)),
          need: bidiIsolate(formatBytes(need)),
        })}
      </div>
      <div className="mkt-dbar" aria-hidden="true">
        <i style={{ inlineSize: `${Math.round(share * 100)}%` }} />
      </div>
    </div>
  );
}

function asError(e: unknown): StepError {
  if (isStepError(e)) return e;
  return { code: "internal", message: e instanceof Error ? e.message : String(e), details: [] };
}

/** The screen on show: the brand pane's step list follows it. */
const ScreenContext = createContext<Screen>("welcome");

/** The five steps the brand pane lists (docs/design/desktop/README.md, "Setup and installer
 * frame"), and the screens each one gathers. */
export const SETUP_STEPS: { key: string; screens: Screen[] }[] = [
  { key: "welcome", screens: ["welcome"] },
  { key: "check", screens: ["check", "storage"] },
  { key: "admin", screens: ["admin"] },
  { key: "libraries", screens: ["libraries", "bundle", "models", "plex", "permissions"] },
  { key: "ready", screens: ["install", "move", "starting"] },
];

/** Which of the five steps a screen is in. */
export function setupStepOf(screen: Screen): number {
  return Math.max(
    0,
    SETUP_STEPS.findIndex((s) => s.screens.includes(screen))
  );
}

/** The arch of the app's icon, the setup's one decoration (the design's kit.js ARCH):
 * symmetric, so it never mirrors. */
function Arch() {
  return (
    <svg className="mkt-wizard__arch" viewBox="0 0 360 460" aria-hidden="true" focusable="false">
      <defs>
        <radialGradient
          id="mkt-wizard-lamp"
          cx="180"
          cy="372"
          r="190"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0" stopColor="var(--color-brand-500)" stopOpacity="0.34" />
          <stop offset="0.55" stopColor="var(--color-brand-500)" stopOpacity="0.08" />
          <stop offset="1" stopColor="var(--color-brand-500)" stopOpacity="0" />
        </radialGradient>
      </defs>
      <path
        d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460Z"
        fill="url(#mkt-wizard-lamp)"
      />
      <path
        className="mkt-wizard__line"
        d="M24 460V214C24 150 76 118 128 92C158 77 176 52 180 22C184 52 202 77 232 92C284 118 336 150 336 214V460"
      />
      <path
        className="mkt-wizard__line mkt-wizard__line--soft"
        d="M42 460V220C42 164 90 136 138 112C164 99 177 80 180 60C183 80 196 99 222 112C270 136 318 164 318 220V460"
      />
      <path
        className="mkt-wizard__line"
        d="M112 392C140 378 166 378 180 390C194 378 220 378 248 392M180 390V366M112 392V404C140 392 166 392 180 404C194 392 220 392 248 404V392"
      />
    </svg>
  );
}

/** The brand pane at the start: the wordmark, the five steps (done, now, to come), the arch. */
export function SetupBrand({ screen }: { screen: Screen }) {
  const { t, n } = useI18n();
  const now = setupStepOf(screen);
  return (
    <aside className="mkt-wizard__brand" aria-label={t("setup.steps.label")}>
      <div className="mkt-wizard__wordmark">
        <img src="/icons/icon-192.png" alt="" width={36} height={36} />
        <span>{t("app.title")}</span>
      </div>
      <ol className="mkt-wizard__steps">
        {SETUP_STEPS.map((s, i) => {
          const state = i < now ? "done" : i === now ? "now" : "next";
          return (
            <li
              key={s.key}
              className={`mkt-wizard__step mkt-wizard__step--${state}`}
              aria-current={state === "now" ? "step" : undefined}
            >
              <span className="mkt-wizard__n" aria-hidden="true">
                {state === "done" ? <DesktopIcon name="check" size={16} /> : n(i + 1)}
              </span>
              <span>{t(`setup.steps.${s.key}`)}</span>
              {state === "done" && (
                <span className="mkt-visually-hidden"> ({t("setup.steps.done")})</span>
              )}
            </li>
          );
        })}
      </ol>
      <Arch />
    </aside>
  );
}

/** The two panes every setup screen sits in: the brand pane, then the page. */
export function SetupLayout({ children }: { children: ReactNode }) {
  const screen = useContext(ScreenContext);
  return (
    <div className="mkt-wizard" data-testid="setup-wizard">
      <SetupBrand screen={screen} />
      {children}
    </div>
  );
}

/** One screen's frame: title, the step counter (for screen readers: the brand pane shows the
 * place), body, error, and the footer: `foot` at its start, Back and `next` at its end. */
function Frame({
  title,
  step,
  children,
  error,
  onBack,
  next,
  foot,
}: {
  title: string;
  step?: number;
  children: ReactNode;
  error?: StepError | null;
  onBack?: () => void;
  next?: ReactNode;
  foot?: ReactNode;
}) {
  const { t } = useI18n();
  const order = useContext(OrderContext);
  return (
    <SetupLayout>
      <main className="mkt-setup" aria-labelledby="mkt-setup-h">
        <section className="mkt-setup__card">
          {step !== undefined && (
            <p className="mkt-setup__step mkt-visually-hidden">
              {t("setup.stepOf", { n: step + 1, total: order.length })}
            </p>
          )}
          <h1 id="mkt-setup-h" className="mkt-setup__title">
            {title}
          </h1>
          {children}
          {error && <ErrorBox error={error} />}
        </section>
        {(onBack || next || foot) && (
          <div className="mkt-setup__foot">
            {foot}
            <span className="mkt-setup__grow" />
            {onBack && (
              <Button type="button" variant="secondary" size="lg" onClick={onBack}>
                {t("setup.back")}
              </Button>
            )}
            {next}
          </div>
        )}
      </main>
    </SetupLayout>
  );
}

/** The welcome screen's language switch (the footer's start). */
function LanguageSwitch() {
  const { t, locale, setLocale } = useI18n();
  return (
    <div className="mkt-wizard__lang" role="group" aria-label={t("setup.language")}>
      {(["en", "ar"] as const).map((l) => (
        <button
          key={l}
          type="button"
          lang={l}
          dir={l === "ar" ? "rtl" : "ltr"}
          aria-pressed={locale === l}
          className={locale === l ? "is-on" : undefined}
          onClick={() => setLocale(l)}
        >
          {l === "en" ? "English" : "العربية"}
        </button>
      ))}
    </div>
  );
}

function ErrorBox({ error }: { error: StepError }) {
  const { t } = useI18n();
  const words = useContext(WordsContext);
  const text = codedText(t, "setup.error", error.code, error.params, words, error.message);
  // the step's English (what failed, the log's path) goes with the details
  const more = [
    ...(text !== error.message && error.message ? [error.message] : []),
    ...error.details,
  ];
  return (
    <div className="mkt-setup__error" role="alert">
      <p>{text}</p>
      {more.length > 0 && (
        <details>
          <summary>{t("setup.details")}</summary>
          <pre dir="ltr">{more.join("\n")}</pre>
        </details>
      )}
    </div>
  );
}

function Progress({ p, label }: { p: StepProgress | null; label: string }) {
  const pct = progressPercent(p);
  return (
    <div className="mkt-setup__progress">
      <ProgressBar label={label} value={pct ?? 0} indeterminate={pct === null} />
      {p && (
        <p className="mkt-setup__note" aria-live="polite">
          {p.message}
          {p.total ? ` (${formatBytes(p.done ?? 0)} / ${formatBytes(p.total)})` : ""}
        </p>
      )}
    </div>
  );
}

export function SetupWizard({
  api,
  initial = "welcome",
  permissions = tauriPermissionsApi,
}: {
  api: SetupApi;
  initial?: Screen;
  /** the shell's permission states (a Mac) */
  permissions?: PermissionsApi;
}) {
  const [screen, setScreen] = useState<Screen>(initial);
  const [serverAvailable, setServerAvailable] = useState(true);
  const [platform, setPlatform] = useState<Platform>("macos");
  // the app has said what this machine is (or could not): until then the platform is a guess
  const [known, setKnown] = useState(false);
  const [moveSource, setMoveSource] = useState("");
  const [restored, setRestored] = useState(false);
  useEffect(() => {
    api
      .appState()
      .then((s) => {
        setServerAvailable(s.server_available);
        if (s.platform) setPlatform(s.platform);
      })
      .catch(() => {})
      .finally(() => setKnown(true));
  }, [api]);

  // whether this machine runs the second listen (check says): the models step
  // asks for its Hugging Face sign-in only then
  const [secondListen, setSecondListen] = useState<boolean | undefined>(undefined);
  const [needs, setNeeds] = useState<BundleNeeds>(ALL_NEEDS);
  const order = orderOf(platform, needs);
  // the way the user went: a screen with nothing to show passes them on that way
  const [dir, setDir] = useState<1 | -1>(1);
  const go = (d: 1 | -1) => {
    setDir(d);
    const i = order.indexOf(screen);
    if (d === -1 && i <= 0) return setScreen("welcome");
    setScreen(order[i + d] ?? "starting");
  };
  const step = order.indexOf(screen);
  const props = { api, step, platform, next: () => go(1), back: () => go(-1) };
  const { t } = useI18n();
  return (
    <OrderContext.Provider value={order}>
      <WordsContext.Provider value={platformWords(t, platform)}>
        <ScreenContext.Provider value={screen}>{screenOf(screen)}</ScreenContext.Provider>
      </WordsContext.Provider>
    </OrderContext.Provider>
  );

  function screenOf(screen: Screen) {
    switch (screen) {
      case "welcome":
        return (
          <Welcome
            api={api}
            platform={platform}
            known={known}
            serverAvailable={serverAvailable}
            restored={restored}
            onThisMachine={() => setScreen("check")}
            onMove={(id) => {
              setMoveSource(id);
              setRestored(false);
              setScreen("move");
            }}
          />
        );
      case "move":
        return (
          <Move
            api={api}
            platform={platform}
            source={moveSource}
            back={() => setScreen("welcome")}
            restored={() => {
              setRestored(true);
              setScreen("welcome");
            }}
            done={() => setScreen("starting")}
          />
        );
      case "check":
        return <Check {...props} onChecked={(r) => setSecondListen(r.second_listen?.runs)} />;
      case "storage":
        return <Storage {...props} />;
      case "admin":
        return <Admin {...props} />;
      case "libraries":
        return <Libraries {...props} />;
      case "bundle":
        return (
          <Bundle
            {...props}
            chosen={(n) => {
              // the next screen in the order the choice makes (no models screen for Core)
              setNeeds(n);
              setDir(1);
              const o = orderOf(platform, n);
              setScreen(o[o.indexOf("bundle") + 1] ?? "starting");
            }}
          />
        );
      case "models":
        return <Models {...props} secondListen={secondListen} />;
      case "plex":
        return <Plex {...props} />;
      case "permissions":
        return (
          <Permissions
            {...props}
            permissions={permissions}
            pass={dir === 1 ? props.next : props.back}
          />
        );
      case "install":
        return <Install {...props} needs={needs} />;
      case "starting":
        return (
          <SetupLayout>
            <ServerStarting api={api} platform={platform} />
          </SetupLayout>
        );
    }
  }
}

interface StepProps {
  api: SetupApi;
  /** the step counter's place (none in the move) */
  step?: number;
  platform: Platform;
  next: () => void;
  back: () => void;
}

/** A finding's row key: its code and what it is about (two key_differs are
 * two paths). */
function findingKey(n: CheckNote, i: number): string {
  const about = n.params?.path ?? n.params?.name ?? n.params?.where;
  return `${n.code}-${typeof about === "string" ? about : i}`;
}

/** How the setup screens name a found install: its task, its service, or the
 * server started by hand. */
function sourceName(
  t: (key: string, vars?: Record<string, string | number>) => string,
  s: AdoptSource
) {
  if (s.kind === "service") return t("setup.move.service", { name: s.service ?? "" });
  return s.task ? s.task.replace(/^\\/, "") : t("setup.move.byHand", { pid: s.pids?.[0] ?? "" });
}

function Welcome({
  api,
  platform,
  known,
  serverAvailable,
  restored,
  onThisMachine,
  onMove,
}: {
  api: SetupApi;
  platform: Platform;
  /** false until the app has said what this machine is: no fresh setup on a guess */
  known: boolean;
  serverAvailable: boolean;
  /** the old install was just restored (a move undone) */
  restored: boolean;
  onThisMachine: () => void;
  onMove: (source: string) => void;
}) {
  const { t } = useI18n();
  const words = platformWords(t, platform);
  const [url, setUrl] = useState("");
  const [error, setError] = useState<StepError | null>(null);
  const [busy, setBusy] = useState(false);
  // a Maktaba this PC runs already (its scheduled task, a server started by
  // hand, a service) moves into the app rather than starting over beside it
  const looks = serverAvailable && platform === "windows";
  // null until the look answers, so also in the render where the platform turns out to be
  // Windows: "none found" there would offer a fresh setup before the look
  const [found, setFound] = useState<AdoptSource[] | null>(null);
  const [record, setRecord] = useState<AdoptRecord | null>(null);
  const [leftover, setLeftover] = useState<{ home: string; path: string } | null>(null);
  const [findError, setFindError] = useState<StepError | null>(null);
  const [findAttempt, setFindAttempt] = useState(0);
  const [chosen, setChosen] = useState("");
  const [restoring, setRestoring] = useState(false);
  const [restoredNow, setRestoredNow] = useState(restored);
  useEffect(() => {
    if (!looks) return;
    let alive = true;
    setFound(null);
    setFindError(null);
    api
      .runStep<{
        sources: AdoptSource[];
        move?: AdoptRecord;
        leftover_node?: { home: string; path: string };
      }>("adopt", { action: "find" })
      .then((r) => {
        if (!alive) return;
        setFound(r.sources ?? []);
        setRecord(r.move ?? null);
        setLeftover(r.leftover_node ?? null);
        setChosen(r.sources?.[0]?.id ?? "");
      })
      // not knowing what this PC runs is not "nothing runs": no fresh setup
      // on a guess (it could be a second copy of a node), but Try again
      .catch((e) => alive && setFindError(asError(e)));
    return () => {
      alive = false;
    };
  }, [api, looks, findAttempt]);
  // story 13.13: the two ways as option cards (a radio each), and one button in the footer
  // for the way chosen; typing an address chooses another Maktaba
  const [way, setWay] = useState<"here" | "remote">(serverAvailable ? "here" : "remote");
  const chosenWay = serverAvailable ? way : "remote";
  const connect = (e?: FormEvent) => {
    e?.preventDefault();
    // Enter in the field asks again while the first is on its way, or with no address: its
    // button, which would not, is in the footer, outside the form
    if (busy || !url.trim()) return;
    setBusy(true);
    setError(null);
    api
      .useRemoteServer(url)
      .catch((err) => setError(asError(err)))
      .finally(() => setBusy(false));
  };
  // a move that stopped part way (the app closed, a failure): go on, or put
  // the old install back as it was
  const underWay =
    record && (record.stage === "found" || record.stage === "stopped") ? record : null;
  // a move done: the old install can be put back from here too (the app's
  // server stops, the old one runs again)
  const moved =
    record &&
    (record.stage === "moved" || record.stage === "verified" || record.stage === "finished")
      ? record
      : null;
  const restore = () => {
    setRestoring(true);
    setError(null);
    api
      .runStep("adopt", { action: "undo" })
      .then(() => {
        setRestoredNow(true);
        setFindAttempt((n) => n + 1);
      })
      .catch((e) => setError(asError(e)))
      .finally(() => setRestoring(false));
  };
  // a node of a home runs here: a fresh setup would be its second copy
  const node = found?.find((s) => s.db === "node");
  const freshBlocked =
    !known || (looks && (found === null || findError !== null || node !== undefined));
  return (
    <Frame
      title={t("setup.welcome.title")}
      error={error}
      foot={<LanguageSwitch />}
      next={
        chosenWay === "here" ? (
          <Button
            type="button"
            variant={found && found.length > 0 ? "secondary" : "primary"}
            disabled={freshBlocked}
            onClick={onThisMachine}
            trailingIcon={<DesktopIcon name="onward" size={16} dir />}
          >
            {found && found.length > 0
              ? t("setup.move.fresh")
              : t("setup.welcome.thisMachineGo", words)}
          </Button>
        ) : (
          <Button
            type="button"
            loading={busy}
            disabled={!url.trim()}
            onClick={() => connect()}
            trailingIcon={<DesktopIcon name="onward" size={16} dir />}
          >
            {t("setup.welcome.remoteGo")}
          </Button>
        )
      }
    >
      <p>{t("setup.welcome.intro", words)}</p>
      {restoredNow && (
        <p className="mkt-setup__note" role="status">
          {t("setup.move.restored")}
        </p>
      )}
      {looks && found === null && !findError && (
        <p role="status">{t("setup.move.reading", words)}</p>
      )}
      {findError && (
        <div className="mkt-setup__choice">
          <ErrorBox error={findError} />
          <Button type="button" onClick={() => setFindAttempt((n) => n + 1)}>
            {t("common.retry")}
          </Button>
        </div>
      )}
      {serverAvailable && underWay && (
        <div className="mkt-setup__choice">
          <h2>{t("setup.move.underWay")}</h2>
          <p dir="ltr">
            {sourceName(t, underWay.source)}{" "}
            <span className="mkt-setup__note">{underWay.source.dir}</span>
          </p>
          <p className="mkt-setup__note">{t("setup.move.underWayNote", words)}</p>
          <div className="mkt-setup__actions">
            <Button type="button" variant="secondary" loading={restoring} onClick={restore}>
              {t("setup.move.restore")}
            </Button>
            <Button type="button" onClick={() => onMove(underWay.source.id)}>
              {t("setup.move.goOn")}
            </Button>
          </div>
        </div>
      )}
      {serverAvailable && moved && (
        <div className="mkt-setup__choice">
          <h2>{t("setup.move.moved", words)}</h2>
          <p dir="ltr">
            {sourceName(t, moved.source)}{" "}
            <span className="mkt-setup__note">{moved.source.dir}</span>
          </p>
          <p className="mkt-setup__note">{t("setup.move.movedNote", words)}</p>
          <Button type="button" variant="secondary" loading={restoring} onClick={restore}>
            {t("setup.move.restore")}
          </Button>
        </div>
      )}
      {serverAvailable && !underWay && !moved && found && found.length > 0 && (
        <div className="mkt-setup__choice">
          <h2>{t("setup.move.choice", words)}</h2>
          <p className="mkt-setup__note">{t("setup.move.choiceNote", words)}</p>
          {found.length === 1 ? (
            <p dir="ltr">
              {sourceName(t, found[0])} <span className="mkt-setup__note">{found[0].dir}</span>
            </p>
          ) : (
            <fieldset className="mkt-setup__radios">
              <legend className="mk-field__label">{t("setup.move.which")}</legend>
              {found.map((s) => (
                <label key={s.id} dir="ltr">
                  <input
                    type="radio"
                    name="adopt-source"
                    checked={chosen === s.id}
                    onChange={() => setChosen(s.id)}
                  />{" "}
                  {sourceName(t, s)} <span className="mkt-setup__note">{s.dir}</span>
                </label>
              ))}
            </fieldset>
          )}
          <Button type="button" onClick={() => onMove(chosen)}>
            {t("setup.move.choiceGo")}
          </Button>
        </div>
      )}
      <div className="mkt-setup__options" role="radiogroup" aria-label={t("setup.welcome.title")}>
        {serverAvailable && (
          <div
            className={`mkt-setup__option${chosenWay === "here" ? " is-on" : ""}`}
            onClick={() => setWay("here")}
          >
            <span className="mkt-setup__option-icon">
              <DesktopIcon name="server" />
            </span>
            <div className="mkt-setup__option-text">
              <h2 id="mkt-setup-here">{t("setup.welcome.thisMachine", words)}</h2>
              <p className="mkt-setup__note">{t("setup.welcome.thisMachineNote", words)}</p>
              {(!looks || found?.length === 0) && (
                <span className="mkt-setup__badge">{t("setup.welcome.recommended")}</span>
              )}
              {node && (
                <p className="mkt-setup__warn">
                  {t("setup.move.freshNode", { ...words, home: node.home ?? "" })}
                </p>
              )}
              {!node && leftover && (
                <p className="mkt-setup__note">
                  {t("setup.move.freshLeftover", {
                    ...words,
                    home: leftover.home,
                    path: leftover.path,
                  })}
                </p>
              )}
            </div>
            <input
              type="radio"
              name="mkt-setup-way"
              className="mkt-setup__radio"
              aria-labelledby="mkt-setup-here"
              checked={chosenWay === "here"}
              onChange={() => setWay("here")}
            />
          </div>
        )}
        <form
          className={`mkt-setup__option${chosenWay === "remote" ? " is-on" : ""}`}
          onSubmit={connect}
          onClick={() => setWay("remote")}
        >
          <span className="mkt-setup__option-icon">
            <DesktopIcon name="wifi" />
          </span>
          <div className="mkt-setup__option-text">
            <h2 id="mkt-setup-remote">{t("setup.welcome.remote")}</h2>
            <p className="mkt-setup__note">{t("setup.welcome.remoteNote")}</p>
            <label className="mkt-setup__address">
              <DesktopIcon name="globe" size={16} />
              <input
                aria-label={t("setup.welcome.remoteUrl")}
                dir="ltr"
                inputMode="url"
                placeholder={t("setup.welcome.remoteExample")}
                value={url}
                onChange={(e) => {
                  setUrl(e.target.value);
                  setWay("remote");
                }}
                required
              />
            </label>
          </div>
          {serverAvailable && (
            <input
              type="radio"
              name="mkt-setup-way"
              className="mkt-setup__radio"
              aria-labelledby="mkt-setup-remote"
              checked={chosenWay === "remote"}
              onChange={() => setWay("remote")}
            />
          )}
        </form>
      </div>
    </Frame>
  );
}

function Check({
  api,
  step,
  platform,
  next,
  back,
  onChecked,
}: StepProps & { onChecked?: (r: CheckResult) => void }) {
  const { t } = useI18n();
  const words = platformWords(t, platform);
  const [res, setRes] = useState<CheckResult | null>(null);
  const checked = useRef(onChecked);
  checked.current = onChecked;
  const [error, setError] = useState<StepError | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let alive = true;
    setError(null);
    api
      .runStep<CheckResult>("check", {})
      .then((r) => {
        if (!alive) return;
        setRes(r);
        checked.current?.(r);
      })
      .catch((e) => alive && setError(asError(e)));
    return () => {
      alive = false;
    };
  }, [api, attempt]);
  return (
    <Frame
      title={t("setup.check.title")}
      step={step}
      error={error}
      onBack={back}
      foot={
        res && (
          <span className="mkt-setup__datadir" title={t("setup.check.dataDir")}>
            <DesktopIcon name="folder" size={16} />
            <span className="mkt-visually-hidden">{t("setup.check.dataDir")}: </span>
            <bdi dir="ltr">{res.data_dir}</bdi>
          </span>
        )
      }
      next={
        error ? (
          <Button type="button" onClick={() => setAttempt((n) => n + 1)}>
            {t("common.retry")}
          </Button>
        ) : (
          <Button
            type="button"
            onClick={next}
            disabled={!res?.ok}
            trailingIcon={<DesktopIcon name="onward" size={16} dir />}
          >
            {t("setup.next")}
          </Button>
        )
      }
    >
      {!res && !error && <p role="status">{t("setup.check.checking", words)}</p>}
      {res && (
        <>
          <p>{t("setup.check.intro", words)}</p>
          <ul className="mkt-setup__runs">
            {res.runs.map((r) => (
              <li key={r.role}>
                <DesktopIcon name={RUN_ICONS[r.role] ?? "sparkle"} />
                <span className="mkt-setup__runs-text">{runText(t, r, words)}</span>
                <DesktopIcon name="checkcircle" className="mkt-setup__ok" />
              </li>
            ))}
          </ul>
          <div className="mkt-setup__meters">
            <Meter
              icon="chip"
              label={t("setup.check.ram")}
              have={res.ram_bytes}
              need={res.need.ram_bytes}
            />
            <Meter
              icon="disk"
              label={t("setup.check.disk")}
              have={res.disk_free_bytes}
              need={res.need.disk_bytes}
            />
          </div>
          {res.warnings.map((n) => (
            <p key={n.code} className="mkt-setup__warn mkt-setup__callout">
              <DesktopIcon name="warn" />
              <span>{codedText(t, "setup.check.note", n.code, n.params, words, n.message)}</span>
            </p>
          ))}
          {!res.ok && (
            <div role="alert" className="mkt-setup__callout mkt-setup__callout--error">
              <DesktopIcon name="warn" />
              <div>
                {(res.problems ?? []).map((n) => (
                  <p key={n.code} className="mkt-setup__warn">
                    {codedText(t, "setup.check.note", n.code, n.params, words, n.message)}
                  </p>
                ))}
                <p className="mkt-setup__warn">{t("setup.check.blocked", words)}</p>
              </div>
            </div>
          )}
        </>
      )}
    </Frame>
  );
}

/** The disk a folder is on: the one whose mount point starts its path the longest way. */
export function diskOf(disks: StorageDisk[], dir: string): StorageDisk | undefined {
  const norm = (p: string) => p.replace(/\\/g, "/").replace(/\/+$/, "").toLowerCase();
  const d = norm(dir);
  let best: StorageDisk | undefined;
  for (const disk of disks) {
    const m = norm(disk.mount);
    const under = m === "" ? d.startsWith("/") : d === m || d.startsWith(`${m}/`);
    if (under && (!best || norm(best.mount).length < m.length)) best = disk;
  }
  return best;
}

/** Where Maktaba keeps its data (the database, backups, models, caches):
 * preset to a folder on the disk with the most room; another disk, or a
 * folder typed in. A disk too small or not fit for it blocks Next. Below,
 * the backups: their folder (empty: beside the data), and whether and when
 * the nightly one runs. */
function Storage({ api, step, platform, next, back }: StepProps) {
  const { t } = useI18n();
  const words = platformWords(t, platform);
  const [res, setRes] = useState<StorageChoice | null>(null);
  const [loadError, setLoadError] = useState<StepError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [dir, setDir] = useState("");
  const [backupsDir, setBackupsDir] = useState("");
  const [nightly, setNightly] = useState(true);
  const [hour, setHour] = useState(3);
  const s = useStep(api);
  useEffect(() => {
    let alive = true;
    setLoadError(null);
    api
      .runStep<StorageChoice>("storage", { check_only: true })
      .then((r) => {
        if (!alive) return;
        setRes(r);
        setDir(r.suggested || r.current);
        if (r.backups) {
          setBackupsDir(r.backups.dir);
          setNightly(r.backups.nightly);
          setHour(r.backups.hour);
        }
      })
      .catch((e) => alive && setLoadError(asError(e)));
    return () => {
      alive = false;
    };
  }, [api, attempt]);
  const disks = res?.disks ?? [];
  const chosen = dir.trim();
  const disk = chosen ? diskOf(disks, chosen) : undefined;
  // what the app can tell before the step does (the step checks again)
  const tooSmall = !!res && !!disk && disk.free_bytes < res.need_bytes;
  const unfit = !!disk && !disk.suitable;
  const small = !!res && !!disk && !tooSmall && disk.free_bytes < res.comfortable_bytes;
  const blocked = !chosen || tooSmall || unfit;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (blocked) return;
    // a step that does not say how backups are set takes no backup settings
    const backups = res?.backups ? { backups_dir: backupsDir.trim(), nightly, hour } : {};
    if (await s.run("storage", { data_dir: chosen, ...backups })) next();
  };
  return (
    <Frame
      title={t("setup.storage.title")}
      step={step}
      error={loadError ?? s.formError}
      onBack={back}
      next={
        loadError ? (
          <Button type="button" onClick={() => setAttempt((n) => n + 1)}>
            {t("common.retry")}
          </Button>
        ) : undefined
      }
    >
      {!res && !loadError && <p role="status">{t("setup.storage.reading", words)}</p>}
      {res && (
        <form className="mkt-setup__form" onSubmit={submit}>
          <p>{t("setup.storage.intro", words)}</p>
          <fieldset className="mkt-setup__radios">
            <legend className="mk-field__label">{t("setup.storage.disks")}</legend>
            {disks.map((d) => (
              <label key={d.mount}>
                <input
                  type="radio"
                  name="setup-storage-disk"
                  checked={disk?.mount === d.mount}
                  disabled={!d.suitable}
                  onChange={() => setDir(d.suggested_dir)}
                />{" "}
                <bdi>{d.name || d.mount}</bdi>{" "}
                <span className="mkt-setup__note" dir="ltr">
                  {t("setup.storage.free", {
                    free: formatBytes(d.free_bytes),
                    total: formatBytes(d.total_bytes),
                  })}
                </span>
                {!d.suitable && (
                  <span className="mkt-setup__note"> {diskProblem(t, d.problem)}</span>
                )}
              </label>
            ))}
          </fieldset>
          <Input
            label={t("setup.storage.folder")}
            description={t("setup.storage.folderNote")}
            dir="ltr"
            spellCheck={false}
            autoComplete="off"
            value={dir}
            onChange={(e) => setDir(e.target.value)}
            error={s.fieldError("data_dir")}
            required
          />
          {disk && tooSmall && (
            <p className="mkt-setup__warn" role="alert">
              {t("setup.storage.tooSmall", {
                free: formatBytes(disk.free_bytes),
                need: formatBytes(res.need_bytes),
              })}
            </p>
          )}
          {disk && unfit && !tooSmall && (
            <p className="mkt-setup__warn" role="alert">
              {diskProblem(t, disk.problem)}
            </p>
          )}
          {disk && small && (
            <p className="mkt-setup__warn">
              {t("setup.storage.small", {
                free: formatBytes(disk.free_bytes),
                comfortable: formatBytes(res.comfortable_bytes),
              })}
            </p>
          )}
          {res.backups && (
            <fieldset className="mkt-setup__radios">
              <legend className="mk-field__label">{t("setup.storage.backups")}</legend>
              <Input
                label={t("setup.storage.backupsDir")}
                description={t("setup.storage.backupsDirNote")}
                dir="ltr"
                spellCheck={false}
                autoComplete="off"
                value={backupsDir}
                onChange={(e) => setBackupsDir(e.target.value)}
                error={s.fieldError("backups_dir")}
              />
              <Toggle
                label={t("setup.storage.nightly")}
                checked={nightly}
                onChange={(e) => setNightly(e.target.checked)}
              />
              <Select
                label={t("setup.storage.hour")}
                description={t("setup.storage.hourNote", words)}
                dir="ltr"
                value={String(hour)}
                disabled={!nightly}
                onChange={(e) => setHour(Number(e.target.value))}
                options={HOURS.map((h) => ({ value: String(h), label: hourLabel(h) }))}
              />
            </fieldset>
          )}
          <div className="mkt-setup__actions">
            <Button type="submit" loading={s.busy} disabled={blocked}>
              {t("setup.next")}
            </Button>
          </div>
        </form>
      )}
    </Frame>
  );
}

/** Run one step from a form; `field` errors land on the field. */
function useStep(api: SetupApi) {
  const [error, setError] = useState<StepError | null>(null);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState<StepProgress | null>(null);
  const run = async <T,>(
    step: Parameters<SetupApi["runStep"]>[0],
    input: Record<string, unknown>
  ): Promise<T | null> => {
    setBusy(true);
    setError(null);
    setProgress(null);
    try {
      return await api.runStep<T>(step, input, setProgress);
    } catch (e) {
      setError(asError(e));
      return null;
    } finally {
      setBusy(false);
    }
  };
  const { t } = useI18n();
  const words = useContext(WordsContext);
  const fieldError = (f: string) =>
    error?.field === f
      ? codedText(t, "setup.error", error.code, error.params, words, error.message)
      : undefined;
  const formError = error && !error.field ? error : null;
  return { run, busy, progress, error, fieldError, formError };
}

function Admin({ api, step, next, back }: StepProps) {
  const { t } = useI18n();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [mismatch, setMismatch] = useState(false);
  const s = useStep(api);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password !== confirm) return setMismatch(true);
    setMismatch(false);
    const ok = await s.run("admin", { username, password });
    if (ok) {
      setPassword("");
      setConfirm("");
      next();
    }
  };
  return (
    <Frame title={t("setup.admin.title")} step={step} error={s.formError} onBack={back}>
      <form className="mkt-setup__form" onSubmit={submit}>
        <p>{t("setup.admin.intro")}</p>
        <Input
          label={t("login.username")}
          autoComplete="username"
          dir="ltr"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          error={s.fieldError("username")}
          required
        />
        <Input
          label={t("login.password")}
          type="password"
          autoComplete="new-password"
          dir="ltr"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          error={s.fieldError("password")}
          required
        />
        <Input
          label={t("setup.admin.confirm")}
          type="password"
          autoComplete="new-password"
          dir="ltr"
          value={confirm}
          onChange={(e) => setConfirm(e.target.value)}
          error={mismatch ? t("setup.admin.mismatch") : undefined}
          required
        />
        <div className="mkt-setup__actions">
          <Button type="submit" loading={s.busy}>
            {t("setup.next")}
          </Button>
        </div>
      </form>
    </Frame>
  );
}

/** "from => to" lines → the path map. */
export function parsePathMap(text: string): { from: string; to: string }[] | null {
  const out: { from: string; to: string }[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    const [from, to, extra] = line.split("=>").map((s) => s.trim());
    if (!from || !to || extra !== undefined) return null;
    out.push({ from, to });
  }
  return out;
}

/** One library folder's share as setup worked it out (story 59.13). */
export interface ShareProposal {
  path: string;
  /** the share the NAS's folder layout gives it ("" none: the household names it) */
  share: string;
  /** the share's own folder (the root, or a folder above it) */
  folder: string;
  /** false: a mount at another path from the NAS's own */
  host_path: boolean;
}

/** The share step's question on a NAS home (story 59.13). */
export interface ShareQuestion {
  platform: string;
  roots: ShareProposal[];
  /** the names the NAS goes by: the first is suggested, all are kept */
  servers: string[];
}

/** The libraries step's answer: each folder's access (story 59.03; absent from an older server)
 * and, on a NAS home, the share step's question (story 59.13). */
export interface LibrariesStepResult {
  roots?: Partial<RootAccess>[];
  runs_as?: RunsAs | null;
  platform?: string;
  shares?: ShareQuestion | null;
}

/** The share step's answer for the `shares` step. */
export function sharesAnswer(
  q: ShareQuestion,
  server: string,
  names: Record<string, string>,
  localOnly: Record<string, boolean>
): { server: string; aliases: string[]; shares: { path: string; share: string }[] } {
  const seen = new Set<string>();
  const shares: { path: string; share: string }[] = [];
  for (const r of q.roots) {
    const folder = r.share && names[r.path] === r.share ? r.folder : r.path;
    if (seen.has(folder)) continue;
    seen.add(folder);
    shares.push({ path: folder, share: localOnly[r.path] ? "" : (names[r.path] ?? "").trim() });
  }
  return { server: server.trim(), aliases: q.servers, shares };
}

/** "Is that how your other computers open it?" (story 59.13): each folder's share, confirmed
 * or typed, or marked as not shared on the network; and the NAS's name. */
export function ShareStep({
  api,
  question,
  onDone,
  onBack,
}: {
  api: SetupApi;
  question: ShareQuestion;
  onDone: () => void;
  onBack: () => void;
}) {
  const { t } = useI18n();
  const words = useContext(WordsContext);
  const s = useStep(api);
  const [server, setServer] = useState((question.servers[0] ?? "").replace(/\.local$/i, ""));
  const [names, setNames] = useState<Record<string, string>>(() =>
    Object.fromEntries(question.roots.map((r) => [r.path, r.share]))
  );
  const [localOnly, setLocalOnly] = useState<Record<string, boolean>>({});
  const missing = question.roots.some((r) => !localOnly[r.path] && !(names[r.path] ?? "").trim());
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (missing) return;
    const r = await s.run("shares", sharesAnswer(question, server, names, localOnly));
    if (r) onDone();
  };
  const otherPath = question.roots.some((r) => !r.host_path);
  return (
    <form className="mkt-setup__form" onSubmit={submit}>
      <h3>{t("setup.share.title")}</h3>
      <label className="mk-field__label" htmlFor="mkt-setup-share-server">
        {t("setup.share.server")}
      </label>
      <input
        id="mkt-setup-share-server"
        className="mk-control"
        dir="ltr"
        list="mkt-setup-share-servers"
        value={server}
        onChange={(e) => setServer(e.target.value)}
        aria-invalid={s.fieldError("server") ? true : undefined}
        required
      />
      <datalist id="mkt-setup-share-servers">
        {question.servers.map((n) => (
          <option key={n} value={n} />
        ))}
      </datalist>
      <p className="mkt-setup__note">{t("setup.share.serverNote")}</p>
      {s.fieldError("server") && (
        <p className="mkt-setup__warn" role="alert">
          {s.fieldError("server")}
        </p>
      )}
      <ul className="mkt-setup__roots">
        {question.roots.map((r) => (
          <li key={r.path} data-testid="share-root">
            <bdi dir="ltr">{r.path}</bdi>
            <p>
              {r.share
                ? t("setup.share.confirm", { share: r.share, server: server || "…" })
                : t("setup.share.ask")}
            </p>
            {localOnly[r.path] ? (
              <p className="mkt-setup__note">{t("setup.share.local_only")}</p>
            ) : (
              <input
                className="mk-control"
                dir="ltr"
                aria-label={t("setup.share.name", { path: r.path })}
                value={names[r.path] ?? ""}
                onChange={(e) => setNames({ ...names, [r.path]: e.target.value })}
              />
            )}
            <Checkbox
              label={t("setup.share.notShared")}
              checked={!!localOnly[r.path]}
              onChange={(e) => setLocalOnly({ ...localOnly, [r.path]: e.target.checked })}
            />
          </li>
        ))}
      </ul>
      {otherPath && <p className="mkt-setup__note">{t("settings.share.other_path")}</p>}
      {s.fieldError("shares") && (
        <p className="mkt-setup__warn" role="alert">
          {s.fieldError("shares")}
        </p>
      )}
      {s.formError && (
        <p className="mkt-setup__warn" role="alert">
          {codedText(
            t,
            "setup.error",
            s.formError.code,
            s.formError.params,
            words,
            s.formError.message
          )}
        </p>
      )}
      <div className="mkt-setup__actions">
        <Button variant="secondary" onClick={onBack}>
          {t("common.edit")}
        </Button>
        <Button type="submit" loading={s.busy} disabled={missing}>
          {t("setup.next")}
        </Button>
      </div>
    </form>
  );
}

/** The folders worth stopping on: any that is not plainly read and write. */
function rootsToShow(r: LibrariesStepResult | null): Partial<RootAccess>[] | null {
  const roots = Array.isArray(r?.roots) ? r.roots : [];
  const checked = roots.filter((x) => typeof x?.access === "string");
  if (checked.length === 0) return null;
  return checked.some((x) => x.access !== "rw" || x.partial) ? checked : null;
}

function Libraries({ api, step, platform, next, back }: StepProps) {
  const { t } = useI18n();
  const examples = EXAMPLE_PATHS[platform];
  const [roots, setRoots] = useState("");
  const [map, setMap] = useState("");
  const [mapError, setMapError] = useState(false);
  // story 59.03: what Maktaba may do in the folders, when one is read-only or partly unreadable
  const [checked, setChecked] = useState<{
    roots: Partial<RootAccess>[];
    runsAs: RunsAs | null;
  } | null>(null);
  // story 59.13: on a NAS home, each folder's share, after the access screen
  const [shares, setShares] = useState<ShareQuestion | null>(null);
  const [askShares, setAskShares] = useState(false);
  const s = useStep(api);
  const afterAccess = () => (shares && shares.roots.length > 0 ? setAskShares(true) : next());
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const pathMap = parsePathMap(map);
    if (!pathMap) return setMapError(true);
    setMapError(false);
    const list = roots
      .split("\n")
      .map((r) => r.trim())
      .filter(Boolean);
    const r = await s.run<LibrariesStepResult>("libraries", { roots: list, path_map: pathMap });
    if (!r) return;
    const q =
      r.shares && Array.isArray(r.shares.roots) && r.shares.roots.length > 0 ? r.shares : null;
    setShares(q);
    const show = rootsToShow(r);
    if (show) setChecked({ roots: show, runsAs: r.runs_as ?? null });
    else if (q) setAskShares(true);
    else next();
  };
  if (askShares && shares) {
    return (
      <Frame title={t("setup.libraries.title")} step={step} error={null} onBack={back}>
        <ShareStep
          api={api}
          question={shares}
          onDone={next}
          onBack={() => {
            setAskShares(false);
            setChecked(null);
          }}
        />
      </Frame>
    );
  }
  if (checked) {
    return (
      <Frame title={t("setup.libraries.title")} step={step} error={null} onBack={back}>
        <div className="mkt-setup__form">
          <h3>{t("setup.libraries.access")}</h3>
          {checked.runsAs && (
            <p>
              {t("library.access.runs_as", {
                // ids as the system writes them (no grouping, Latin digits)
                uid: String(checked.runsAs.uid),
                gid: String(checked.runsAs.gid),
              })}
            </p>
          )}
          <ul className="mkt-setup__roots">
            {checked.roots.map((r) => {
              const fix = fixText(r.fix, t);
              return (
                <li key={r.path}>
                  <bdi dir="ltr">{r.path}</bdi>
                  {": "}
                  <strong>{t(accessKey(r.access, !!r.partial))}</strong>
                  {r.partial && r.access === "ro" && <> · {t("library.access.partial")}</>}
                  {r.mount_read_only && (
                    <p className="mkt-setup__note">{t("library.access.mount_ro")}</p>
                  )}
                  {fix && <p className="mkt-setup__note">{fix}</p>}
                </li>
              );
            })}
          </ul>
          <p className="mkt-setup__note">{t("setup.libraries.accessNote")}</p>
          <div className="mkt-setup__actions">
            <Button variant="secondary" onClick={() => setChecked(null)}>
              {t("common.edit")}
            </Button>
            <Button onClick={afterAccess}>{t("setup.next")}</Button>
          </div>
        </div>
      </Frame>
    );
  }
  return (
    <Frame title={t("setup.libraries.title")} step={step} error={s.formError} onBack={back}>
      <form className="mkt-setup__form" onSubmit={submit}>
        <p>{t("setup.libraries.intro")}</p>
        <label className="mk-field__label" htmlFor="mkt-setup-roots">
          {t("setup.libraries.roots")}
        </label>
        <textarea
          id="mkt-setup-roots"
          className="mk-control"
          dir="ltr"
          rows={3}
          placeholder={examples.roots}
          value={roots}
          onChange={(e) => setRoots(e.target.value)}
          aria-invalid={s.fieldError("roots") ? true : undefined}
          required
        />
        {s.fieldError("roots") && (
          <p className="mkt-setup__warn" role="alert">
            {s.fieldError("roots")}
          </p>
        )}
        <label className="mk-field__label" htmlFor="mkt-setup-map">
          {t("setup.libraries.map")}
        </label>
        <p className="mkt-setup__note">{t("setup.libraries.mapNote")}</p>
        <textarea
          id="mkt-setup-map"
          className="mk-control"
          dir="ltr"
          rows={2}
          placeholder={examples.map}
          value={map}
          onChange={(e) => setMap(e.target.value)}
          aria-invalid={mapError || undefined}
        />
        {mapError && (
          <p className="mkt-setup__warn" role="alert">
            {t("setup.libraries.mapBad")}
          </p>
        )}
        <div className="mkt-setup__actions">
          <Button type="submit" loading={s.busy}>
            {t("setup.next")}
          </Button>
        </div>
      </form>
    </Frame>
  );
}

interface BundleOption {
  id: "full" | "core" | "worker" | "custom";
  enables: { id: string; title_key: string; kind: string }[];
  download_bytes: number;
  disk_bytes: number;
  runs: boolean;
  warnings: CheckNote[];
  needs_models: boolean;
  needs_llm: boolean;
}

interface BundleCheck {
  bundles: BundleOption[];
  /** the payload's flavour: a Core app preselects Core */
  preselected: string;
  ram_bytes: number;
  chosen?: { bundle: string; base?: string; enable?: string[] };
}

interface BundleResult {
  bundle: string;
  enabled: string[];
  download_bytes: number;
  needs_models: boolean;
  needs_llm: boolean;
}

/** "Choose what to run" (Epic 51 story 51.17): Full, Core, Worker machine or Custom.
 * The choice decides the first desired state, the venv's extras and whether the models
 * and the language model are downloaded; Settings → Components changes it later. */
function Bundle({
  api,
  step,
  platform,
  back,
  chosen,
}: StepProps & { chosen: (needs: BundleNeeds) => void }) {
  const { t } = useI18n();
  const words = platformWords(t, platform);
  const [res, setRes] = useState<BundleCheck | null>(null);
  const [error, setError] = useState<StepError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [pick, setPick] = useState<BundleOption["id"]>("full");
  const [ticks, setTicks] = useState<Set<string>>(new Set());
  const s = useStep(api);
  useEffect(() => {
    let alive = true;
    setError(null);
    api
      .runStep<BundleCheck>("bundle", { check_only: true })
      .then((r) => {
        if (!alive) return;
        setRes(r);
        const before = r.chosen?.bundle;
        const known = r.bundles.some((b) => b.id === before);
        setPick(
          (known ? before : r.preselected === "core" ? "core" : "full") as BundleOption["id"]
        );
        if (r.chosen?.enable) setTicks(new Set(r.chosen.enable));
      })
      .catch((e) => alive && setError(asError(e)));
    return () => {
      alive = false;
    };
  }, [api, attempt]);
  const byId = (id: string) => res?.bundles.find((b) => b.id === id);
  // Custom's ticks: what Full adds to Core (assets come with what needs them)
  const coreIds = new Set((byId("core")?.enables ?? []).map((e) => e.id));
  const extras = (byId("full")?.enables ?? []).filter(
    (e) => !coreIds.has(e.id) && e.kind !== "asset"
  );
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const input =
      pick === "custom" ? { bundle: "custom", base: "core", enable: [...ticks] } : { bundle: pick };
    const r = await s.run<BundleResult>("bundle", input);
    if (r) chosen({ models: r.needs_models, llm: r.needs_llm });
  };
  return (
    <Frame
      title={t("setup.bundle.title")}
      step={step}
      error={error ?? s.formError}
      onBack={back}
      next={
        error ? (
          <Button type="button" onClick={() => setAttempt((n) => n + 1)}>
            {t("common.retry")}
          </Button>
        ) : undefined
      }
    >
      {!res && !error && <p role="status">{t("setup.bundle.checking", words)}</p>}
      {res && (
        <form className="mkt-setup__form" onSubmit={submit}>
          <p>{t("setup.bundle.intro")}</p>
          <RadioGroup legend={t("setup.bundle.title")} name="mkt-setup-bundle">
            {res.bundles.map((b) => (
              <div key={b.id} className="mkt-setup__option">
                <Radio
                  name="mkt-setup-bundle"
                  value={b.id}
                  checked={pick === b.id}
                  onChange={() => setPick(b.id)}
                  label={t(`setup.bundle.${b.id}`)}
                />
                <p className="mkt-setup__note">
                  {t("setup.bundle.download", { size: formatBytes(b.download_bytes) })}
                </p>
                {pick === b.id &&
                  b.warnings.map((n) => (
                    <p key={n.code} className="mkt-setup__warn">
                      {n.code === "low_memory"
                        ? t("setup.bundle.lowMemory", { ram: formatBytes(res.ram_bytes) })
                        : n.message}
                    </p>
                  ))}
              </div>
            ))}
          </RadioGroup>
          {pick === "custom" && (
            <fieldset className="mkt-setup__ticks">
              <legend>{t("setup.bundle.customIntro")}</legend>
              {extras.map((e) => (
                <Checkbox
                  key={e.id}
                  label={t(e.title_key)}
                  checked={ticks.has(e.id)}
                  onChange={(ev) => {
                    const next = new Set(ticks);
                    if (ev.target.checked) next.add(e.id);
                    else next.delete(e.id);
                    setTicks(next);
                  }}
                />
              ))}
              {s.fieldError("enable") && (
                <p className="mkt-setup__warn" role="alert">
                  {s.fieldError("enable")}
                </p>
              )}
            </fieldset>
          )}
          <div className="mkt-setup__actions">
            <Button type="submit" loading={s.busy}>
              {t("setup.next")}
            </Button>
          </div>
        </form>
      )}
    </Frame>
  );
}

function Models({
  api,
  step,
  platform,
  next,
  back,
  secondListen,
}: StepProps & { secondListen?: boolean }) {
  // false: this machine does not run the second listen, so its gated model needs no
  // Hugging Face sign-in (Whisper and the search model need none either)
  const signIn = secondListen !== false;
  const { t } = useI18n();
  const words = platformWords(t, platform);
  const [source, setSource] = useState<"huggingface" | "nas">("huggingface");
  const [token, setToken] = useState("");
  const [path, setPath] = useState("");
  const s = useStep(api);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const input = source === "huggingface" ? { source, hf_token: token } : { source, path };
    if (await s.run("models", input)) {
      setToken("");
      next();
    }
  };
  return (
    <Frame
      title={t("setup.models.title")}
      step={step}
      error={s.formError}
      onBack={s.busy ? undefined : back}
    >
      <form className="mkt-setup__form" onSubmit={submit}>
        <p>{t("setup.models.intro", words)}</p>
        <fieldset className="mkt-setup__radios" disabled={s.busy}>
          <legend className="mk-field__label">{t("setup.models.source")}</legend>
          <label>
            <input
              type="radio"
              name="source"
              checked={source === "huggingface"}
              onChange={() => setSource("huggingface")}
            />{" "}
            {t("setup.models.hf")}
          </label>
          <label>
            <input
              type="radio"
              name="source"
              checked={source === "nas"}
              onChange={() => setSource("nas")}
            />{" "}
            {t("setup.models.nas")}
          </label>
        </fieldset>
        {source === "huggingface" && !signIn ? (
          <p className="mkt-setup__note">{t("setup.models.hfNoSignIn", words)}</p>
        ) : source === "huggingface" ? (
          <>
            <p className="mkt-setup__note">
              {t("setup.models.hfNote")}{" "}
              <button
                type="button"
                className="mkt-setup__link"
                onClick={() => void api.openExternal(HF_TOKENS_URL)}
              >
                {t("setup.models.hfGetToken")}
              </button>
            </p>
            <Input
              label={t("setup.models.hfToken")}
              type="password"
              autoComplete="off"
              dir="ltr"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              error={s.fieldError("hf_token")}
              disabled={s.busy}
              required
            />
          </>
        ) : (
          <Input
            label={t("setup.models.nasPath")}
            dir="ltr"
            placeholder={EXAMPLE_PATHS[platform].nas}
            value={path}
            onChange={(e) => setPath(e.target.value)}
            error={s.fieldError("path")}
            disabled={s.busy}
            required
          />
        )}
        {s.busy && <Progress p={s.progress} label={t("setup.models.downloading")} />}
        <div className="mkt-setup__actions">
          <Button type="submit" loading={s.busy}>
            {t("setup.next")}
          </Button>
        </div>
      </form>
    </Frame>
  );
}

interface Pin {
  pin_id: number;
  code: string;
  link_url: string;
}

function Plex({ api, step, next, back }: StepProps) {
  const { t } = useI18n();
  const [pin, setPin] = useState<Pin | null>(null);
  const [pollError, setPollError] = useState<StepError | null>(null);
  const s = useStep(api);
  const nextRef = useRef(next);
  nextRef.current = next;

  useEffect(() => {
    if (!pin) return;
    // one poll at a time: the next waits PLEX_POLL_MS after this one settles,
    // so a slow plex.tv never stacks up step processes
    let alive = true;
    let timer: ReturnType<typeof setTimeout>;
    const poll = () => {
      api
        .runStep<{ linked: boolean }>("plex", { action: "poll", pin_id: pin.pin_id })
        .then((r) => {
          if (!alive) return;
          if (r.linked) nextRef.current();
          else timer = setTimeout(poll, PLEX_POLL_MS);
        })
        .catch((e) => {
          if (!alive) return;
          setPin(null);
          setPollError(asError(e));
        });
    };
    timer = setTimeout(poll, PLEX_POLL_MS);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [api, pin]);

  const start = async () => {
    setPollError(null);
    const p = await s.run<Pin>("plex", { action: "pin" });
    if (p) {
      setPin(p);
      void api.openExternal(p.link_url);
    }
  };
  const skip = async () => {
    if (await s.run("plex", { action: "skip" })) next();
  };
  return (
    <Frame
      title={t("setup.plex.title")}
      step={step}
      error={s.formError ?? pollError}
      onBack={back}
      next={
        <Button type="button" variant="secondary" onClick={() => void skip()} disabled={s.busy}>
          {t("setup.plex.skip")}
        </Button>
      }
    >
      <p>{t("setup.plex.intro")}</p>
      {pin ? (
        <div className="mkt-setup__pin" role="status">
          <p>{t("setup.plex.enterCode", { url: pin.link_url })}</p>
          <p className="mkt-setup__code" dir="ltr">
            {pin.code}
          </p>
          <p className="mkt-setup__note">{t("setup.plex.waiting")}</p>
        </div>
      ) : (
        <Button type="button" onClick={() => void start()} loading={s.busy}>
          {t("setup.plex.signIn")}
        </Button>
      )}
    </Frame>
  );
}

/** What macOS keeps until the user allows it, before the server first starts:
 * each item's why, state, its System Settings pane and the steps, checked again
 * when the window comes back. Nothing to show (not a Mac, an older shell): the
 * screen passes the user on. */
function Permissions({
  step,
  next,
  back,
  pass,
  permissions,
}: StepProps & { permissions: PermissionsApi; pass: () => void }) {
  const { t } = useI18n();
  const { report, failed, refresh } = usePermissions(permissions);
  const passRef = useRef(pass);
  passRef.current = pass;
  const empty = failed || (report !== null && report.items.length === 0);
  useEffect(() => {
    if (empty) passRef.current();
  }, [empty]);
  if (!report || empty) return null;
  return (
    <Frame
      title={t("perm.title")}
      step={step}
      onBack={back}
      next={
        <Button
          type="button"
          onClick={() => {
            // shown: the reminder later says only what is still off
            permissions.markSeen().catch(() => {});
            next();
          }}
        >
          {t("setup.next")}
        </Button>
      }
    >
      <PermissionList report={report} api={permissions} onRecheck={refresh} />
      <p className="mkt-setup__note">{t("perm.setupLater")}</p>
    </Frame>
  );
}

/** The background item the OS turned off: on a Mac the user turns it on in
 * System Settings and comes back; elsewhere the app turns its sign-in task on. */
function Approval({
  api,
  step,
  platform,
  done,
}: {
  api: SetupApi;
  step?: number;
  platform: Platform;
  done: () => void;
}) {
  const { t } = useI18n();
  const mac = platform === "macos";
  const turnOn = () =>
    void api.openLoginItems().then(() => {
      if (!mac) done();
    });
  return (
    <Frame
      title={t("setup.install.approvalTitle")}
      step={step}
      next={
        <>
          <Button type="button" variant={mac ? "secondary" : "primary"} onClick={turnOn}>
            {t(`setup.install.openLoginItems.${platform}`)}
          </Button>
          {mac && (
            <Button type="button" onClick={done}>
              {t("setup.install.approved")}
            </Button>
          )}
        </>
      }
    >
      <p>{t(`setup.install.approval.${platform}`)}</p>
    </Frame>
  );
}

function Install({
  api,
  step,
  platform,
  next,
  back,
  needs = ALL_NEEDS,
}: StepProps & { needs?: BundleNeeds }) {
  const { t } = useI18n();
  const [phase, setPhase] = useState<"venv" | "models" | "llm" | "finish" | "approval" | "failed">(
    "venv"
  );
  const [progress, setProgress] = useState<StepProgress | null>(null);
  const [error, setError] = useState<StepError | null>(null);
  const [attempt, setAttempt] = useState(0);
  // The venv build runs for minutes and must run once per attempt, also
  // under StrictMode's double effect: `ran` guards the start, `mounted`
  // (not a per-effect flag) decides whether results still land.
  const ran = useRef(-1);
  const mounted = useRef(true);
  const nextRef = useRef(next);
  nextRef.current = next;
  const needsRef = useRef(needs);
  needsRef.current = needs;
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (ran.current === attempt) return;
    ran.current = attempt;
    setError(null);
    (async () => {
      try {
        setPhase("venv");
        await api.runStep("venv", {}, (p) => mounted.current && setProgress(p));
        if (!mounted.current) return;
        // the models the workers load, with the venv's own download (it resumes);
        // a bundle with no model (Core) downloads none
        if (needsRef.current.models) {
          setPhase("models");
          setProgress(null);
          await api.runStep(
            "models",
            { action: "download" },
            (p) => mounted.current && setProgress(p)
          );
        }
        // The language model of the LLM stages (about 5 GB). Only too little disk
        // stops setup: any other failure (no network, no bundled server) leaves it
        // to the server, which downloads a missing model in the background.
        if (needsRef.current.llm) {
          setPhase("llm");
          setProgress(null);
          try {
            await api.runStep("llm", {}, (p) => mounted.current && setProgress(p));
          } catch (e) {
            if (asError(e).code === "disk_full") throw e;
          }
        }
        if (!mounted.current) return;
        setPhase("finish");
        setProgress(null);
        const done = await api.runStep<{ web_url: string; supervisor_url?: string }>("finish", {});
        const item = await api.finishSetup(done.web_url, done.supervisor_url);
        if (!mounted.current) return;
        if (item === "requires_approval") setPhase("approval");
        else nextRef.current();
      } catch (e) {
        if (!mounted.current) return;
        setPhase("failed");
        setError(asError(e));
      }
    })();
  }, [api, attempt]);

  if (phase === "approval")
    return <Approval api={api} step={step} platform={platform} done={next} />;
  const label =
    phase === "finish"
      ? t("setup.install.finishing")
      : phase === "models"
        ? t("setup.install.models")
        : phase === "llm"
          ? t("setup.install.llm")
          : t("setup.install.venv");
  return (
    <Frame
      title={t("setup.install.title")}
      step={step}
      error={error}
      onBack={phase === "failed" ? back : undefined}
      next={
        phase === "failed" ? (
          <Button type="button" onClick={() => setAttempt((n) => n + 1)}>
            {t("common.retry")}
          </Button>
        ) : undefined
      }
    >
      <p>{label}</p>
      {phase !== "failed" && <Progress p={progress} label={label} />}
    </Frame>
  );
}

type MovePhase = "moving" | "models" | "signin" | "llm" | "finish" | "approval" | "failed";

/** Moving the Maktaba this PC runs into the app (Epic 38 story 38.13,
 * move-an-install.md): its plan, then the move with progress, the models
 * download (a Hugging Face sign-in when the move brought none), and the
 * app's server started with what was carried. The server finishes the move
 * itself once it ran healthy (the old task is removed then). */
function Move({
  api,
  platform,
  source,
  back,
  restored,
  done,
}: {
  api: SetupApi;
  platform: Platform;
  source: string;
  back: () => void;
  /** the old install runs again (the move undone): back to the welcome screen */
  restored: () => void;
  done: () => void;
}) {
  const { t } = useI18n();
  const words = platformWords(t, platform);
  const [plan, setPlan] = useState<AdoptPlan | null>(null);
  const [phase, setPhase] = useState<MovePhase | null>(null);
  const [progress, setProgress] = useState<StepProgress | null>(null);
  const [error, setError] = useState<StepError | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [restoring, setRestoring] = useState(false);
  // where a failed run goes on from: the move itself is safe to run again
  const resume = useRef<"move" | "models">("move");
  const urls = useRef<{ web_url: string; supervisor_url?: string } | null>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    let alive = true;
    setError(null);
    api
      .runStep<AdoptPlan>("adopt", { action: "plan", source })
      .then((p) => alive && setPlan(p))
      .catch((e) => alive && setError(asError(e)));
    return () => {
      alive = false;
    };
  }, [api, source, attempt]);

  const onProgress = (p: StepProgress) => mounted.current && setProgress(p);
  const run = async (from: "move" | "models") => {
    setError(null);
    resume.current = from;
    try {
      if (from === "move") {
        setPhase("moving");
        setProgress(null);
        urls.current = await api.runStep<{ web_url: string; supervisor_url?: string }>(
          "adopt",
          { action: "move", source },
          onProgress
        );
        if (!mounted.current) return;
        resume.current = "models";
      }
      setPhase("models");
      setProgress(null);
      try {
        await api.runStep("models", { action: "download" }, onProgress);
      } catch (e) {
        if (asError(e).code !== "hf_gated") throw e;
        if (mounted.current) setPhase("signin");
        return;
      }
      if (!mounted.current) return;
      // the language model, as a fresh install gets it: only too little disk
      // stops here, the server downloads a missing one itself
      setPhase("llm");
      setProgress(null);
      try {
        await api.runStep("llm", {}, onProgress);
      } catch (e) {
        if (asError(e).code === "disk_full") throw e;
      }
      if (!mounted.current) return;
      setPhase("finish");
      setProgress(null);
      const u = urls.current;
      if (!u) throw new Error("the move gave no server address");
      const item: LoginItem = await api.finishSetup(u.web_url, u.supervisor_url);
      if (!mounted.current) return;
      if (item === "requires_approval") setPhase("approval");
      else done();
    } catch (e) {
      if (!mounted.current) return;
      setPhase("failed");
      setError(asError(e));
    }
  };

  if (phase === "signin") {
    return <Models api={api} platform={platform} next={() => void run("models")} back={back} />;
  }
  if (phase === "approval") return <Approval api={api} platform={platform} done={done} />;
  // the old install back as it was before the move: its task on again and run
  const restore = () => {
    setRestoring(true);
    api
      .runStep("adopt", { action: "undo" })
      .then(() => mounted.current && restored())
      .catch((e) => mounted.current && setError(asError(e)))
      .finally(() => mounted.current && setRestoring(false));
  };
  if (phase) {
    const label =
      phase === "models"
        ? t("setup.install.models")
        : phase === "llm"
          ? t("setup.install.llm")
          : phase === "finish"
            ? t("setup.move.starting")
            : t("setup.move.moving");
    // the line under the bar in the app's words, by the step's stage (the
    // venv bootstrap's and the downloads' own lines are English)
    const shown = progress && {
      ...progress,
      message: codedText(t, "setup.move.progress", progress.stage, undefined, words, ""),
    };
    return (
      <Frame
        title={t("setup.move.moving")}
        error={error}
        next={
          phase === "failed" ? (
            <>
              <Button type="button" variant="secondary" loading={restoring} onClick={restore}>
                {t("setup.move.restore")}
              </Button>
              <Button type="button" onClick={() => void run(resume.current)}>
                {t("common.retry")}
              </Button>
            </>
          ) : undefined
        }
      >
        {phase !== "failed" && <Progress p={shown} label={label} />}
        {phase === "failed" && <p className="mkt-setup__note">{t("setup.move.restoreNote")}</p>}
      </Frame>
    );
  }

  const src = plan?.source;
  const role =
    src?.kind === "service"
      ? t("setup.move.roleService")
      : src?.db === "node"
        ? t("setup.move.roleNode", { home: src.home ?? "" })
        : src?.db === "sqlite"
          ? t("setup.move.roleSqlite")
          : t("setup.move.rolePostgres", { where: src?.db_where ?? "" });
  const ports = src?.ports
    ? ["web", "api", "stream"]
        .filter((k) => src.ports?.[k])
        .map((k) => `${k} ${src.ports?.[k]}`)
        .join(", ")
    : "";
  return (
    <Frame
      title={t("setup.move.title")}
      error={error}
      onBack={back}
      next={
        error && !plan ? (
          <Button type="button" onClick={() => setAttempt((n) => n + 1)}>
            {t("common.retry")}
          </Button>
        ) : (
          <Button
            type="button"
            onClick={() => void run("move")}
            disabled={!plan || plan.problems.length > 0}
          >
            {t("setup.move.go")}
          </Button>
        )
      }
    >
      {!plan && !error && <p role="status">{t("setup.move.reading", words)}</p>}
      {plan && src && (
        <>
          <p>{t("setup.move.intro", words)}</p>
          <dl className="mkt-setup__facts">
            <dt>{t("setup.move.what")}</dt>
            <dd dir="ltr">{sourceName(t, src)}</dd>
            <dt>{t("setup.move.folder")}</dt>
            <dd dir="ltr">{src.dir}</dd>
            <dt>{t("setup.move.role")}</dt>
            <dd>{role}</dd>
            {ports && (
              <>
                <dt>{t("setup.move.ports")}</dt>
                <dd dir="ltr">{ports}</dd>
              </>
            )}
          </dl>
          {plan.items.length > 0 && (
            <>
              <h2>{t("setup.move.copied", { size: formatBytes(plan.need) })}</h2>
              <ul className="mkt-setup__list">
                {plan.items.map((it) => (
                  <li key={it.to}>
                    {codedText(t, "setup.move.item", it.code, it.params, words, it.what)}{" "}
                    <span className="mkt-setup__note" dir="ltr">
                      {formatBytes(it.size)}
                    </span>
                  </li>
                ))}
              </ul>
            </>
          )}
          {plan.carried.length > 0 && (
            <p className="mkt-setup__note">
              {t("setup.move.carried", {
                list: plan.carried
                  .map((n) => codedText(t, "setup.move.carry", n.code, n.params, words, n.message))
                  .join(", "),
              })}
            </p>
          )}
          {plan.not_carried.map((n, i) => (
            <p key={`${n.code}-${i}`} className="mkt-setup__warn">
              {t("setup.move.notCarried", {
                what: codedText(t, "setup.move.nocarry", n.code, n.params, words, n.message),
              })}
            </p>
          ))}
          {plan.warnings.map((n, i) => (
            <p key={findingKey(n, i)} className="mkt-setup__warn">
              {codedText(t, "setup.move.note", n.code, n.params, words, n.message)}
            </p>
          ))}
          {plan.problems.map((n, i) => (
            <p key={findingKey(n, i)} className="mkt-setup__warn" role="alert">
              {codedText(t, "setup.move.note", n.code, n.params, words, n.message)}
            </p>
          ))}
          <p className="mkt-setup__note">{t("setup.move.kept")}</p>
        </>
      )}
    </Frame>
  );
}
