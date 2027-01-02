// The channel source and order outside the schedule grid.
import { Input } from "@ds/components/Input/Input";
import { Select } from "@ds/components/Select/Select";
import { Toggle } from "@ds/components/Choice/Toggle";
import { useI18n } from "../../../lib/i18n";
import type { ChannelMode } from "../../../lib/channels";
import type { LibraryOption } from "../../../lib/libraryAdminApi";
import { FilterFields, SourceFields } from "./SourceFields";
import { filterProblem, sourceProblem, type SlotSource, type VideoFilter } from "./schedule";

function ruleSource(mode: ChannelMode, config: Record<string, unknown>): SlotSource {
  const src = config.source as SlotSource | undefined;
  if (src?.type) return src;
  if (src?.library_id) return { ...src, type: "library" };
  if (mode === "marathon" || config.series_id)
    return {
      type: "series",
      series_id: config.series_id as string,
      name: config.series_name as string,
    };
  return { type: config.filter ? "filter" : "default" };
}

export function RuleSection({
  mode,
  config,
  setConfig,
  libraries,
  libraryId,
}: {
  mode: ChannelMode;
  config: Record<string, unknown>;
  setConfig: (key: string, value: unknown) => void;
  libraries: LibraryOption[];
  libraryId?: string | null;
}) {
  const { t } = useI18n();
  const str = (k: string) => (typeof config[k] === "string" ? (config[k] as string) : "");
  if (mode === "smart_mix") {
    return (
      <fieldset className="mkt-rule">
        <legend>{t("channels.rule.smartMix")}</legend>
        <Input
          label={t("channels.rule.daypart")}
          value={str("daypart_profile")}
          onChange={(e) => setConfig("daypart_profile", e.target.value)}
        />
        <p className="mkt-muted">{t("channels.rule.smartMixFallback")}</p>
      </fieldset>
    );
  }
  const marathon = mode === "marathon";
  const source = ruleSource(mode, config);
  const choices = marathon
    ? ["series", "library", "collection", "videos"]
    : ["default", "collection", "filter", "series", "library", "videos"];
  const problem = ruleProblem(mode, config);
  function choose(type: string) {
    setConfig("series_id", undefined);
    setConfig("series_name", undefined);
    setConfig("filter", type === "filter" ? {} : undefined);
    const implicit = type === "default" || type === "filter" || (type === "series" && marathon);
    setConfig("source", implicit ? undefined : { type });
    if (marathon) setConfig("order", type === "series" ? "aired" : "manual");
  }
  function pick(next: SlotSource) {
    if (next.type === "series" && marathon) {
      setConfig("source", undefined);
      setConfig("series_id", next.series_id);
      setConfig("series_name", next.name);
    } else setConfig("source", next);
  }
  return (
    <fieldset className="mkt-rule">
      <legend>{t(marathon ? "channels.rule.marathon" : "channels.rule.shuffle")}</legend>
      <Select
        label={t("channels.slot.plays")}
        value={source.type}
        onChange={(e) => choose(e.target.value)}
        options={choices.map((value) => ({
          value,
          label: t(
            value === "default" ? "channels.source.default" : `channels.source.kind.${value}`
          ),
        }))}
      />
      {source.type === "default" ? (
        <p className="mkt-muted">{t("channels.rule.shuffleHint")}</p>
      ) : source.type === "filter" ? (
        <FilterFields
          filter={(config.filter as VideoFilter) ?? {}}
          libraries={libraries}
          defaultLibrary={libraryId}
          onChange={(f) => setConfig("filter", f)}
        />
      ) : (
        <SourceFields source={source} libraries={libraries} onChange={pick} />
      )}
      {problem && <p className="mkt-form__warn">{t(problem)}</p>}
      {marathon && (
        <>
          <Select
            label={t("channels.rule.order")}
            value={str("order") || (source.type === "series" ? "aired" : "manual")}
            options={["manual", "aired", "dvd", "release", "filename", "shuffle", "newest"].map(
              (value) => ({ value, label: t(`channels.rule.order.${value}`) })
            )}
            onChange={(e) => setConfig("order", e.target.value)}
          />
          <Toggle
            checked={config.loop !== false}
            onChange={(e) => setConfig("loop", e.target.checked)}
            label={t("channels.rule.loop")}
          />
        </>
      )}
    </fieldset>
  );
}

/** What blocks saving the rule, as an i18n key (null: fine). */
export function ruleProblem(mode: ChannelMode, config: Record<string, unknown>): string | null {
  if (mode === "schedule" && !(Array.isArray(config.slots) && config.slots.length > 0))
    return "channels.grid.empty";
  if (mode !== "marathon" && mode !== "shuffle") return null;
  const src = ruleSource(mode, config);
  if (
    mode === "marathon" &&
    !["series", "collection", "library", "videos"].includes(src.type ?? "")
  )
    return "channels.rule.pickSource";
  if (src.type === "series" && !src.series_id) return "channels.rule.pickSeries";
  if (src.type === "filter") return filterProblem(config.filter as VideoFilter);
  return sourceProblem(src);
}
