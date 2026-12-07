// The form block (story 62.04): up to 20 fields (text, textarea, number, select, switch,
// the library, language and scope pickers, and a CSV file) and a submit button; its values
// are `$value.<id>`. Mod+Enter submits from any of its fields. A file is sent to the
// plugin's uploads first and the action receives its upload_id (PluginScreen does that).
import { useId } from "react";
import { useI18n } from "../../../lib/i18n";
import { Kbd, useScreen } from "../context";
import type { FormBlock, InputField } from "../types";
import { ButtonView } from "./Actions";
import { useOptions } from "./pickers";

function SelectField({
  f,
  value,
  onChange,
}: {
  f: InputField;
  value: string;
  onChange: (v: string) => void;
}) {
  const { t } = useI18n();
  const options = useOptions(f, t("pluginScreen.form.none"));
  return (
    <select value={value} required={f.required} onChange={(e) => onChange(e.target.value)}>
      {options.map(([v, text]) => (
        <option key={v} value={v}>
          {text}
        </option>
      ))}
    </select>
  );
}

function Field({
  f,
  value,
  onChange,
  onFile,
}: {
  f: InputField;
  value: unknown;
  onChange: (v: unknown) => void;
  onFile: (file: File | null) => void;
}) {
  const { word } = useScreen();
  const id = useId();
  const text = typeof value === "string" || typeof value === "number" ? String(value) : "";
  const label = word(f.label);
  switch (f.kind) {
    case "switch":
      return (
        <label className="mkt-pscreen-switch">
          <input
            type="checkbox"
            role="switch"
            checked={value === true}
            onChange={(e) => onChange(e.target.checked)}
          />
          {label}
        </label>
      );
    case "textarea":
      return (
        <label>
          {label}
          <textarea
            dir="auto"
            rows={4}
            required={f.required}
            value={text}
            onChange={(e) => onChange(e.target.value)}
          />
        </label>
      );
    case "number":
      return (
        <label>
          {label}
          <input
            type="number"
            dir="ltr"
            required={f.required}
            value={text}
            onChange={(e) => onChange(e.target.value === "" ? undefined : Number(e.target.value))}
          />
        </label>
      );
    case "file":
      return (
        <label htmlFor={id}>
          {label}
          <input
            id={id}
            type="file"
            accept=".csv,text/csv"
            required={f.required}
            onChange={(e) => onFile(e.target.files?.[0] ?? null)}
          />
        </label>
      );
    case "select":
    case "library-picker":
    case "language-picker":
    case "scope-picker":
      return (
        <label>
          {label}
          <SelectField f={f} value={text} onChange={onChange} />
        </label>
      );
    default:
      return (
        <label>
          {label}
          <input
            type="text"
            dir="auto"
            required={f.required}
            value={text}
            onChange={(e) => onChange(e.target.value)}
          />
        </label>
      );
  }
}

export function Form({
  block,
  values,
  onChange,
  onFile,
}: {
  block: FormBlock;
  values: Readonly<Record<string, unknown>>;
  onChange: (key: string, value: unknown) => void;
  onFile: (key: string, file: File | null) => void;
}) {
  const { t } = useI18n();
  const { run } = useScreen();
  return (
    <form
      className="mkt-pscreen-form"
      data-screen-form={block.id}
      data-block={block.id}
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        run(block.submit, `${block.id}:0`);
      }}
    >
      {block.fields.slice(0, 20).map((f) => (
        <Field
          key={f.key}
          f={f}
          value={values[f.key]}
          onChange={(v) => onChange(f.key, v)}
          onFile={(file) => onFile(f.key, file)}
        />
      ))}
      <p className="mkt-pscreen-form__submit">
        <ButtonView button={block.submit} id={`${block.id}:0`} />{" "}
        <small>
          {t("pluginScreen.form.submitKey")} <Kbd caps="Ctrl+Enter" />
        </small>
      </p>
    </form>
  );
}
