// Epic 62 story 62.05: typed calls for a plugin's declared data inventory
// (api/internal/plugins/inventory, admin only). The inventory shows estimates only ("about");
// exact counts come from a preview the queue counts, whose confirm token the requester reads
// once. Deleting is a separate, confirmed step that runs in batches on the queue.
import { api } from "./api";

export type PluginDataState = "enabled" | "off" | "absent";

export interface DataTable {
  table: string;
  rows_about: number | null;
  bytes_about?: number | null;
}

export interface DataExample {
  title: string;
  detail: string;
  at: string | null;
}

export interface DataGroup {
  group: string;
  label: string;
}

export interface DataCategory {
  id: string;
  label: string;
  what: string;
  on_delete: string;
  rows_about: number | null;
  bytes_about: number | null;
  tables: DataTable[];
  examples: DataExample[] | null;
  examples_complete: boolean;
  groups: DataGroup[] | null;
  batch?: number;
  has_groups?: boolean;
}

/** The built-in categories every plugin has, third-party ones too (story 62.06; README
 * §6.4), in the page's order. */
export const BUILTIN_IDS = [
  "stored_data",
  "files",
  "suggestions",
  "writes",
  "health",
  "action_records",
  "settings",
  "grants",
] as const;
export type BuiltinId = (typeof BUILTIN_IDS)[number];

/** One line of a built-in category's breakdown: a subject kind, a status, a table, a file
 * kind or a write's target (with its split by state). */
export interface BuiltinPart {
  name: string;
  rows: number;
  bytes?: number | null;
  revertible?: number | null;
  changed?: number | null;
  undone?: number | null;
}

/** A part of a built-in category a deletion may name alone. */
export interface BuiltinGroup {
  group: string;
  label: string;
  rows: number;
  bytes?: number | null;
}

export interface WriteCounts {
  revertible: number;
  changed: number;
  undone: number;
}

export interface PluginSetting {
  section: string;
  key: string;
  name: string;
  value: unknown;
}

export interface UsedFile {
  path: string;
  kind: string;
  bytes: number;
  write?: number | null;
  target: string;
  subject: string;
}

export interface BuiltinCategory {
  id: string;
  rows: number;
  bytes?: number | null;
  /** past the rows the page reads: the numbers are "at least" */
  more?: boolean;
  oldest: string | null;
  newest: string | null;
  parts?: BuiltinPart[] | null;
  groups?: BuiltinGroup[] | null;
  examples?: DataExample[] | null;
  /** a deletion may name the whole category now (absent on older answers: when it has rows) */
  deletable?: boolean;
  /** why not: installed (grants), revertible_only (writes), all_used (files) */
  note?: string;
  writes?: WriteCounts | null;
  settings?: PluginSetting[] | null;
  grants?: { capabilities: string[]; libraries: string[]; all_libraries: boolean } | null;
  used_files?: UsedFile[] | null;
}

/** A removed plugin that left data (Settings → Plugins, Removed, data kept). */
export interface KeptPlugin {
  id: string;
  label: string;
}

export interface PluginData {
  plugin: string;
  state: PluginDataState;
  label?: string;
  categories: DataCategory[] | null;
  builtin: BuiltinCategory[] | null;
}

export interface DeletionItem {
  category: string;
  group?: string | null;
}

export type DeletionState =
  | "counting"
  | "previewed"
  | "queued"
  | "running"
  | "done"
  | "failed"
  | "cancelled"
  | "expired";

/** Rows per table, per item key ("<category>" or "<category>:<group>"). */
export type Counts = Record<string, Record<string, number>>;

export interface Deletion {
  id: string;
  plugin: string;
  state: DeletionState;
  items: DeletionItem[];
  counted: Counts | null;
  deleted: Counts | null;
  cursor: Record<string, unknown> | null;
  requested_by: string;
  requested_at: string;
  previewed_at: string | null;
  confirmed_at: string | null;
  finished_at: string | null;
  error: string | null;
  waiting: boolean;
  /** Only for the requester of a previewed deletion, and only once. */
  token?: string;
}

/** The key of an item in counted and deleted. */
export function itemKey(it: DeletionItem): string {
  return it.group ? `${it.category}:${it.group}` : it.category;
}

/** The sum of every table of every item. */
export function total(c: Counts | null | undefined): number {
  if (!c) return 0;
  let s = 0;
  for (const tables of Object.values(c)) for (const v of Object.values(tables)) s += v;
  return s;
}

export const LIVE: readonly DeletionState[] = ["counting", "queued", "running"];

const enc = encodeURIComponent;

export const pluginDataApi = {
  inventory: (id: string, lang: string) =>
    api.get<PluginData>(`/api/plugins/${enc(id)}/data?lang=${enc(lang)}`),
  preview: (id: string, items: DeletionItem[]) =>
    api.post<{ deletion_id: string }>(`/api/plugins/${enc(id)}/data/deletions`, { items }),
  list: (id: string) =>
    api.get<{ deletions: Deletion[] }>(`/api/plugins/${enc(id)}/data/deletions`),
  get: (id: string, did: string) =>
    api.get<Deletion>(`/api/plugins/${enc(id)}/data/deletions/${enc(did)}`),
  confirm: (id: string, did: string, token: string) =>
    api.post<Deletion>(`/api/plugins/${enc(id)}/data/deletions/${enc(did)}/confirm`, { token }),
  cancel: (id: string, did: string) =>
    api.post<Deletion>(`/api/plugins/${enc(id)}/data/deletions/${enc(did)}/cancel`),
  /** story 62.06: the removed plugins that left data */
  kept: (lang: string) =>
    api.get<{ plugins: KeptPlugin[] }>(`/api/plugins/data-kept?lang=${enc(lang)}`),
  /** Undo its changes: every write still as the plugin left it (never one changed since) */
  undoAll: (id: string) =>
    api.post<{ reverted: number }>(`/api/plugins/${enc(id)}/writes/revert`, { all: true }),
};
