// The filters block (story 62.04): selects, the library and language pickers and a search
// field; each value is `$filter.<key>`. `/` focuses the search field.
import type { MutableRefObject } from "react";
import { useI18n } from "../../../lib/i18n";
import { useScreen } from "../context";
import type { FiltersBlock, InputField } from "../types";
import { useOptions } from "./pickers";

function Select({
  f,
  value,
  onChange,
}: {
  f: InputField;
  value: string;
  onChange: (v: string) => void;
}) {
  const { word } = useScreen();
  const { t } = useI18n();
  const options = useOptions(f, t("pluginScreen.filters.any"));
  return (
    <label>
      {word(f.label)}
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map(([v, text]) => (
          <option key={v} value={v}>
            {text}
          </option>
        ))}
      </select>
    </label>
  );
}

export function Filters({
  block,
  values,
  onChange,
  search,
}: {
  block: FiltersBlock;
  values: Readonly<Record<string, string>>;
  onChange: (key: string, value: string) => void;
  search: MutableRefObject<HTMLInputElement | null>;
}) {
  const { word } = useScreen();
  const { t } = useI18n();
  return (
    <div
      className="mkt-pscreen-filters"
      role="group"
      aria-label={t("pluginScreen.filters.label")}
      data-block={block.id}
    >
      {block.fields.map((f) =>
        f.kind === "search" ? (
          <label key={f.key}>
            {word(f.label)}
            <input
              ref={search}
              type="search"
              dir="auto"
              value={values[f.key] ?? ""}
              onChange={(e) => onChange(f.key, e.target.value)}
            />
          </label>
        ) : (
          <Select
            key={f.key}
            f={f}
            value={values[f.key] ?? ""}
            onChange={(v) => onChange(f.key, v)}
          />
        )
      )}
    </div>
  );
}
