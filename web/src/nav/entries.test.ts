// The navigation's one list (story 11.15): nobody loses a page the flat menu had, one entry
// is current at a time, a page belongs to one area, and the filter finds a label either way
// people type it.
import { describe, expect, it } from "vitest";
import app from "../App.tsx?raw";
import liveTvAr from "../help/content/ar/live-tv-admin.md?raw";
import machinesAr from "../help/content/ar/machines.md?raw";
import en from "../i18n/en.json";
import ar from "../i18n/ar.json";
import {
  MANAGE_PATH,
  OVERVIEW,
  accountEntries,
  areaOf,
  currentEntry,
  filterGroups,
  fold,
  manageGroups,
  moreEntries,
  tabEntries,
  watchEntries,
  type NavEntry,
  type Who,
} from "./entries";
import { ICON_NAMES } from "./icons";
import { ENTRY } from "../test/fixtures/pluginScreen";

// read from disk, as serverRoutes.test.tsx does: the image builds type-check without shared/
const FS = "node:fs";
const { readFileSync } = (await import(/* @vite-ignore */ FS)) as {
  readFileSync: (path: string, encoding: "utf8") => string;
};
const core = readFileSync("../shared/plugins/core-routes.json", "utf8");

const viewer: Who = {
  manage: false,
  restricted: false,
  guardian: false,
  broadcast: false,
  guide: true,
};
const guardian = { ...viewer, guardian: true };
const restricted = { ...viewer, restricted: true };
const admin = { ...viewer, manage: true };

const paths = (list: readonly NavEntry[]) => list.map((e) => e.to);
const managed = (w: Who, screens = [] as Parameters<typeof manageGroups>[1]) =>
  manageGroups(w, screens).flatMap((g) => g.items);
/** Everywhere this person's menus lead. */
const reach = (w: Who, screens?: Parameters<typeof manageGroups>[1]) =>
  new Set([...paths(watchEntries(w)), ...paths(accountEntries(w)), ...paths(managed(w, screens))]);

// The flat menu this one took the place of, person by person.
const WAS_EVERYONE = [
  "/",
  "/library",
  "/series",
  "/playlists",
  "/guide",
  "/search",
  "/account",
  "/account/devices",
  "/account/connect",
  "/account/sessions",
  "/account/tokens",
  "/account/history",
  "/account/preferences",
  "/settings/subscription",
  "/cloud/status",
  "/help",
];
const WAS_ADMIN = [
  "/queue",
  "/transcription",
  "/settings",
  "/admin/libraries",
  "/queue/libraries",
  "/admin/users",
  "/family",
  "/admin/library-acl",
  "/parental/review",
  "/admin/channels",
  "/admin/filler",
  "/admin/live-tv",
  "/admin/live-tv/changes",
  "/admin/analytics",
  "/admin/audit",
  "/admin/health",
  "/admin/machines",
  "/admin/updates",
  "/admin/logs",
  "/admin/errors",
  "/admin/reports",
  "/admin/dashboards",
  "/admin/devices",
  "/admin/extensions",
];
// the Settings tabs that are entries of their own now
const WAS_TAB = ["models", "rules", "components", "plugins", "storage", "machine"].map(
  (t) => `/settings/${t}`
);

describe("nobody loses a page", () => {
  it.each([
    ["a viewer", viewer, WAS_EVERYONE],
    ["a guardian", guardian, [...WAS_EVERYONE, "/family"]],
    ["a restricted account", restricted, WAS_EVERYONE.filter((p) => p !== "/account/tokens")],
    ["an admin", admin, [...WAS_EVERYONE, ...WAS_ADMIN, ...WAS_TAB]],
    [
      "an admin with broadcasting",
      { ...admin, broadcast: true },
      [...WAS_EVERYONE, ...WAS_ADMIN, ...WAS_TAB, "/admin/broadcast-access"],
    ],
  ])("%s", (_who, w, was) => {
    expect([...reach(w)].sort()).toEqual([...new Set(was)].sort());
  });

  it("a reviewer who is no admin: what a viewer has, and the plugin's screen", () => {
    expect([...reach(viewer, [ENTRY])].sort()).toEqual([...WAS_EVERYONE, "/review"].sort());
    expect(manageGroups(viewer, [ENTRY]).map((g) => g.id)).toEqual(["processing"]);
  });

  it("the phone reaches the same: the tab bar, More, and Manage for whoever has it", () => {
    for (const w of [viewer, guardian, restricted, admin]) {
      const phone = new Set([...paths(tabEntries(w)), ...paths(moreEntries(w))]);
      phone.delete("/more");
      paths(managed(w)).forEach((p) => phone.add(p)); // the Overview lists them
      expect([...phone].sort()).toEqual([...reach(w)].sort());
    }
  });

  it("without Live TV there is no Guide, on the side menu or the tab bar", () => {
    const w = { ...viewer, guide: false };
    expect(paths(watchEntries(w))).not.toContain("/guide");
    expect(paths(tabEntries(w))).toEqual(["/", "/library", "/search", "/more"]);
  });
});

