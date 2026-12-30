// The read-only kv, badges and text blocks of a screen (story 62.04), drawn by the plugin
// panels' own blocks (PluginPanel.tsx, story 54.20): plain text, never markup.
import { PanelBlockView } from "../../PluginPanel/PluginPanel";
import { field } from "../bind";
import { named, useScreen } from "../context";
import type { BadgesBlock, KvBlock, Row, TextBlock } from "../types";

export function Kv({ block, record }: { block: KvBlock; record: Row | null }) {
  const scope = useScreen();
  const value = block.fields.map((f) => {
    const v = field(record, f.split("."));
    // a field whose values the plugin names (kv.<field>.<value>) holds one of a few values, a
    // run's state; any other field is text (a line, a title) and is shown as it is
    const coded = typeof v === "string" && v !== "" && scope.hasWords(`kv.${f}.`);
    return {
      label: named(scope, [`kv.${f}`, f], f),
      value: coded ? named(scope, [`kv.${f}.${v}`], v) : v,
    };
  });
  return (
    <div data-block={block.id}>
      <PanelBlockView b={{ type: "kv", value }} />
    </div>
  );
}

export function Badges({ block, record }: { block: BadgesBlock; record: Row | null }) {
  const raw = field(record, block.field.split("."));
  const value = (Array.isArray(raw) ? raw : []).map((x) =>
    typeof x === "string" || typeof x === "number" ? { text: x } : x
  );
  return (
    <div data-block={block.id}>
      <PanelBlockView b={{ type: "badges", value }} />
    </div>
  );
}

export function Text({ block, record }: { block: TextBlock; record: Row | null }) {
  return (
    <div data-block={block.id}>
      <PanelBlockView b={{ type: "text", value: field(record, block.field.split(".")) }} />
    </div>
  );
}
