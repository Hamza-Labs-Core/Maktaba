// The read-only kv, badges and text blocks of a screen (story 62.04), drawn by the plugin
// panels' own blocks (PluginPanel.tsx, story 54.20): plain text, never markup.
import { PanelBlockView } from "../../PluginPanel/PluginPanel";
import { field } from "../bind";
import { useScreen } from "../context";
import type { BadgesBlock, KvBlock, Row, TextBlock } from "../types";

export function Kv({ block, record }: { block: KvBlock; record: Row | null }) {
  const { wordOr } = useScreen();
  const value = block.fields.map((f) => {
    // the plugin's word for the field (kv.<field>), when it names one (a word that is its
    // own key is none)
    const own = wordOr(`kv.${f}`, "");
    return {
      label: own && own !== `kv.${f}` ? own : wordOr(f, f),
      value: field(record, f.split(".")),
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
