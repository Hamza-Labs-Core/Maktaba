// A plugin's data page in a real browser (Epic 62 story 62.05's test plan): an admin deletes
// one eval set of two, and the other is untouched. The home is stood in for by page.route: the
// review plugin's inventory, a preview the "queue" counts on the second read, the confirm, and
// a deletion that removes only the chosen set's rows. Test data only.
import { expect, test, type Page } from "@playwright/test";

const ID = "tv.maktaba.review";

interface Set {
  group: string;
  label: string;
  items: number;
}

function world() {
  const sets: Set[] = [
    { group: "g1", label: "ar-eval-v1", items: 12 },
    { group: "g2", label: "ar-eval-v2", items: 7 },
  ];
  const deletions: Record<string, unknown>[] = [];
  let reads = 0;
  const inventory = () => ({
    plugin: ID,
    state: "enabled",
    label: "Review",
    categories: [
      {
        id: "eval_sets",
        label: "Eval sets",
        what: "Held-out sets of segments.",
        on_delete: "The sets, their items and runs are gone.",
        rows_about: sets.reduce((s, x) => s + x.items + 2, 0),
        bytes_about: 65536,
        tables: [
          { table: "eval_sets", rows_about: sets.length, bytes_about: 8192 },
          {
            table: "eval_items",
            rows_about: sets.reduce((s, x) => s + x.items, 0),
            bytes_about: 49152,
          },
          { table: "eval_runs", rows_about: sets.length, bytes_about: 8192 },
        ],
        examples: sets.map((x) => ({ title: x.label, detail: "", at: null })),
        examples_complete: true,
        groups: sets.map(({ group, label }) => ({ group, label })),
      },
    ],
    builtin: [{ id: "action_records", rows: 0, oldest: null, newest: null }],
  });
  return { sets, deletions, inventory, next: () => ++reads };
}

async function open(page: Page) {
  const w = world();
  await page.addInitScript(() => localStorage.setItem("mkt:locale", "en"));
  await page.route("**/api/**", async (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    if (path === "/api/auth/me")
      return route.fulfill({ json: { user: { id: "u1", username: "admin", is_admin: true } } });
    if (path === "/api/capabilities") return route.fulfill({ json: { features: {} } });
    if (path === `/api/plugins/${ID}/data`) return route.fulfill({ json: w.inventory() });
    if (path === `/api/plugins/${ID}/data/deletions` && req.method() === "POST") {
      const body = req.postDataJSON() as { items: { category: string; group: string }[] };
      w.deletions.unshift({
        id: "d1",
        plugin: ID,
        state: "counting",
        items: body.items,
        counted: null,
        deleted: {},
        cursor: null,
        requested_by: "u1",
        requested_at: "2026-12-07T10:00:00Z",
        previewed_at: null,
        confirmed_at: null,
        finished_at: null,
        error: null,
        waiting: false,
      });
      return route.fulfill({ status: 202, json: { deletion_id: "d1" } });
    }
    if (path === `/api/plugins/${ID}/data/deletions`)
      return route.fulfill({ json: { deletions: w.deletions } });
    if (path === `/api/plugins/${ID}/data/deletions/d1`) {
      const d = w.deletions[0]!;
      // the queue counts it by the second read
      if (w.next() >= 2 && d.state === "counting") {
        const set = w.sets.find((x) => x.group === "g1")!;
        Object.assign(d, {
          state: "previewed",
          counted: { "eval_sets:g1": { eval_items: set.items, eval_runs: 1, eval_sets: 1 } },
          token: "tok-1",
        });
        return route.fulfill({ json: d });
      }
      const { token: _shownOnce, ...rest } = d;
      return route.fulfill({ json: rest });
    }
    if (path === `/api/plugins/${ID}/data/deletions/d1/confirm`) {
      expect(req.postDataJSON()).toEqual({ token: "tok-1" });
      const d = w.deletions[0]!;
      // the deletion removes the chosen set only
      const gone = w.sets.findIndex((x) => x.group === "g1");
      const removed = w.sets.splice(gone, 1)[0]!;
      Object.assign(d, {
        state: "done",
        deleted: { "eval_sets:g1": { eval_items: removed.items, eval_runs: 1, eval_sets: 1 } },
        finished_at: "2026-12-07T10:01:00Z",
      });
      delete d.token;
      return route.fulfill({ json: d });
    }
    return route.fulfill({ status: 404, json: { title: "not found", status: 404 } });
  });
  await page.route("**/stream/**", (route) => route.fulfill({ status: 404, body: "" }));
  await page.goto(`/settings/plugins/${ID}/data`);
  return w;
}

test("an admin deletes one eval set of two and the other is untouched", async ({ page }) => {
  const w = await open(page);
  const card = page.getByTestId("data-category-eval_sets");
  await expect(card).toContainText("About 23 rows");
  // nothing is chosen at first, so nothing can be counted or deleted
  await expect(page.getByRole("button", { name: "Count exactly" })).toBeDisabled();
  // the design system's checkbox: its label takes the click
  await card.locator("fieldset").getByText("ar-eval-v1").click();
  await expect(card.getByRole("checkbox", { name: "ar-eval-v1" })).toBeChecked();
  await page.getByRole("button", { name: "Count exactly" }).click();
  const dialog = page.getByTestId("confirm-dialog");
  await expect(dialog).toContainText("eval_items: 12 rows");
  await expect(dialog).toContainText("The sets, their items and runs are gone.");
  await page.getByTestId("confirm-delete").click();
  await expect(page.getByTestId("deletion-d1")).toContainText("Deleted");
  await page.reload();
  const after = page.getByTestId("data-category-eval_sets");
  await expect(after.getByRole("checkbox", { name: "ar-eval-v2" })).toBeVisible();
  await expect(after.getByRole("checkbox", { name: "ar-eval-v1" })).toHaveCount(0);
  expect(w.sets).toEqual([{ group: "g2", label: "ar-eval-v2", items: 7 }]);
});
