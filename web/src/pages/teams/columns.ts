/** Where the three columns of the drawing of the teams stand, by its width. */
export function columns(W: number) {
  const narrow = W < 1040, wide = W > 1300;
  const a = narrow ? 186 : wide ? 270 : 218, b = narrow ? 254 : wide ? 380 : 292, g = narrow ? 276 : wide ? 380 : 292;
  const a1 = 14 + a, t0 = a1 + (narrow ? 30 : 46);
  return { narrow, a1, t0, t1: t0 + b, g0: W - 24 - g, g1: W - 24 };
}
export type Columns = ReturnType<typeof columns>;
