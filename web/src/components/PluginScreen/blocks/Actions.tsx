// The actions block (story 62.04): up to 8 buttons, each running an action, going to
// another screen, or opening Fix everywhere (the `fix` button) for a corrected line. A
// button shows its key; the screen's keys run it (useScreenKeys).
import { useI18n } from "../../../lib/i18n";
import { Kbd, useScreen } from "../context";
import { capsOf } from "../useScreenKeys";
import type { ActionsBlock, Button, Row } from "../types";

const TONE: Record<string, string> = {
  primary: "mkt-btn mkt-btn--primary",
  danger: "mkt-btn mkt-btn--danger",
  neutral: "mkt-btn mkt-btn--secondary",
};

/** One button of a screen, a row's when `row` is given. */
export function ButtonView({ button, id, row }: { button: Button; id: string; row?: Row }) {
  const { word, busy, run, bind } = useScreen();
  const { t } = useI18n();
  // Fix everywhere needs a change to fix
  const nothingToFix = !!button.fix && (bind.changed?.[button.fix.line]?.length ?? 0) === 0;
  const caps = button.key ? capsOf(button.key) : "";
  return (
    <button
      type="button"
      className={TONE[button.tone ?? (button.fix ? "primary" : "neutral")]}
      data-button={id}
      disabled={busy || nothingToFix}
      aria-keyshortcuts={caps ? caps.replace("Ctrl", "Control") : undefined}
      title={nothingToFix ? t("pluginScreen.fix.needsChange") : undefined}
      onClick={() => run(button, id, row)}
    >
      {word(button.label)}
      {caps && (
        <>
          {" "}
          <Kbd caps={caps} />
        </>
      )}
    </button>
  );
}

export function Actions({ block }: { block: ActionsBlock }) {
  const { t } = useI18n();
  return (
    <div
      className="mkt-pscreen-actions"
      role="group"
      aria-label={t("pluginScreen.actions.label")}
      data-block={block.id}
    >
      {block.buttons.slice(0, 8).map((b, i) => (
        <ButtonView key={i} button={b} id={`${block.id}:${i}`} />
      ))}
    </div>
  );
}
