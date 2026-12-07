// Story 62.04: the binding resolver. Every path form; anything else is a literal, never
// evaluated; an absent value leaves its argument out.
import { describe, expect, it } from "vitest";
import {
  bindArgs,
  bindDir,
  bindText,
  bindValue,
  field,
  parseBinding,
  type BindContext,
} from "./bind";

const ctx: BindContext = {
  params: { videoId: "v1", empty: "" },
  filters: { status: "open", library: "" },
  sel: { q: { id: "f1", span: { char_start: 2 }, deep: { a: { b: "c" } } }, none: null },
  changed: { line: [{ before: "تيميه", after: "تيمية", char_start: 4, char_len: 5 }] },
  checked: { t: ["r1", "r2"] },
  values: { line: "ابن تيمية", fm: { note: "x" } },
  row: { id: "r9", n: 3 },
  result: { run: { id: "run-1" } },
};

describe("parseBinding", () => {
  it("reads every path form", () => {
    expect(parseBinding("$param.videoId")).toEqual({ root: "param", name: "videoId", path: [] });
    expect(parseBinding("$filter.status")).toEqual({ root: "filter", name: "status", path: [] });
    expect(parseBinding("$sel.q.id")).toEqual({ root: "sel", name: "q", path: ["id"] });
    expect(parseBinding("$sel.q.a.b.c")).toEqual({ root: "sel", name: "q", path: ["a", "b", "c"] });
    expect(parseBinding("$sel.line.changed")).toEqual({
      root: "sel",
      name: "line",
      path: ["changed"],
    });
    expect(parseBinding("$checked.t")).toEqual({ root: "checked", name: "t", path: [] });
    expect(parseBinding("$value.fm")).toEqual({ root: "value", name: "fm", path: [] });
    expect(parseBinding("$row.a.b.c")).toEqual({ root: "row", name: "", path: ["a", "b", "c"] });
    expect(parseBinding("$result.run.id")).toEqual({
      root: "result",
      name: "",
      path: ["run", "id"],
    });
  });

  it("takes any other string for a literal", () => {
    for (const s of [
      "$5 a month",
      "$X",
      "$sel.q.a.b.c.d", // four names
      "$row",
      "$unknown.x",
      "$sel.q.id; alert(1)",
      "$row.__proto__ x",
      "price: $param.x",
      "plain",
      "",
    ])
      expect(parseBinding(s), s).toBeNull();
  });
});

describe("bindValue", () => {
  it("resolves each root", () => {
    expect(bindValue("$param.videoId", ctx)).toBe("v1");
    expect(bindValue("$filter.status", ctx)).toBe("open");
    expect(bindValue("$sel.q.id", ctx)).toBe("f1");
    expect(bindValue("$sel.q.deep.a.b", ctx)).toBe("c");
    expect(bindValue("$sel.line.changed", ctx)).toEqual(ctx.changed!.line);
    expect(bindValue("$checked.t", ctx)).toEqual(["r1", "r2"]);
    expect(bindValue("$value.line", ctx)).toBe("ابن تيمية");
    expect(bindValue("$value.fm", ctx)).toEqual({ note: "x" });
    expect(bindValue("$row.n", ctx)).toBe(3);
    expect(bindValue("$result.run.id", ctx)).toBe("run-1");
  });

  it("is absent where nothing is there yet", () => {
    expect(bindValue("$param.empty", ctx)).toBeUndefined();
    expect(bindValue("$filter.library", ctx)).toBeUndefined();
    expect(bindValue("$sel.none.id", ctx)).toBeUndefined();
    expect(bindValue("$sel.nope.id", ctx)).toBeUndefined();
    expect(bindValue("$row.missing", ctx)).toBeUndefined();
  });

  it("never reads a prototype", () => {
    expect(bindValue("$row.constructor", ctx)).toBeUndefined();
    expect(bindValue("$sel.q.toString", ctx)).toBeUndefined();
    expect(field({}, ["__proto__"])).toBeUndefined();
  });

  it("keeps a literal as it is, and a value it resolved is not resolved again", () => {
    expect(bindValue("$5 a month", ctx)).toBe("$5 a month");
    expect(bindValue("<b>x</b>", ctx)).toBe("<b>x</b>");
    expect(bindValue("$row.v", { row: { v: "$param.videoId" } })).toBe("$param.videoId");
  });
});

describe("bindArgs", () => {
  it("resolves nested arguments and leaves out the absent ones", () => {
    expect(
      bindArgs(
        {
          flag: "$sel.q.id",
          library: "$filter.library",
          limit: 50,
          on: true,
          list: ["$row.id", "$row.missing", "lit"],
          nested: { v: "$param.videoId", gone: "$sel.none.id" },
        },
        ctx
      )
    ).toEqual({ flag: "f1", limit: 50, on: true, list: ["r9", "lit"], nested: { v: "v1" } });
    expect(bindArgs(undefined, ctx)).toEqual({});
  });
});

describe("bindText and bindDir", () => {
  it("shows strings and numbers only", () => {
    expect(bindText("$row.n", ctx)).toBe("3");
    expect(bindText("$value.fm", ctx)).toBe("");
    expect(bindText("literal", ctx)).toBe("literal");
  });
  it("takes rtl or ltr, else auto", () => {
    expect(bindDir("$row.d", { row: { d: "rtl" } })).toBe("rtl");
    expect(bindDir("ltr", {})).toBe("ltr");
    expect(bindDir("$row.d", { row: { d: "sideways" } })).toBe("auto");
    expect(bindDir(undefined, {})).toBe("auto");
  });
});