describe("the entries", () => {
  const everything = [
    OVERVIEW,
    ...watchEntries(admin),
    ...tabEntries(admin),
    ...accountEntries(guardian),
    ...managed({ ...admin, broadcast: true }),
  ];

  it("each has words in English and Arabic, and a drawn icon", () => {
    for (const e of [...everything, ...manageGroups(admin, [])]) {
      expect((en as Record<string, string>)[e.key], e.key).toBeTruthy();
      expect((ar as Record<string, string>)[e.key], e.key).toBeTruthy();
      expect(ICON_NAMES).toContain(e.icon);
    }
  });

  it("no page is in the Manage menu twice, and no two groups share a label", () => {
    const all = paths(managed({ ...admin, broadcast: true }));
    expect(new Set(all).size).toBe(all.length);
    for (const cat of [en, ar] as Record<string, string>[]) {
      const words = manageGroups(admin, []).map((g) => cat[g.key]);
      expect(new Set(words).size).toBe(words.length);
    }
  });

  it("no two entries one person sees at once share a label, nor an entry its group's", () => {
    for (const cat of [en, ar] as Record<string, string>[]) {
      for (const who of [viewer, guardian, { ...admin, broadcast: true }]) {
        const groups = manageGroups(who, []);
        const all = [
          ...watchEntries(who),
          ...accountEntries(who),
          ...groups.flatMap((g) => g.items),
        ];
        // Processing leads to its own page, and says so in English with one word
        const words = all.map((e) => cat[e.key]);
        expect(words.filter((w, i) => words.indexOf(w) !== i)).toEqual([]);
        for (const g of groups)
          for (const e of g.items)
            if (e.to !== "/queue") expect(cat[e.key], e.to).not.toBe(cat[g.key]);
      }
    }
  });

  it("each Manage entry leads to a server page the app has", () => {
    // the server's pages, and those every edition has (Family, Detected ratings)
    const routes = core + app;
    for (const { to } of [OVERVIEW, ...managed({ ...admin, broadcast: true })]) {
      if (to.startsWith("/settings/")) continue; // Settings' own routes (Settings.test)
      expect(routes, to).toContain(`"${to}`);
    }
  });
});

describe("the app's own directions", () => {
  // "Manage → Rules → Simulcast": the first step is a group or an entry of the menu
  it.each([
    ["English", en, /Manage → ([^→:;.,()]+)/g],
    ["Arabic", ar, /الإدارة ← ([^←:؛.،()]+)/g],
  ])("in %s start at something the Manage menu has", (_lang, cat, step) => {
    const words = cat as Record<string, string>;
    const groups = manageGroups({ ...admin, broadcast: true }, []);
    const menu = [...groups, ...groups.flatMap((g) => g.items)].map((e) => words[e.key]);
    const wrong = Object.entries(words).flatMap(([key, text]) =>
      [...text.matchAll(step)]
        .map((m) => m[1].trim())
        .filter((first) => !menu.some((label) => first === label || first.startsWith(`${label} `)))
        .map((first) => `${key}: ${first}`)
    );
    expect(wrong).toEqual([]);
  });

  it("name a help topic by its title, and the help a control by its words", () => {
    for (const [cat, topic] of [
      [en, /\(Help: ([^,)]+)/g],
      [ar, /\(المساعدة: ([^،)]+)/g],
    ] as [Record<string, string>, RegExp][]) {
      const titles = Object.keys(cat).filter((k) => /^help\.topic\..+\.title$/.test(k));
      const named = Object.values(cat).flatMap((v) => [...v.matchAll(topic)].map((m) => m[1]));
      expect(named.length).toBeGreaterThan(0);
      const known = titles.map((k) => cat[k]);
      expect(named.filter((n) => !known.includes(n))).toEqual([]);
    }
    expect(liveTvAr).toContain(`**${ar["livetv.plex.openExtensions"]}**`);
    expect(machinesAr).toContain(`**${ar["cluster.relay.switch"]}**`);
  });

  it("send nobody to Settings for what has a Manage page of its own", () => {
    // another system's Settings (Windows, Plex) are named with where to go in them
    const old = Object.entries(en as Record<string, string>).filter(
      ([, text]) =>
        /\b(in|from) Settings(?! [>→])\b/.test(text) || text.includes("Settings, Storage")
    );
    expect(old).toEqual([]);
    const oldAr = Object.entries(ar as Record<string, string>).filter(([, text]) =>
      text.includes("الإعدادات، التخزين")
    );
    expect(oldAr).toEqual([]);
  });
});

