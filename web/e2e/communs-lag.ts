import { expect, type Locator } from '@playwright/test';

// Assertions on the common pieces of the lag (v28, lot 1 bis), called by the specs of the screens that use them.

/** A micro-curve (`Spark`) drew `points` measures, says its range and its maximum in a bubble, and a series with a line draws it. */
export async function expectSpark(spark: Locator, points: number) {
  await expect(spark).toHaveAttribute('data-points', String(points));
  await expect(spark).not.toHaveAttribute('data-na', /.*/);
  // A line needs two points in a row; a single measure is a dot, none a dotted line.
  if (points === 0) await expect(spark.locator('path, circle')).toHaveCount(0);
  else await expect(spark.locator('path.ln, circle.dot').first()).toBeAttached();
  await spark.hover();
  await expect(spark.page().locator('#tip-bubble')).toContainText(points === 0 ? /Aucune mesure|No measure/ : /Plus haut point|Highest point/);
}
