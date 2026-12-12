import { expect, type Locator } from '@playwright/test';

// The assertions that the specs of the screens share (v28, lot 1 bis): what the heatmaps and the curves draw of their `bands`.

/** `n` bands drawn inside `scope` (a heatmap or a curve), each with its badge; `open` of them hatched up to now when given. */
export async function expectBands(scope: Locator, n: number, open?: number) {
  await expect(scope.getByTestId('band')).toHaveCount(n);
  await expect(scope.getByTestId('band-pill')).toHaveCount(n);
  if (open !== undefined) await expect(scope.locator('[data-testid="band"][data-open="true"]')).toHaveCount(open);
}
