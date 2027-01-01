<script lang="ts">
  // The families of topics of a large cluster, under the head of their row. Those with a topic apart take a box each, the
  // heaviest first, then one line says what the others are; when nothing stands apart, a box for each family compared.
  import type { ChecksFull, PopulationFamily } from '../../lib/api/checks';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes, num } from '../../lib/format';
  import { tint } from '../../lib/groupDraw';
  import { t, tn, type Key } from '../../lib/i18n';
  import { apart, groups, oddSaid, squareStep, line, type Apart } from './families';
  import type { Box } from './Rows.svelte';
  import { fold, said, status, type Context } from './shape';

  let { report, box, stale, narrow, context, chosen, onpick, onrow }: { report: ChecksFull; box: Box; stale: boolean; narrow: boolean; context: Context; chosen: string | null; onpick: (lu: string) => void; onrow: () => void } = $props();

  const FONT = '13px sans-serif';
  const s = $derived(status(report, 'family_outlier'));
  const past = $derived(stale || s.old + (s.topics?.old ?? 0) > 0);
  const found = $derived(apart(report));
  const others = $derived(groups(report));

  // The head of the row, between the name of the check and what was found.
  const card = $derived(box.w + 28);
  const bx = $derived(box.x + (card > 1100 ? 380 : narrow ? 290 : 324));
  const right = $derived(box.x + box.w - (narrow ? 150 : 170));
  const middle = $derived(box.y - (found.length ? 62 : 50) / 2);
  const KEYS = { 'retention.ms': 'retention', 'cleanup.policy': 'cleanup', 'replication.factor': 'replicas', 'min.insync.replicas': 'copies' } as const;
  const head = $derived.by(() => {
    if (found.length) {
      const keys = [...new Set(found.map((v) => v.f.key ?? ''))];
      if (keys.length > 1) return { title: tn('cb.fam.settings', keys.length), sub: keys.join(', ') };
      return { title: keys[0], sub: keys[0] === 'cleanup.policy' ? t(narrow ? 'cb.fam.cleanupShort' : 'cb.fam.cleanupWhy') : '' };
    }
    if (!others.same.length) return undefined;
    const compared = new Set(others.same.flatMap((f) => f.compared.map((c) => c.key)));
    const words = (Object.keys(KEYS) as (keyof typeof KEYS)[]).filter((k) => compared.has(k)).map((k) => t(`cb.fam.key.${KEYS[k]}`));
    const list = words.length > 1 ? t('cb.fam.and', { list: words.slice(0, -1).join(', '), last: words.at(-1)! }) : (words[0] ?? '');
    const small = others.small.length ? tn('cb.fam.otherSmall', others.small.length) : '';
    return { title: tn('cb.fam.alike', others.same.reduce((a, f) => a + f.topics, 0)), sub: [list, small].filter(Boolean).join(' ; ') };
  });

  // Nothing apart: the families compared are boxes, those that cannot be said first. Otherwise they stand on one line below.
  const boxed = $derived(found.length ? [] : [...others.torn, ...others.partial, ...others.same]);
  const lines = $derived.by(() => {
    const one = (l: PopulationFamily[], k: 'same' | 'torn' | 'partial' | 'small') => {
      if (!l.length) return [];
      const name = l[0].name;
      const title = k === 'torn' && l.length === 1 ? t('cb.fam.tornOne', { name }) : k === 'partial' && l.length === 1 ? `${name} : ${tn('cb.fam.unread', l[0].unread)}` : tn(`cb.fam.${k}` as 'cb.fam.same', l.length);
      return [{ k, title, list: l }];
    };
    if (found.length) return [...one(others.same, 'same'), ...one(others.torn, 'torn'), ...one(others.partial, 'partial'), ...one(others.small, 'small')];
    return boxed.length ? [] : one(others.small, 'small');
  });

  const G = 9;
  const FOOT = 48;
  const room = $derived(box.h - (lines.length ? FOOT : 0) - 10);

  // The boxes of the families apart.
  const COLS = 4;
  const rows = $derived(Math.max(1, Math.floor((room + G) / (48 + G))));
  const folded = $derived(fold(found.map((v, i) => ({ v, i })), Math.min(12, COLS * rows), (a) => -a.i));
  const cells = $derived(folded.shown.length + (folded.more.length ? 1 : 0));
  const bw = $derived((box.w - G * (COLS - 1)) / COLS);
  const bh = $derived(Math.min(92, (room - G * (Math.ceil(cells / COLS) - 1)) / Math.max(1, Math.ceil(cells / COLS))));
  const at = (i: number) => ({ x: box.x + (i % COLS) * (bw + G), y: box.y + 2 + Math.floor(i / COLS) * (bh + G) });

  // The boxes of the families when nothing is apart.
  const gcols = $derived(narrow ? 5 : 6);
  const gfold = $derived(fold(boxed.map((f, i) => ({ f, i })), Math.min(48, gcols * Math.max(1, Math.floor((room + 8) / (40 + 8)))), (a) => -a.i));
  const gcells = $derived(gfold.shown.length + (gfold.more.length ? 1 : 0));
  const gw = $derived((box.w - 8 * (gcols - 1)) / gcols);
  const gh = $derived(Math.min(90, (room - 8 * (Math.ceil(gcells / gcols) - 1)) / Math.max(1, Math.ceil(gcells / gcols))));
  const gat = (i: number) => ({ x: box.x + (i % gcols) * (gw + 8), y: box.y + 2 + Math.floor(i / gcols) * (gh + 8) });
  const most = $derived(Math.max(1, ...boxed.map((f) => f.topics)));
  // Past the bound of the list, and when squares would not be seen: a band as long as the family.
  const gstep = $derived(report.population.topics.length < report.population.topics_total ? null : squareStep(most, gw - 20, gh - 27));

  // The line of the others: two rows of squares a family, the blocks sharing the width.
  const BETWEEN = 34;
  const blocks = $derived.by(() => {
    if (!lines.length) return [];
    const wide = box.w - BETWEEN * (lines.length - 1);
    const least = lines.map((l) => textWidth(l.title, FONT));
    const need = (st: number) => lines.map((l, i) => Math.max(least[i], l.list.reduce((a, f) => a + Math.ceil(f.topics / 2) * st + 5, -5)));
    let st = 11;
    while (st > 5 && need(st).reduce((a, v) => a + v, 0) > wide) st -= 0.25;
    let ws = need(st);
    const total = ws.reduce((a, v) => a + v, 0);
    // Still too wide: each block has its title, then a share of what is left.
    if (total > wide) {
      const spare = wide - least.reduce((a, v) => a + v, 0);
      const over = ws.reduce((a, v, i) => a + v - least[i], 0);
      ws = ws.map((v, i) => least[i] + (over > 0 ? (Math.max(0, spare) * (v - least[i])) / over : 0));
    }
    const air = lines.length > 1 ? (box.w - ws.reduce((a, v) => a + v, 0)) / (lines.length - 1) : 0;
    let x = box.x;
    return lines.map((l, i) => {
      const out = { ...l, x, w: ws[i], st, ...line(l.list.map((f) => Math.ceil(f.topics / 2)), st, ws[i]) };
      x += ws[i] + air;
      return out;
    });
  });

  const press = (go: () => void) => (e: KeyboardEvent) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), go());
  const good = $derived(past ? tint('plain', 'chip') : tint('ok', 'chip'));
  const tip = (f: PopulationFamily) => [tn('cb.fam.tip', f.topics, { name: f.name }), f.state === 'no_majority' ? t('cb.fam.noMajority') : '', f.unread ? tn('cb.fam.unread', f.unread) : ''].filter(Boolean).join(', ');
  const inRatio = (v: Apart) => t((narrow ? 'cb.fam.inShort' : 'cb.fam.in') as Key, { n: num(v.f.majority_count), of: num(v.f.of), value: v.f.majority_absent ? t('cb.unset') : said(v.f.key ?? '', v.f.majority_value ?? '', context) });
