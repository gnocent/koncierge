<script lang="ts">
  // The drawing of « Écart dans une famille »: one card per family and setting. The retentions stand on a logarithmic axis (the majority's
  // value is a cluster, each topic that departs from it a dot at its value); the other settings are drawn as bands. The topics left out of
  // the comparison are listed in the card. At most `FAMILIES` cards are drawn: the rest is counted (the list under the drawing has them all).
  import { capPoints, familyGroups, midCut, retentionPosition, retentionText, retentionTicks, RETENTION_KEY, bands, type FamilyGroup } from '../../lib/checks';
  import type { CheckFinding } from '../../lib/api';
  import { t, tn, type Key } from '../../lib/i18n';

  let { findings }: { findings: CheckFinding[] } = $props();

  const tr = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tn(k as never, n, v) };
  const FAMILIES = 4;
  const POINTS = 30;
  const W = 842;
  const X0 = 300;
  const X1 = 806;
  const STEP = 13;
  const COLS = 6;
  const EXCLUDED_SHOWN = 4;
  const NAME_MAX = 24;
  const EXCLUDED_MAX = 22;
  const LEGEND_CHARS = 36;
  const LINE = 15;

  /** A legend folded in its column (the keys of the setting stand at X0): words kept whole, at most `max` characters a line. */
  const fold = (text: string, max: number): string[] => {
    const lines: string[] = [];
    for (const word of text.split(' ')) {
      const last = lines.length - 1;
      if (last >= 0 && lines[last].length + 1 + word.length <= max) lines[last] += ` ${word}`;
      else lines.push(word);
    }
    return lines;
  };

  const groups = $derived(familyGroups(findings));
  const drawn = $derived(groups.slice(0, FAMILIES));
  const px = (pos: number) => X0 + pos * (X1 - X0);
  const kind = (n: string) => (/retr(y|ies)/i.test(n) ? t('checks.family.excluded.retry') : t('checks.family.excluded.dlq'));

  /** The places of `n` dots in a cluster of at most COLS columns, rows rising from the centre of the base. */
  const spots = (n: number) =>
    Array.from({ length: n }, (_, i) => {
      const row = Math.floor(i / COLS);
      const inRow = Math.min(COLS, n - row * COLS);
      return { dx: (i % COLS - (inRow - 1) / 2) * STEP, dy: -row * STEP };
    });

  interface Dot { x: number; y: number }
  interface Cluster { value: string; label: string; stem: number; cx: number; top: number; base: number; dots: Dot[]; hidden: number; total: number; text: string }
  interface Card {
    g: FamilyGroup;
    y: number;
    h: number;
    level: 'warn' | 'mute';
    retention: boolean;
    axisY: number;
    majorityX: number;
    majorityText: string;
    clusters: Cluster[];
    bands: ReturnType<typeof bands>;
    sub: string;
    legend: string[];
    shift: number;
    excluded: { name: string; kind: string }[];
    excludedMore: number;
  }

  const cards = $derived.by(() => {
    let y = 0;
    return drawn.map((g): Card => {
      const retention = g.key === RETENTION_KEY;
      const level = g.declared ? 'warn' : 'mute';
      const shown = g.excluded.slice(0, EXCLUDED_SHOWN);
      const legend = fold(g.declared ? t('checks.family.declared', { rule: `${g.family}.*` }) : t('checks.family.guessed'), LEGEND_CHARS);
      const shift = (legend.length - 1) * LINE;
      const leftH = 84 + shift + (shown.length ? 22 + shown.length * 19 + (g.excludedTotal > shown.length ? 19 : 0) : 0);
      const apart = g.outliers.reduce((n, o) => n + o.total, 0);
      const sub = `${tn('checks.family.compared', g.of)}, ${tn('checks.family.apart', apart)}`;
      const base = { g, y, level, retention, sub, legend, shift, excluded: shown.map((name) => ({ name, kind: kind(name) })), excludedMore: Math.max(0, g.excludedTotal - shown.length) } as const;
      let card: Card;
      if (retention) {
        const sets = g.outliers.map((o) => capPoints(o.objects, o.total, POINTS));
        const rows = Math.max(1, ...sets.map((s) => Math.ceil(s.shown.length / COLS)));
        const axisY = 40 + Math.max(92, rows * STEP + 44);
        const clusters = g.outliers.map((o, i): Cluster => {
          const pos = retentionPosition(o.ms);
          const stem = px(pos);
          const cx = Math.min(W - 48, Math.max(X0 + 12, stem));
          const baseY = axisY - 24;
          const sp = spots(sets[i].shown.length);
          const text = tr.t('checks.axis.gap', { found: retentionText(o.ms, tr), expected: retentionText(g.majority.ms, tr) });
          return {
            value: o.value, label: o.objects.join(', '), stem, cx, base: baseY, top: baseY - (rows > 0 ? (Math.ceil(sets[i].shown.length / COLS) - 1) * STEP : 0) - 9,
            dots: sp.map((d) => ({ x: cx + d.dx, y: baseY + d.dy })), hidden: sets[i].hidden, total: o.total, text,
          };
        });
        card = { ...base, h: Math.max(axisY + 38, leftH), axisY, majorityX: px(retentionPosition(g.majority.ms)), majorityText: tn('checks.family.majorityAt', g.majority.count, { value: retentionText(g.majority.ms, tr) }), clusters, bands: { bands: [], others: null } };
      } else {
        const b = bands({ values: g.outliers.map((o) => ({ value: o.value, objects: o.objects, total: o.total })), majority_value: g.majority.value, majority_absent: g.majority.absent, majority_count: g.majority.count }, 4);
        card = { ...base, h: Math.max(150, leftH), axisY: 0, majorityX: 0, majorityText: '', clusters: [], bands: b };
      }
      y += card.h + 10;
      return card;
    });
  });
  const total = $derived(cards.length ? cards[cards.length - 1].y + cards[cards.length - 1].h : 0);
  const label = $derived(drawn.map((g) => `${g.family} ${g.key}`).join(', '));

  const ticks = retentionTicks();
  const bandX = (i: number, n: number) => {
    const bw = Math.min(150, (X1 - X0 - (n - 1) * 10) / n);
    return { x: X0 + i * (bw + 10), w: bw };
  };
  const valueText = (v: string, absent: boolean, key: string) => (absent ? t('checks.absent') : key === RETENTION_KEY ? v : v === '' ? '—' : v);
