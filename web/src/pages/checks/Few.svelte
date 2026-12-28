<script lang="ts" module>
  import type { ChecksFull, PopulationFamily } from '../../lib/api/checks';
  import { textWidth } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';

  const ORDER: PopulationFamily['state'][] = ['no_majority', 'partial', 'same', 'small', 'apart'];
  /** The squares of a family: one for each of its topics. */
  const SQUARES = 13;

  function said(f: PopulationFamily): string {
    if (f.state === 'no_majority') return t('cb.few.torn', { name: f.name });
    if (f.state === 'partial') return t('cb.few.torn.unread', { name: f.name, unread: tn('cb.unreadTopics', f.unread) });
    return f.name;
  }

  /** The families that no finding names, one chip after the other, in as many lines as the width asks for. */
  export function familyLines(report: ChecksFull, width: number): number {
    return Math.max(1, flow(report, width).length);
  }

  function flow(report: ChecksFull, width: number) {
    const named = new Set(report.findings.filter((f) => f.check === 'family_outlier').map((f) => f.family));
    const rest = report.population.families.filter((f) => !named.has(f.name)).sort((a, b) => ORDER.indexOf(a.state) - ORDER.indexOf(b.state) || b.topics - a.topics);
    const lines: { f: PopulationFamily; text: string; x: number; w: number }[][] = [];
    let at = width;
    for (const f of rest) {
      const text = said(f);
      const w = textWidth(f.state === 'same' ? `✓ ${text}` : text, '13px sans-serif') + 26 + (f.state === 'small' ? f.topics * SQUARES : 0);
      if (at + w > width) (lines.push([]), (at = 0));
      lines.at(-1)!.push({ f, text, x: at, w });
      at += w + 7;
    }
    return lines;
  }
</script>

<script lang="ts">
  // The families when the cluster has few topics: each one set apart with its topics named and the one that differs under
  // its setting, then the others, those too small to say what is usual included.
  import type { CheckFinding } from '../../lib/api/checks';
  import { fitLines } from '../../lib/fitText';
  import { router } from '../../lib/router.svelte';
  import type { Box } from './Rows.svelte';
  import { merged, oddSaid } from './families';
  import { findingsOf, fold, said as valueSaid, status, type Context } from './shape';

  let { box, report, stale, context }: { box: Box; report: ChecksFull; stale: boolean; context: Context } = $props();

  const APART = 74;
  const found = $derived(merged(findingsOf(report, 'family_outlier')));
  /** Green is for values read now. */
  const past = $derived(stale || status(report, 'family_outlier').old > 0);
  const sets = $derived(fold(found, Math.max(1, Math.floor((box.h - 40) / APART)), (f) => (f.severity === 'info' ? 0 : 1)));
  const head = $derived(sets.shown.length * APART + (sets.more.length ? 18 : 0));
  const all = $derived(flow(report, box.w - 2));
  const room = $derived(Math.max(1, Math.floor((box.h - head - 10) / 30)));
  const lines = $derived(all.length > room ? all.slice(0, room - 1) : all);
  const hidden = $derived(all.slice(lines.length).flat());
  const count = $derived(lines.length + (hidden.length ? 1 : 0));
  const step = $derived(Math.min(30, (box.h - head - 10) / Math.max(1, count)));
  const y0 = $derived(box.y + head + (box.h - head - step * count) / 2);

  const short = (name: string, family: string) => (name.startsWith(family) ? name.slice(family.length + 1) || name : name);
  const cut = (s: string, w: number, bold = false) => fitLines(s, w, `${bold ? '600 ' : ''}13px sans-serif`, 1);
  const open = (name: string) => router.set({ control: 'family_outlier', lu: `family:${name}` }, false);
  const key = (e: KeyboardEvent, name: string) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), open(name));

  /** One family set apart: the topics that agree, then those that do not, with what they have. */
  function laid(f: CheckFinding) {
    const family = f.family ?? '';
    const names = report.population.families.findIndex((p) => p.name === family);
    const agree = report.population.topics.filter((p) => p.family === names && !p.left_out && !f.objects.includes(p.name));
    // Several values are each said with their topics.
    const several = (f.values?.length ?? 0) > 1;
    const odd = several ? oddSaid(f, context).all : f.objects.map((n) => short(n, family)).join(', ');
    const value = f.values?.[0];
    const v = value?.absent ? t('cb.unset') : valueSaid(f.key ?? '', value?.value ?? '', context);
    const tail = several ? '' : t(f.key?.startsWith('retention') ? 'cb.few.keeps' : 'cb.few.has', { v });
    const majority = t('cb.few.majority', { key: f.key ?? '', v: valueSaid(f.key ?? '', f.majority_value ?? '', context), n: f.majority_count ?? 0, of: f.of ?? 0 });
    const width = box.w - 2 - 22;
    const oddText = cut(odd, width / 2, true);
    const oddW = textWidth(`✗ ${oddText}`, '600 13px sans-serif') + textWidth(tail, '13px sans-serif') + 34;
    const chips: { name: string; text: string; x: number; w: number; known: boolean }[] = [];
    let x = 0;
    for (const { name, uncompared } of agree) {
      const text = short(name, family);
      const w = Math.max(40, textWidth(`✓ ${text}`, '13px sans-serif') + 18);
      if (x + w > width - oddW - 70) break;
      chips.push({ name, text, x, w, known: !uncompared?.includes(f.key ?? '') });
      x += w + 6;
    }
    const left = agree.slice(chips.length).map((p) => p.name);
    return { family, chips, left, x, oddText, tail, oddW, majority };
  }
