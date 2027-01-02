import { useEffect, useId, useState } from "react";
import { Button } from "@ds/components/Button/Button";
import { Input } from "@ds/components/Input/Input";
import { Select } from "@ds/components/Select/Select";
import { useI18n } from "../../../lib/i18n";
import type { LibraryOption } from "../../../lib/libraryAdminApi";
import { EMPTY_FACETS, fetchFacets } from "../../../lib/me";
import { moveItem } from "./ChannelList";
import { SourceSearch, useDuration } from "./pickers";
import {
  sourceId,
  videoPicks,
  type SlotSource,
  type VideoPick,
  type VideoFilter,
} from "./schedule";

export function LibrarySelect({
  libraries,
  value,
  onChange,
  channel = false,
  fallback,
}: {
  libraries: LibraryOption[];
  value?: string | null;
  onChange: (id: string) => void;
  channel?: boolean;
  fallback?: string | null;
}) {
  const { t } = useI18n();
  return (
    <Select
      label={t(channel ? "channels.field.library" : "channels.filter.library")}
      description={channel ? t("channels.field.libraryHint") : undefined}
      value={value ?? ""}
      options={[
        { value: "", label: t(fallback ? "channels.source.default" : "channels.library.all") },
        ...(value && !libraries.some((l) => l.id === value) ? [{ value, label: value }] : []),
        ...libraries.map((l) => ({ value: l.id, label: l.name })),
      ]}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}

export function FilterFields({
  filter,
  libraries,
  defaultLibrary,
  onChange,
}: {
  filter: VideoFilter;
  libraries: LibraryOption[];
  defaultLibrary?: string | null;
  onChange: (f: VideoFilter) => void;
}) {
  const { t } = useI18n();
  const id = useId();
  const [facets, setFacets] = useState(EMPTY_FACETS);
  const library = filter.library_id || defaultLibrary || undefined;
  useEffect(() => {
    let active = true;
    setFacets(EMPTY_FACETS);
    fetchFacets(library)
      .then((data) => {
        if (active) setFacets(data);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [library]);

  function update(key: keyof VideoFilter, value: string) {
    const next = { ...filter };
    if (key === "topic") delete next.tag;
    if (!value) delete next[key];
    else if (key === "min_minutes" || key === "max_minutes") next[key] = Number(value);
    else next[key] = value;
    onChange(next);
  }

  const choices = {
    speaker: facets.speakers.map((s) => s.name),
    language: facets.languages.map((l) => l.code),
    topic: facets.tags.map((t) => t.name),
  };
  return (
    <>
      <LibrarySelect
        libraries={libraries}
        value={filter.library_id}
        fallback={defaultLibrary}
        onChange={(v) => update("library_id", v)}
      />
      <div className="mkt-cb-row">
        {(["speaker", "language", "topic"] as const).map((key) => (
          <div key={key}>
            <Input
              label={t(`channels.filter.${key}`)}
              list={id + key}
              value={filter[key] ?? (key === "topic" ? filter.tag : "") ?? ""}
              onChange={(e) => update(key, e.target.value)}
            />
            <datalist id={id + key}>
              {choices[key].map((v) => (
                <option key={v} value={v} />
              ))}
            </datalist>
          </div>
        ))}
      </div>
      <div className="mkt-cb-row">
        {(["min_minutes", "max_minutes"] as const).map((key) => (
          <Input
            key={key}
            label={t(`channels.filter.${key}`)}
            type="number"
            min={0}
            step="any"
            value={filter[key] ?? ""}
            onChange={(e) => update(key, e.target.value)}
          />
        ))}
      </div>
    </>
  );
}

function VideoLineup({
  source,
  onChange,
}: {
  source: SlotSource;
  onChange: (src: SlotSource) => void;
}) {
  const { t, n } = useI18n();
  const duration = useDuration();
  const picks = videoPicks(source);
  function write(items: VideoPick[]) {
    onChange({ ...source, video_ids: items.map((item) => item.id), items });
  }
  return (
    <>
      <SourceSearch
        kind="video"
        label={t("channels.source.search.video")}
        onPick={({ id, name, duration_ms }) => write([...picks, { id, name, duration_ms }])}
      />
      <ol className="mkt-cb-lineup" aria-label={t("channels.source.lineup")}>
        {picks.map((item, i) => (
          <li key={i}>
            <div
              className="mkt-cb-lineup__row"
              role="group"
              aria-label={`${n(i + 1)} · ${item.name}`}
            >
              <span>
                <bdi>{item.name}</bdi>
                {item.duration_ms > 0 && <small> · {duration(item.duration_ms)}</small>}
              </span>
              <Button
                size="sm"
                variant="ghost"
                disabled={i === 0}
                onClick={() => write(moveItem(picks, i, i - 1))}
              >
                {t("channels.moveUp")}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                disabled={i === picks.length - 1}
                onClick={() => write(moveItem(picks, i, i + 1))}
              >
                {t("channels.moveDown")}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => write(picks.filter((_, j) => i !== j))}
              >
                {t("channels.live.remove")}
              </Button>
            </div>
          </li>
        ))}
      </ol>
    </>
  );
}

export function SourceFields({
  source,
  libraries,
  onChange,
}: {
  source: SlotSource;
  libraries: LibraryOption[];
  onChange: (source: SlotSource) => void;
}) {
  const { t } = useI18n();
  const kind = source.type;
  if (kind === "videos") return <VideoLineup source={source} onChange={onChange} />;
  if (kind === "filter")
    return (
      <FilterFields
        libraries={libraries}
        filter={source.filter ?? {}}
        onChange={(filter) => onChange({ ...source, filter })}
      />
    );
  if (kind !== "series" && kind !== "collection" && kind !== "lane" && kind !== "library")
    return null;
  const id = sourceId(source);
  return (
    <>
      {id && (
        <p className="mkt-cb-picked">
          {t("channels.slot.picked")} <strong>{source.name || id}</strong>
        </p>
      )}
      <SourceSearch
        key={kind}
        kind={kind}
        selectedId={id}
        label={t(`channels.source.search.${kind}`)}
        onPick={(hit) =>
          onChange({ ...source, [kind === "lane" ? "lane" : kind + "_id"]: hit.id, name: hit.name })
        }
      />
    </>
  );
}
