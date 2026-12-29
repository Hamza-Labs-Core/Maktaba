// The small marks of the navigation: a count of what waits, and the update and health dots
// (stories 28.6, 53.11, 57). A dot is drawn for the eye; the link that carries it is
// described by the hidden line of DotNotes.
import { useI18n } from "../../lib/i18n";
import { useShellNav, type Dot } from "../../nav/ShellNav";
import { ERRORS_PATH, FAMILY_PATH } from "../../nav/entries";

const NOTE: Record<Dot, string> = {
  update: "mkt-shell-update-badge",
  health: "mkt-shell-health-badge",
};

/** The aria-describedby of what carries a dot. */
export const dotNote = (dot: Dot | null) => (dot ? NOTE[dot] : undefined);

export function NavDot({ dot }: { dot: Dot | null }) {
  if (!dot) return null;
  return (
    <span
      className={`mkt-nav-dot mkt-nav-dot--${dot}`}
      aria-hidden="true"
      data-testid={`${dot}-badge`}
    />
  );
}

/** What the dots mean, for a screen reader; once in the page, by the shell. */
export function DotNotes() {
  const { t } = useI18n();
  const { hasUpdate, healthDown } = useShellNav();
  return (
    <>
      {hasUpdate && (
        <span id={NOTE.update} hidden>
          {t("update.badge")}
        </span>
      )}
      {healthDown && (
        <span id={NOTE.health} hidden>
          {t("health.navDown")}
        </span>
      )}
    </>
  );
}

/** A count pill, nothing at zero. `to`: the entry it counts for; none for a sum. */
export function NavCount({ count, to }: { count: number; to?: string }) {
  const { t, n } = useI18n();
  if (count <= 0) return null;
  const said =
    to === FAMILY_PATH
      ? "family.requests.waiting"
      : to === ERRORS_PATH
        ? "nav.admin.errorsNew"
        : "nav.waiting";
  const id =
    to === FAMILY_PATH ? "family-count" : to === ERRORS_PATH ? "errors-count" : "sum-count";
  return (
    <span
      className="mkt-nav-count"
      data-testid={id}
      role="img"
      aria-label={t(said, { count: n(count) })}
    >
      {count > 99 ? `${n(99)}+` : n(count)}
    </span>
  );
}