</script>

<g data-testid="checks-families">
  {#each sets.shown as f, i (`${f.family} ${f.key}`)}
    {@const s = laid(f)}
    {@const y = box.y + 9 + i * APART}
    {@const left = box.x + 12}
    {@const ox = left + s.x + (s.left.length ? 50 : 8)}
    <g class="set {f.severity}" role="button" tabindex="0" data-testid="checks-family" onclick={() => open(s.family)} onkeydown={(e) => key(e, s.family)}>
      <title>{s.family} · {s.majority} · {f.objects.join(', ')} {s.tail}</title>
      <rect class="frame" x={box.x + 1} {y} width={box.w - 2} height={APART - 10} rx="9" />
      <text class="strong" x={left} y={y + 21}>{cut(s.family, box.w / 2, true)}</text>
      <text class="muted" x={box.x + box.w - 11} y={y + 21} text-anchor="end">{cut(s.majority, box.w / 2 - 20)}</text>
      {#each s.chips as c (c.name)}
        <rect class="chip" class:unknown={!c.known} x={left + c.x} y={y + 31} width={c.w} height="24" rx="6" />
        <text x={left + c.x + c.w / 2} y={y + 47.5} text-anchor="middle">{#if !c.known}<title>{t('cb.few.uncompared', { name: c.name, key: f.key ?? '' })}</title>{/if}<tspan class={c.known && !past ? 'ok' : 'muted'}>{c.known ? '✓' : '?'}</tspan> {c.text}</text>
      {/each}
      {#if s.left.length}
        <text class="muted" x={left + s.x + 4} y={y + 47.5}><title>{s.left.join(', ')}</title>+{s.left.length}</text>
      {/if}
      <rect class="odd" x={ox} y={y + 31} width={s.oddW} height="24" rx="6" />
      <text x={ox + 11} y={y + 47.5}><tspan class="strong">✗ {s.oddText}</tspan> {s.tail}</text>
    </g>
  {/each}
  {#if sets.more.length}
    <text class="muted" x={box.x + 1} y={box.y + head - 2}><title>{sets.more.map((f) => f.family).join(', ')}</title>{tn('cb.andOthers', sets.more.length)}</text>
  {/if}
  {#each lines as line, i (i)}
    {@const c = y0 + (i + 0.5) * step}
    {#each line as v (v.f.name)}
      {@const x = box.x + v.x}
      <g class="small {v.f.state}" role="button" tabindex="0" data-state={v.f.state} onclick={() => open(v.f.name)} onkeydown={(e) => key(e, v.f.name)}>
        <title>{v.text}{v.f.state === 'small' ? ` · ${t('cb.key.small')}` : ''}</title>
        <rect class="chip" {x} y={c - 11.5} width={v.w} height="23" rx="6" style={v.f.state === 'no_majority' || v.f.state === 'partial' ? 'fill: url(#gd-missing); fill-opacity: 0.45' : undefined} />
        <text x={x + 9} y={c + 4.5}>{#if v.f.state === 'same'}<tspan class={past ? 'muted' : 'ok'}>✓</tspan> {/if}{v.text}</text>
        {#if v.f.state === 'small'}
          {#each { length: v.f.topics } as _, j (j)}<rect class="square" x={x + v.w - 8 - (v.f.topics - j) * SQUARES} y={c - 5} width="10" height="10" rx="2" />{/each}
        {/if}
      </g>
    {/each}
  {/each}
  {#if hidden.length}
    <text class="muted" x={box.x + 1} y={y0 + (lines.length + 0.5) * step + 4.5}><title>{hidden.map((v) => v.text).join(', ')}</title>{tn('cb.andOthers', hidden.length)}</text>
  {/if}
</g>

<style>
  [role='button'] {
    cursor: pointer;
    outline: none;
  }
  .frame {
    fill: var(--surface);
    stroke: var(--text);
    stroke-width: 1.5;
  }
  .warn .frame,
  .warn .odd {
    stroke: var(--warn);
  }
  .severe .frame,
  .severe .odd {
    stroke: var(--bad);
  }
  .chip {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .chip.unknown {
    stroke-dasharray: 4 3;
  }
  .odd {
    fill: color-mix(in srgb, var(--text) 6%, var(--surface));
    stroke: var(--text);
    stroke-width: 2;
  }
  .warn .odd {
    fill: color-mix(in srgb, var(--warn) 10%, var(--surface));
  }
  .severe .odd {
    fill: color-mix(in srgb, var(--bad) 9%, var(--surface));
  }
  .set:focus-visible .frame,
  .small:focus-visible .chip {
    stroke: var(--accent);
    stroke-width: 3;
  }
  .strong {
    font-weight: 600;
  }
  .muted,
  .small text {
    fill: var(--muted);
  }
  .small.same text {
    fill: var(--text);
  }
  .ok {
    fill: var(--ok);
  }
  .small .chip {
    stroke-dasharray: 4 3;
  }
  .small.same .chip {
    stroke-dasharray: none;
  }
  .square {
    fill: var(--surface);
    stroke: var(--muted);
    stroke-dasharray: 2 1.5;
  }
</style>
