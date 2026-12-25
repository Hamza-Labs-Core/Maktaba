// The addresses the Worker sends to the console (web/console-paths.ts) are the ones the console
// has a page for: a section added to the portal without its address there would be a 404.
import { describe, expect, it } from "vitest";
import { isConsolePage } from "../../web/console-paths";
import { SECTIONS } from "../src/portal/Portal";

describe("the console's addresses", () => {
  it.each([...SECTIONS.map((s) => s.path), "/signin", "/signup", "/verify", "/developers/submissions/s_1-a", "/account/"])("%s is a page", (path) => {
    expect(isConsolePage(path)).toBe(true);
  });

  it.each(["/", "/nothing", "/developersx", "/developers/nothing", "/account/x", "/link/ABCD", "/ar/signin", "/developers/submissions/a/b"])(
    "%s is not",
    (path) => {
      expect(isConsolePage(path)).toBe(false);
    },
  );
});
