import { test, expect, type Page } from "@playwright/test";
import { login } from "./helpers";
import {
  base,
  put,
  empty,
  cells,
  openNarrow,
  sizesOf,
  checkFits,
} from "./dashboard-fit";

// The form `deviation` of the dashboard: the rows of the screen are the rows of the route of the block (same names, same order: the component
// draws the rows as the route gives them) and, for each row, the cells carry the state `s` of the route, in the same order. Nothing overflows at
// its three sizes, the hover reads a cell and a click on a name leads to the page of its topic. Run on `tidy` (the demo replayed over 10 days).
// Nothing is assumed of the bench: the spec reads the answer of the real route.
const cluster = "tidy";
const path = `/c/${cluster}/dashboard`;
const block = {
  form: "deviation",
  object: "topic",
  selection: { mode: "top", n: 10, by: "topic_rate" },
  measure: "topic_rate",
  window: "24h",
};
type Row = {
  name: string;
  cells: {
    v: number | null;
    lo: number | null;
    hi: number | null;
    s: string;
  }[];
};
type Served = { deviation?: { rows: Row[]; more: number } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The rows of the route of the block, once the replay has produced something (or after the wait, an empty answer is the answer). */
async function served(page: Page, id: string): Promise<Row[]> {
  let got: Served = {};
  await expect
    .poll(
      async () => {
        got = (await (
          await page.request.get(`${base(cluster)}/blocks/${id}/data`)
        ).json()) as Served;
        return (got.deviation?.rows ?? []).length;
      },
      { timeout: 60_000, intervals: [2000] },
    )
    .toBeGreaterThan(0)
    .catch(() => undefined);
  return got.deviation?.rows ?? [];
}

test("a deviation block is drawn without overflow at its three sizes", async ({
  page,
}) => {
  test.setTimeout(300_000);
  expect((await put(page, cluster, "dv1", block)).ok()).toBe(true);
  await served(page, "dv1");
  for (const s of await sizesOf(page, "deviation")) {
    expect((await put(page, cluster, "dv1", { ...block, ...s })).ok()).toBe(
      true,
    );
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(cell.getByTestId("dashboard-deviation")).toBeVisible({
      timeout: 60_000,
    });
    await checkFits(cell, "deviation", true, `${s.w}x${s.h}`);
  }
});

test("the rows and the states of the cells of the screen are those of the route", async ({
  page,
}) => {
  const [, , max] = await sizesOf(page, "deviation");
  expect((await put(page, cluster, "dv2", { ...block, ...max })).ok()).toBe(
    true,
  );
  const routeRows = await served(page, "dv2");
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId("dashboard-deviation")).toBeVisible({
    timeout: 60_000,
  });
  console.log(`deviation ${max.w}x${max.h}: route rows=${routeRows.length}`);
  const rows = cell.getByTestId("deviation-row");
  if (routeRows.length === 0) {
    await expect(cell.getByTestId("dashboard-empty-series")).toBeVisible();
    await expect(rows).toHaveCount(0);
    return;
  }
  await expect(rows).toHaveCount(routeRows.length);
  const drawn = await rows.evaluateAll((els) =>
    els.map((e) => e.getAttribute("data-name") ?? ""),
  );
  expect(drawn).toEqual(routeRows.map((r) => r.name));
  const states = await rows.evaluateAll((els) =>
    els.map((e) =>
      Array.from(e.querySelectorAll('[data-testid="deviation-cell"]')).map(
        (c) => c.getAttribute("data-s") ?? "",
      ),
    ),
  );
  expect(states).toEqual(routeRows.map((r) => r.cells.map((c) => c.s)));
  await expect(cell.getByTestId("deviation-legend")).toBeVisible();
});

test("the hover reads a cell and the click leads to the page of its topic", async ({
  page,
}) => {
  const [, , max] = await sizesOf(page, "deviation");
  expect((await put(page, cluster, "dv3", { ...block, ...max })).ok()).toBe(
    true,
  );
  const routeRows = await served(page, "dv3");
  test.skip(
    routeRows.length === 0,
    "the bench gives no row to point at (the empty state is checked by the previous test)",
  );
  await openNarrow(page, path);
  const cell = cells(page).first();
  const row = cell.getByTestId("deviation-row").first();
  await expect(row).toBeVisible({ timeout: 60_000 });
  // A measured cell of the first row, whether its usual range is known or not: replayed on a busy machine, the ten days have holes and
  // no range is known (the hit area of the row catches the pointer; the cell is only the target position).
  const target = row
    .locator('[data-testid="deviation-cell"]:not([data-kind="unmeasured"])')
    .first();
  await expect(target).toHaveCount(1);
  await expect(page.getByTestId("readout")).toBeHidden();
  const box = (await target.boundingBox())!;
  await row
    .locator("rect.hit")
    .hover({
      position: {
        x:
          box.x +
          box.width / 2 -
          (await row.locator("rect.hit").boundingBox())!.x,
        y: box.height / 2,
      },
    });
  await expect(page.getByTestId("readout")).toBeVisible();
  const link = cell.getByTestId("deviation-link").first();
  const href = (await link.getAttribute("href")) as string;
  expect(href).toMatch(new RegExp(`^/c/${cluster}/t/.+`));
  const name = decodeURIComponent(href.split("/").pop() as string);
  expect(name).toBe(routeRows[0].name);
  await link.click();
  await expect(page).toHaveURL(
    new RegExp(`${href.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`),
  );
});