describe("currentEntry", () => {
  const all = [OVERVIEW, ...managed({ ...admin, broadcast: true }, [ENTRY])];

  it.each([
    ["/manage", "/manage"],
    ["/queue", "/queue"],
    ["/queue/failures", "/queue"],
    ["/queue/libraries", "/queue/libraries"],
    ["/queue/libraries/", "/queue/libraries"],
    ["/admin/live-tv", "/admin/live-tv"],
    ["/admin/live-tv/changes", "/admin/live-tv/changes"],
    ["/admin/logs/settings", "/admin/logs"],
    ["/admin/errors/abc123", "/admin/errors"],
    ["/admin/enrichment", "/admin/libraries"],
    ["/admin/library-acl", "/admin/library-acl"],
    ["/family/requests", "/family"],
    ["/review/studio/v1", "/review"],
    ["/settings", "/settings"],
    ["/settings/about", "/settings"],
    ["/settings/privacy", "/settings"],
    ["/settings/models", "/settings/models"],
    ["/settings/components/languages", "/settings/components"],
    ["/settings/plugins/tv.maktaba.review", "/settings/plugins"],
  ])("on %s it is %s", (at, entry) => {
    expect(currentEntry(all, at)?.to).toBe(entry);
  });

  it("is nothing on a page with no entry; a longer name is not a page under", () => {
    expect(currentEntry(all, "/library")).toBeNull();
    expect(currentEntry(all, "/queues")).toBeNull();
    expect(currentEntry(watchEntries(viewer), "/account")).toBeNull();
    // Home is only itself
    expect(currentEntry(watchEntries(viewer), "/library/l1")?.to).toBe("/library");
    expect(currentEntry(watchEntries(viewer), "/")?.to).toBe("/");
  });

  it.each([
    ["/videos", "/library"],
    ["/videos/v1", "/library"],
    ["/videos/v1/watch", "/library"],
    ["/collections/c1", "/library"],
    ["/live/7", "/guide"],
    ["/series/s1", "/series"],
    ["/search/video/v1", "/search"],
  ])("on the watching page %s it is %s, in the side menu and the tab bar", (at, entry) => {
    expect(currentEntry(watchEntries(viewer), at)?.to).toBe(entry);
    // Series is behind More on a phone
    if (entry !== "/series") expect(currentEntry(tabEntries(viewer), at)?.to).toBe(entry);
  });

  it("in the account's own pages the deepest one, not Account as well", () => {
    const mine = accountEntries(viewer);
    expect(currentEntry(mine, "/account")?.to).toBe("/account");
    expect(currentEntry(mine, "/account/devices")?.to).toBe("/account/devices");
    expect(currentEntry(mine, "/account/preferences/privacy")?.to).toBe("/account/preferences");
  });
});

describe("areaOf", () => {
  const theirs = managed(admin);
  it("every Manage page is Manage's, every watching page Watch's", () => {
    expect(areaOf(MANAGE_PATH, theirs)).toBe("manage");
    expect(areaOf(`${MANAGE_PATH}/`, theirs)).toBe("manage");
    expect(areaOf("/library/", theirs)).toBe("watch");
    for (const e of theirs) expect(areaOf(e.to, theirs)).toBe("manage");
    for (const e of watchEntries(admin)) expect(areaOf(e.to, theirs)).toBe("watch");
    for (const p of ["/videos/v1", "/live/c1", "/library/l1/collections/c1"])
      expect(areaOf(p, theirs)).toBe("watch");
  });

  it("the account's pages, help and More belong to neither", () => {
    for (const p of ["/account", "/account/history", "/help", "/more", "/nope"])
      expect(areaOf(p, theirs)).toBeNull();
  });

  it("without a Manage entry nothing is Manage's", () => {
    expect(areaOf(MANAGE_PATH, [])).toBeNull();
    expect(areaOf("/settings/subscription", [])).toBeNull();
  });
});

describe("the filter", () => {
  const groups = manageGroups(admin, []);
  const find = (q: string, cat: Record<string, string>) =>
    filterGroups(groups, q, (e) => e.text ?? cat[e.key]!).map((g) => [g.id, paths(g.items)]);

  it("finds an entry by part of its label, whatever the case", () => {
    expect(find("AUDIT", en)).toEqual([["logs", ["/admin/audit"]]]);
    expect(find("  stor ", en)).toEqual([["system", ["/settings/storage"]]]);
  });

  it("a group's own label brings all of it", () => {
    const [people] = find("people", en);
    expect(people).toEqual(["people", ["/admin/users", "/family", "/admin/devices"]]);
  });

  it("matches Arabic without its vowel marks, and either form of a letter", () => {
    expect(fold("السِّجلّات")).toBe(fold("السجلات"));
    expect(find("الاشخاص", ar).map(([id]) => id)).toContain("people");
    expect(find("العائله", ar)).toEqual([["people", ["/family"]]]);
  });

  it("nothing matches nothing; an empty filter is the whole menu", () => {
    expect(find("zzz", en)).toEqual([]);
    expect(find("   ", en)).toHaveLength(groups.length);
  });
});
