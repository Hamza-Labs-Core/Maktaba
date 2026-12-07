// The screen@1 document as the web app reads it (Epic 62 story 62.04; the schema is
// shared/plugins/screen.schema.json, checked by the four manifest validators and again by
// the API before it serves a screen). Everything a plugin wrote is data: labels are i18n
// keys the API sent with their words, values are binding paths (bind.ts) or literals.

export type Layout = "workbench" | "list" | "form" | "dashboard";
export type Then = "next" | "refresh" | "stay" | "download" | `navigate:${string}`;
export type Tone = "primary" | "neutral" | "danger";

/** An action with its arguments (a source, a clip). */
export interface Call {
  action: string;
  args?: Record<string, unknown>;
}

export interface Source extends Call {
  page?: "cursor";
}

export interface Button {
  label: string;
  action?: string;
  args?: Record<string, unknown>;
  key?: string;
  then?: Then;
  tone?: Tone;
  confirm?: string;
  navigate?: string;
  fix?: { line: string; library: string };
}

export interface InputField {
  key: string;
  kind:
    | "select"
    | "library-picker"
    | "language-picker"
    | "search"
    | "text"
    | "textarea"
    | "number"
    | "switch"
    | "scope-picker"
    | "file";
  label: string;
  options?: Array<[string, string]>;
  required?: boolean;
  value?: string;
}

export interface Column {
  label: string;
  kind: "text" | "number" | "time" | "badge" | "clip";
  value?: string;
  clip?: Call;
}

interface Base<T extends string> {
  type: T;
  id: string;
}

export type HeaderBlock = Base<"header"> & { source: string; fields: string[] };
export type FiltersBlock = Base<"filters"> & { fields: InputField[] };
export type QueueBlock = Base<"queue"> & {
  source: string;
  primary: string;
  secondary?: string;
  dir?: string;
  badge?: string;
};
export type TableBlock = Base<"table"> & {
  source: string;
  columns: Column[];
  select?: boolean;
  buttons?: Button[];
};
export type LinesBlock = Base<"lines"> & {
  source: string;
  text: string;
  dir?: string;
  title?: string;
  clip?: Call;
  select?: boolean;
};
export type ClipPlayerBlock = Base<"clip_player"> & {
  clip: Call;
  rates?: number[];
  loop?: boolean;
  nudge_ms?: number;
  autoplay?: boolean;
};
export type TranscriptLineBlock = Base<"transcript_line"> & {
  text: string;
  dir?: string;
  flags?: string;
  editable?: boolean;
};
export type WordPickerBlock = Base<"word_picker"> & { for: string; candidates: string };
export type ActionsBlock = Base<"actions"> & { buttons: Button[] };
export type FormBlock = Base<"form"> & { fields: InputField[]; submit: Button; source?: string };
export type ProgressBlock = Base<"progress"> & { source: string; fields?: string[] };
export type KvBlock = Base<"kv"> & { source: string; fields: string[] };
export type BadgesBlock = Base<"badges"> & { source: string; field: string };
export type TextBlock = Base<"text"> & { source: string; field: string };
export type NoticeBlock = Base<"notice"> & { text: string; tone?: "info" | "warning" };

export type Block =
  | HeaderBlock
  | FiltersBlock
  | QueueBlock
  | TableBlock
  | LinesBlock
  | ClipPlayerBlock
  | TranscriptLineBlock
  | WordPickerBlock
  | ActionsBlock
  | FormBlock
  | ProgressBlock
  | KvBlock
  | BadgesBlock
  | TextBlock
  | NoticeBlock;

export interface ScreenDocument {
  screen: 1;
  title: string;
  layout: Layout;
  sources?: Record<string, Source>;
  blocks: Block[];
}

/** What the app needs of an action the screen calls (the API's `actions`). */
export interface ActionInfo {
  undo?: string;
  confirm?: string;
}

/** GET /api/plugins/{id}/screens/{screen}. */
export interface ScreenAnswer {
  plugin: string;
  name?: string;
  id: string;
  path: string;
  role: "admin" | "reviewer";
  version: string;
  state: "on" | "off";
  lang: "en" | "ar";
  dir: "ltr" | "rtl";
  document: ScreenDocument;
  strings: Record<string, string>;
  actions?: Record<string, ActionInfo>;
}

/** One entry of GET /api/plugin-screens. */
export interface ScreenEntry {
  plugin: string;
  name?: string;
  id: string;
  path: string;
  apps: string[];
  role: "admin" | "reviewer";
  db: "any" | "postgres";
  version: string;
  state: "on" | "off";
  nav?: {
    section: "manage" | "settings";
    label: string;
    text: string;
    icon?: string;
    order: number;
    badge?: string;
  };
}

/** A row of a paged source. */
export type Row = Record<string, unknown>;

/** A changed span of a transcript line (diffSpans.ts), in code points of the source text. */
export interface ChangedSpan {
  before: string;
  after: string;
  char_start: number;
  char_len: number;
}