</script>

{#snippet band(x: number, y: number, w: number, fill: string, cls: string)}
  <rect class="sq {cls}" {x} {y} width={w} height="6" rx="3" {fill} />
{/snippet}

<g class="families" class:past data-testid="checks-families">
  {#if head}
    <text class="strong" x={bx} y={middle - 3}>{fitMiddle(head.title, right - bx - 10, '600 13px sans-serif')}</text>
    <text class="muted" x={bx} y={middle + 14}>{fitMiddle(head.sub, right - bx - 10, FONT)}<title>{head.sub}</title></text>
  {/if}

  {#each folded.shown as { v }, i (`${v.f.family}|${v.f.key}`)}
    {@const p = at(i)}
    {@const c = p.y + bh / 2}
    {@const of = v.f.of ?? 0}
    {@const n = v.f.majority_count ?? 0}
    {@const side = Math.min(10, (bw - 24) / Math.max(1, of) - 2)}
    {@const odd = oddSaid(v.f, context)}
    {@const ratio = inRatio(v)}
    {@const size = v.bytes === undefined ? '' : bytes(v.bytes)}
    {@const value = fitMiddle(odd.value, (bw - 40) / 3, FONT)}
    {@const names = fitMiddle(odd.names, bw - 40 - textWidth(value, FONT) - (size ? textWidth(size, FONT) + 8 : 0), '600 13px sans-serif')}
    <g class="box {v.f.severity}" class:chosen={chosen === `family:${v.f.family}`} role="button" tabindex="0" data-testid="checks-family" onclick={() => onpick(`family:${v.f.family}`)} onkeydown={press(() => onpick(`family:${v.f.family}`))}>
      <title>{v.f.family}&nbsp;: {v.f.key}, {ratio}. {odd.all}</title>
      <rect class="frame" x={p.x} y={p.y} width={bw} height={bh} rx="9" />
      <text class="strong" x={p.x + 12} y={c - 12}>{fitMiddle(v.f.family ?? '', bw - 34 - textWidth(ratio, FONT), '600 13px sans-serif')}</text>
      <text class="muted" x={p.x + bw - 12} y={c - 12} text-anchor="end">{ratio}</text>
      {#if side >= 2}
        {#each { length: n } as _, k (k)}
          <rect class="sq {past ? 'past' : 'ok'}" x={p.x + 12 + k * (side + 2)} y={c - side / 2 - 0.5} width={side} height={side} rx={side > 7 ? 2 : 1} fill={good} />
        {/each}
      {:else}
        {@render band(p.x + 12, c - 4, ((bw - 24) * n) / Math.max(1, of), good, past ? 'past' : 'ok')}
      {/if}
      <rect class="odd" x={p.x + 12} y={c + 11} width="10" height="10" rx="2" />
      <text x={p.x + 28} y={c + 20.5}><tspan class="strong">{names}</tspan> {value}</text>
      {#if size}<text class="muted" x={p.x + bw - 12} y={c + 20.5} text-anchor="end">{size}</text>{/if}
    </g>
  {/each}
  {#if folded.more.length}
    {@const p = at(folded.shown.length)}
    <g class="box" role="button" tabindex="0" data-testid="checks-families-more" onclick={onrow} onkeydown={press(onrow)}>
      <rect class="frame" x={p.x} y={p.y} width={bw} height={bh} rx="9" />
      <text class="strong" x={p.x + bw / 2} y={p.y + bh / 2 + 4.5} text-anchor="middle">{tn('cb.fam.more', folded.more.length)}</text>
    </g>
  {/if}

  {#each gfold.shown as { f }, i (f.name)}
    {@const p = gat(i)}
    {@const grey = f.state !== 'same'}
    {@const count = f.state === 'no_majority' ? t('cb.fam.noMajority') : f.unread ? tn('cb.fam.unreadShort', f.unread) : num(f.topics)}
    <g class="box" class:grey class:chosen={chosen === `family:${f.name}`} role="button" tabindex="0" data-testid="checks-family" data-state={f.state} onclick={() => onpick(`family:${f.name}`)} onkeydown={press(() => onpick(`family:${f.name}`))}>
      <title>{tip(f)}</title>
      <rect class="frame" x={p.x} y={p.y} width={gw} height={gh} rx="8" />
      <text class="strong" x={p.x + 10} y={p.y + 17}>{fitMiddle(f.name, gw - 28 - textWidth(count, FONT), '600 13px sans-serif')}</text>
      <text class="muted" x={p.x + gw - 10} y={p.y + 17} text-anchor="end">{count}</text>
      {#if gstep}
        {@const per = Math.floor((gw - 20) / gstep)}
        {@const side = gstep - (gstep > 5 ? 1.8 : 0.9)}
        {#each { length: f.topics } as _, k (k)}
          {@const lost = f.state === 'no_majority' || k >= f.topics - f.unread}
          <rect class="sq {lost ? 'unread' : past ? 'past' : 'ok'}" x={p.x + 10 + (k % per) * gstep} y={p.y + 23 + Math.floor(k / per) * gstep} width={side} height={side} rx={side > 7 ? 2 : 1} fill={lost ? 'url(#gd-missing)' : good} />
        {/each}
      {:else}
        {@render band(p.x + 10, p.y + gh - 12, ((gw - 20) * f.topics) / most, grey ? 'url(#gd-missing)' : good, grey ? 'unread' : past ? 'past' : 'ok')}
      {/if}
    </g>
  {/each}
  {#if gfold.more.length}
    {@const p = gat(gfold.shown.length)}
    <g class="box" role="button" tabindex="0" data-testid="checks-families-more" onclick={onrow} onkeydown={press(onrow)}>
      <rect class="frame" x={p.x} y={p.y} width={gw} height={gh} rx="8" />
      <text class="strong" x={p.x + gw / 2} y={p.y + gh / 2 + 4.5} text-anchor="middle">{tn('cb.fam.more', gfold.more.length)}</text>
    </g>
  {/if}

  {#each blocks as b (b.k)}
    {@const y = box.y + box.h - FOOT + 6}
    <g data-testid="checks-families-{b.k}">
      <text class="muted" x={b.x} y={y + 8}>{b.title}</text>
      {#if b.whole}
        <g role="button" tabindex="0" data-testid="checks-families-more" onclick={onrow} onkeydown={press(onrow)}>
          <title>{b.list.map((f) => f.name).join(', ')}</title>
          {@render band(b.x, y + 19, b.w, b.k === 'same' ? good : b.k === 'small' ? 'none' : 'url(#gd-missing)', b.k === 'small' ? 'small' : b.k === 'same' ? (past ? 'past' : 'ok') : 'unread')}
        </g>
      {/if}
      {#each b.shown as a (a.i)}
        {@const f = b.list[a.i]}
        {@const per = Math.ceil(f.topics / 2)}
        <g>
          <title>{tip(f)}</title>
          {#if per * b.st <= a.w + 0.5}
            {#each { length: f.topics } as _, k (k)}
              {@const state = b.k === 'small' ? 'small' : b.k === 'torn' || k >= f.topics - f.unread ? 'unread' : past ? 'past' : 'ok'}
              <rect class="sq {state}" x={b.x + a.x + (k % per) * b.st} y={y + 17 + Math.floor(k / per) * b.st} width={b.st - 2} height={b.st - 2} rx="2" fill={state === 'small' ? undefined : state === 'unread' ? 'url(#gd-missing)' : good} />
            {/each}
          {:else}
            {@render band(b.x + a.x, y + 19, a.w, b.k === 'same' ? good : b.k === 'small' ? 'none' : 'url(#gd-missing)', b.k === 'small' ? 'small' : b.k === 'same' ? (past ? 'past' : 'ok') : 'unread')}
          {/if}
        </g>
      {/each}
    </g>
  {/each}
</g>

<style>
  .muted {
    fill: var(--muted);
  }
  .strong {
    font-weight: 600;
  }
  [role='button'] {
    cursor: pointer;
    outline: none;
  }
  .link:focus-visible {
    text-decoration: underline;
  }
  .frame {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.warn .frame {
    stroke: var(--warn);
  }
  .box.severe .frame {
    stroke: var(--bad);
  }
  .box.grey .frame {
    stroke-dasharray: 4 3;
  }
  .box.chosen .frame,
  .box:focus-visible .frame {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .odd {
    fill: var(--text);
  }
  .warn .odd {
    fill: var(--warn);
  }
  .severe .odd {
    fill: var(--bad);
  }
  .sq {
    stroke-width: 0.7;
  }
  .sq.ok {
    stroke: var(--ok);
  }
  .sq.past {
    stroke: var(--muted);
  }
  .sq.unread {
    stroke: var(--border-strong);
  }
  .sq.small {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-dasharray: 2 1.5;
  }
</style>
