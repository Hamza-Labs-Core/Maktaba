// Story 54.54: the store and the home work out the same kind for a plugin.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import DATA from "./components.json";
import { kindOfStored, responseOf, workOf } from "./work";

const cases = JSON.parse(readFileSync(resolve(__dirname, "../../shared/plugins/testdata/work.json"), "utf8")) as {
  plugins: { name: string; required: string[]; optional: string[]; starts: string[]; gives: string[]; response: string }[];
  rule: { starts: string[]; gives: string[]; response: string }[];
};

describe("a plugin's kind", () => {
  it("is the home's, for every case both read", () => {
    for (const c of cases.plugins)
      expect(workOf({ capabilities: { required: c.required, optional: c.optional } }), c.name).toEqual({ starts: c.starts, gives: c.gives, response: c.response });
    for (const c of cases.rule) expect(responseOf(c.starts, c.gives)).toBe(c.response);
  });

  it("of one of Maktaba's own is its component's; an unknown component claims nothing", () => {
    expect(workOf({ trusted: { component: "livetv" } })?.response).toBe("interactive");
    expect(workOf({ trusted: { component: "transcription" } })?.response).toBe("background");
    expect(workOf({ trusted: { component: "not.yet" } })).toBeUndefined();
    expect(workOf({ trusted: { component: "constructor" } })).toBeUndefined();
    expect(Object.keys(DATA.components).length).toBeGreaterThan(10);
  });

  it("a stored manifest it cannot read has none, and stops nothing", () => {
    for (const bad of ["null", "not json", "", '{"capabilities":{"required":{}}}', '{"trusted":{"component":"constructor"}}', '{"trusted":{"component":7}}', "{}", '{"capabilities":{"required":"bad","optional":[]}}', '{"capabilities":{"required":[],"optional":[]},"trusted":{"component":["livetv"]}}'])
      expect(kindOfStored(bad), bad).toBeUndefined();
    expect(kindOfStored('{"capabilities":{"required":["tags.write"],"optional":[]}}')).toBe("background");
    expect(kindOfStored('{"capabilities":{"required":[],"optional":[]},"trusted":{"component":"livetv"}}')).toBe("interactive");
  });
});