</script>

{#if cards.length > 0}
  <div class="family" data-testid="checks-family-axis">
    <svg viewBox="0 0 {W} {total}" role="img" aria-label={label}>
      <defs>
        <linearGradient id="fa-g-warn" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color:var(--warn)" stop-opacity="0.95" /><stop offset="1" style="stop-color:var(--warn)" stop-opacity="0.4" /></linearGradient>
        <linearGradient id="fa-g-mute" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color:var(--mute)" stop-opacity="0.6" /><stop offset="1" style="stop-color:var(--mute)" stop-opacity="0.2" /></linearGradient>
        <linearGradient id="fa-s-mute" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color:var(--mute)" stop-opacity="0.22" /><stop offset="1" style="stop-color:var(--mute)" stop-opacity="0.06" /></linearGradient>
        <linearGradient id="fa-b-warn" x1="0" y1="0" x2="1" y2="0"><stop offset="0" style="stop-color:var(--warn)" stop-opacity="0.16" /><stop offset="1" style="stop-color:var(--warn)" stop-opacity="0" /></linearGradient>
        <linearGradient id="fa-b-mute" x1="0" y1="0" x2="1" y2="0"><stop offset="0" style="stop-color:var(--mute)" stop-opacity="0.1" /><stop offset="1" style="stop-color:var(--mute)" stop-opacity="0" /></linearGradient>
        <pattern id="fa-h-warn" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" style="fill:var(--warn)" opacity="0.5" /></pattern>
        <pattern id="fa-p-pts" width="5" height="5" patternUnits="userSpaceOnUse"><circle cx="1.5" cy="1.5" r="1" style="fill:var(--mute)" opacity=".55" /></pattern>
      </defs>
      {#each cards as c (c.g.family + c.g.key)}
        {@const warn = c.level === 'warn'}
        <g transform="translate(0 {c.y})" data-testid="checks-family" data-family={c.g.family} data-key={c.g.key} data-declared={c.g.declared}>
          <rect x=".5" y=".5" width={W - 1} height={c.h - 1} rx="10" fill="url(#fa-b-{c.level})" style="stroke:var(--border)" stroke-dasharray={warn ? undefined : '4 3'} />
          {#if warn}<path d="M2 12V{c.h - 12}" style="stroke:var(--warn)" stroke-width="3" stroke-linecap="round" />{/if}
          <circle cx="21" cy="21" r="6.5" fill={warn ? 'url(#fa-g-warn)' : 'url(#fa-s-mute)'} style="stroke:var(--{c.level})" stroke-width="1.5" />
          <text class="nn" x="36" y="26"><title>{c.g.family}</title>{midCut(c.g.family, NAME_MAX)}</text>
          {#each c.legend as line, i (i)}<text class="sn" x="36" y={42 + i * LINE}>{line}</text>{/each}
          <text class="sn" x="36" y={57 + c.shift}>{c.sub}</text>
          {#if c.excluded.length}
            <g data-testid="checks-family-excluded">
              <text class="sn b" x="14" y={86 + c.shift}>{t('checks.family.excluded')}</text>
              {#each c.excluded as e, i (e.name)}
                <circle cx="21" cy={100 + c.shift + i * 19} r="5.5" fill="none" style="stroke:var(--mute)" stroke-width="1.3" stroke-dasharray="2.6 2" />
                <text class="m dim" x="33" y={104 + c.shift + i * 19} data-testid="checks-family-excluded-name"><title>{e.name}</title>{midCut(e.name, EXCLUDED_MAX)}</text>
                <text class="sn" x={33 + Math.min(e.name.length, EXCLUDED_MAX) * 7.4 + 8} y={104 + c.shift + i * 19}>{e.kind}</text>
              {/each}
              {#if c.excludedMore > 0}<text class="sn" x="33" y={104 + c.shift + c.excluded.length * 19} data-testid="checks-family-excluded-more">+ {t('checks.list.objects', { n: c.excludedMore })}</text>{/if}
            </g>
          {/if}
          <text class="mb" x={X0} y="26">{c.g.key}</text>
          {#if c.retention}
            <text class="sn" x={X0 + 92} y="26">{t('checks.axis.scale')}</text>
            <path d="M{X0} {c.axisY}H{X1}" style="stroke:var(--mute)" stroke-width="1.2" opacity=".7" />
            {#each ticks as k (k.ms)}
              <path d="M{px(k.x)} {c.axisY - 3}V{c.axisY + 4}" style="stroke:var(--mute)" stroke-width="1.2" opacity=".7" />
              <text class="s" x={px(k.x)} y={c.axisY + 18} text-anchor="middle">{retentionText(k.ms, tr)}</text>
            {/each}
            <path d="M{X1} {c.axisY - 6}V{c.axisY + 6}" style="stroke:var(--mute)" stroke-width="2" opacity=".8" />
            <text class="s" x={X1 + 30} y={c.axisY + 18} text-anchor="end">{t('checks.axis.unlimited')}</text>
            <!-- The majority: a cluster at its value; one dot per topic up to 7, a dotted mass beyond. -->
            <g data-testid="checks-family-majority">
              <ellipse cx={c.majorityX} cy={c.axisY - 38} rx="34" ry="28" fill={c.g.majority.count > 7 ? 'url(#fa-p-pts)' : 'url(#fa-s-mute)'} style="stroke:var(--mute)" stroke-width="1" stroke-dasharray="3 3" />
              <path d="M{c.majorityX} {c.axisY - 10}V{c.axisY}" style="stroke:var(--mute)" stroke-width="1" stroke-dasharray="2 2" />
              {#if c.g.majority.count <= 7}
                {#each spots(c.g.majority.count) as d, i (i)}
                  <circle cx={c.majorityX + d.dx} cy={c.axisY - 38 + 6 + d.dy} r="6" fill="url(#fa-g-mute)" style="stroke:var(--mute)" stroke-width="1.1" />
                {/each}
              {/if}
              <text class="n" x={c.majorityX} y={c.axisY - 72} text-anchor="middle">{c.majorityText}</text>
            </g>
            {#each c.clusters as k (k.value)}
              <g data-testid="checks-family-outlier" data-total={k.total}>
                <title>{k.label}</title>
                <path d="M{k.stem} {k.base + 9}V{c.axisY}" style="stroke:var(--{c.level})" stroke-width="1.2" stroke-dasharray="2 2" />
                {#each k.dots as d, i (i)}
                  <circle class="dot" data-testid="checks-family-dot" cx={d.x} cy={d.y} r="5.5" fill={warn ? 'url(#fa-g-warn)' : 'url(#fa-s-mute)'} style="stroke:var(--{c.level})" stroke-width="1.4" stroke-dasharray={warn ? undefined : '2.6 2'} />
                {/each}
                {#if k.hidden > 0}
                  <g data-testid="checks-family-hidden" data-hidden={k.hidden}>
                    <rect x={Math.min(W - 112, k.cx + 46)} y={k.base - 32} width="104" height="40" rx="8" fill="url(#fa-h-warn)" style="stroke:var(--warn)" stroke-dasharray="4 3" />
                    <text class="n" x={Math.min(W - 112, k.cx + 46) + 52} y={k.base - 14} text-anchor="middle">{k.hidden}</text>
                    <text class="s" x={Math.min(W - 112, k.cx + 46) + 52} y={k.base - 1} text-anchor="middle">{t('checks.points.hiddenShort')}</text>
                  </g>
                {/if}
                <text class="w" x={k.cx} y={k.top - 6} text-anchor="middle">{k.text}</text>
                {#if k.hidden > 0}<text class="w" x={W - 8} y="14" text-anchor="end">{t('checks.points.shown', { shown: k.dots.length, total: k.total })}</text>{/if}
              </g>
            {/each}
          {:else}
            {#each c.bands.bands as b, i (b.value + i)}
              {@const p = bandX(i, c.bands.bands.length + (c.bands.others ? 1 : 0))}
              <g data-testid="checks-family-band" data-majority={b.majority}>
                <rect x={p.x} y="44" width={p.w} height="76" rx="8" fill={b.majority ? 'url(#fa-s-mute)' : warn ? 'url(#fa-g-warn)' : 'url(#fa-p-pts)'} style="stroke:var(--{b.majority || !warn ? 'mute' : 'warn'})" stroke-dasharray={b.majority || warn ? undefined : '3 2'} />
                <text class="mb" x={p.x + p.w / 2} y="76" text-anchor="middle"><title>{b.value}</title>{midCut(valueText(b.value, b.absent, c.g.key), Math.max(8, Math.floor(p.w / 8)))}</text>
                <text class="sn" x={p.x + p.w / 2} y="95" text-anchor="middle">{tn('checks.sub.topics', b.count)}</text>
                {#if b.majority}<text class="sn" x={p.x + p.w / 2} y="110" text-anchor="middle">{t('checks.family.majority')}</text>{/if}
              </g>
            {/each}
            {#if c.bands.others}
              {@const p = bandX(c.bands.bands.length, c.bands.bands.length + 1)}
              <rect x={p.x} y="44" width={p.w} height="76" rx="8" fill="url(#fa-h-warn)" style="stroke:var(--warn)" stroke-dasharray="4 3" />
              <text class="n" x={p.x + p.w / 2} y="88" text-anchor="middle">{t('checks.bands.others', { n: c.bands.others.values })}</text>
            {/if}
          {/if}
        </g>
      {/each}
    </svg>
    {#if groups.length > cards.length}<p class="muted small" data-testid="checks-family-more">{tn('checks.family.more', groups.length - cards.length)}</p>{/if}
    <p class="muted small">{t('checks.axis.caption')}</p>
  </div>
{/if}

<style>
  .family {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-top: var(--s2);
  }
  svg {
    display: block;
    width: 100%;
    height: auto;
  }
  text {
    fill: var(--text);
    font-size: var(--t1);
  }
  .nn {
    font-size: var(--t2);
    font-weight: 600;
  }
  .sn,
  .s {
    fill: var(--muted);
  }
  .s {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .b,
  .mb,
  .n {
    font-weight: 600;
  }
  .n,
  .w {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .w {
    font-weight: 600;
    fill: var(--warn-ink);
  }
  .m,
  .mb {
    font-family: var(--mono);
  }
  .dim {
    opacity: 0.75;
  }
</style>
