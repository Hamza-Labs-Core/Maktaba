// Story 62.04: the form block: each field kind, labelled, and its submit button.
import { Form } from "./Form";
import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderBlock, scopeOf } from "../../../test/screenBlock";
import { EVERY_BLOCK } from "../../../test/fixtures/pluginScreen";
import type { Block } from "../types";

const blockOf = <T extends Block["type"]>(id: string, _type: T) =>
  EVERY_BLOCK.blocks.find((b) => b.id === id) as Extract<Block, { type: T }>;

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

describe("Form", () => {
  it("draws labelled fields and reports changes", () => {
    const onChange = vi.fn();
    const run = vi.fn();
    const words: Record<string, string> = {
      "field.text": "Note",
      "field.mode": "Matching",
      "field.on": "On",
      "action.save": "Save",
    };
    const { container } = renderBlock(
      <Form
        block={blockOf("fm", "form")}
        values={{ note: "x" }}
        onChange={onChange}
        onFile={() => {}}
      />,
      { scope: scopeOf({ run, word: (k) => words[k] ?? k }) }
    );
    expect(container.querySelector("[data-screen-form=fm]")).not.toBeNull();
    const note = screen.getByLabelText(/Note/) as HTMLInputElement;
    expect(note.value).toBe("x");
    expect(note.required).toBe(true);
    fireEvent.change(note, { target: { value: "y" } });
    expect(onChange).toHaveBeenCalledWith("note", "y");
    fireEvent.click(screen.getByRole("switch", { name: /On/ }));
    expect(onChange).toHaveBeenCalledWith("on", true);
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    expect(run.mock.calls[0]!.slice(0, 2)).toEqual([blockOf("fm", "form").submit, "fm:0"]);
  });
  it("takes a CSV file", () => {
    const onFile = vi.fn();
    renderBlock(
      <Form
        block={{
          type: "form",
          id: "up",
          fields: [{ key: "csv", kind: "file", label: "File" }],
          submit: { label: "Go", action: "import.run" },
        }}
        values={{}}
        onChange={() => {}}
        onFile={onFile}
      />
    );
    const input = screen.getByLabelText(/File/) as HTMLInputElement;
    expect(input.accept).toContain(".csv");
    const f = new File(["a,b"], "words.csv", { type: "text/csv" });
    fireEvent.change(input, { target: { files: [f] } });
    expect(onFile).toHaveBeenCalledWith("csv", f);
  });
});
