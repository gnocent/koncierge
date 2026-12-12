// A duration as the YAML file writes it (Go's time.ParseDuration: `90s`, `1h30m`, `0`), read in milliseconds for the checks of the forms; `days`
// also reads `d` (30d), which a few settings accept (alerts.certificates). null when the text is not a duration: the server has the last word.
const UNITS: Record<string, number> = { ns: 1e-6, us: 1e-3, µs: 1e-3, ms: 1, s: 1000, m: 60_000, h: 3_600_000, d: 86_400_000 };

export function goDuration(text: string, days = false): number | null {
  const s = text.trim();
  if (s === '0') return 0;
  const unit = days ? 'ns|us|µs|ms|s|m|h|d' : 'ns|us|µs|ms|s|m|h';
  if (!new RegExp(`^(?:\\d+(?:\\.\\d+)?(?:${unit}))+$`).test(s)) return null;
  let ms = 0;
  for (const m of s.matchAll(/(\d+(?:\.\d+)?)(ns|us|µs|ms|s|m|h|d)/g)) ms += Number(m[1]) * UNITS[m[2]];
  return ms;
}
