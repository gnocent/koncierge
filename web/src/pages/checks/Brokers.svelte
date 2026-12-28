<script lang="ts">
  // One row of the four checks of the brokers, in the columns of the racks: a box per broker, a square when a rack holds
  // too many, and under the rack what sets its brokers apart.
  import type { CheckFinding, PopulationBroker } from '../../lib/api/checks';
  import { fitLines, textWidth } from '../../lib/fitText';
  import { tint } from '../../lib/groupDraw';
  import { t, tn, type Key } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import type { Box } from './Rows.svelte';
  import { CAUSE, cause, deep, findingsOf, fold, isTie, racksOf, rackLines, said, tileOf, underRacks, FEW_TOPICS, type Context, type Tile } from './shape';
  import type { ChecksFull } from '../../lib/api/checks';

  let { box, report, stale, context, narrow }: { box: Box; report: ChecksFull; stale: boolean; context: Context; narrow: boolean } = $props();

  /** Above this many in one rack, squares on two rows. */
  const NAMED = 8;
  /** The narrowest square that still reads. */
  const LEAST = 7;

  const k = $derived(box.check);
  const level = $derived.by(() => {
    const l = report.checks.find((c) => c.check === k)?.level;
    return l === 'severe' ? 'bad' : (l ?? 'info');
  });
  const extra = $derived(deep(report, k) * CAUSE);
  const c = $derived(box.y + (box.h - extra) / 2);
  const few = $derived(report.population.topics_total <= FEW_TOPICS);
  const ch = $derived(Math.min(few ? 38 : 28, (box.h - extra) * 0.45));
  const racks = $derived(racksOf(report.population.brokers));
  const zw = $derived((box.w - 12 * (racks.length - 1)) / racks.length);
  const under = $derived(underRacks(report, k));
  const topics = $derived(findingsOf(report, k).find((f) => f.scope === 'topic'));
  const ties = $derived(isTie(report, k) ? findingsOf(report, k) : []);

  const WEIGHT: Record<Tile, number> = { bad: 6, warn: 5, info: 4, unread: 3, past: 2, plain: 1, good: 0 };
  /** Where the brokers of one rack stand. */
  function places(list: PopulationBroker[], x: number) {
    const fit = rackLines(zw, list.length, NAMED);
    const many = fit === 'squares';
    if (fit !== 'squares') {
      const step = (zw - 10) / fit.per;
      // Two lines stay above what stands under the rack.
      const th = fit.lines === 1 ? ch : Math.min(ch, 21);
      const y = c - (fit.lines * (th + 3) - 3) / 2;
      return { many, th, more: [] as PopulationBroker[], tiles: list.map((b, i) => ({ b, x: x + 8 + (i % fit.per) * step, y: y + Math.floor(i / fit.per) * (th + 3), s: step - 6 })) };
    }
    const room = Math.max(2, 2 * Math.floor((zw - 16) / LEAST));
    // Those apart or not read are drawn before any room is kept for « and N others ».
    const marked = list.filter((b) => ['bad', 'warn', 'info', 'unread'].includes(tileOf(report, k, b, stale))).length;
    const max = Math.max(2, room - 2 * Math.ceil(60 / LEAST), Math.min(room, marked + 1));
    const { shown, more } = list.length > room ? fold(list, max, (b) => WEIGHT[tileOf(report, k, b, stale)]) : { shown: list, more: [] };
    const per = Math.ceil(shown.length / 2);
    const step = Math.min(narrow ? 13 : 16, (zw - 16) / per);
    const x0 = more.length ? x + 8 : x + (zw - per * step + 3) / 2;
    return { many, th: ch, more, tiles: shown.map((b, i) => ({ b, x: x0 + (i % per) * step, y: c - step + 1.5 + Math.floor(i / per) * step, s: step - 3 })) };
  }

  const lines = (v: { brokers: number[]; finding?: CheckFinding }): [string, string] => {
    if (!v.finding) return [k === 'auto_create' ? 'auto.create.topics.enable' : 'unclean.leader.election.enable', v.brokers.length > 1 ? t('cb.cause.hereMany', { list: v.brokers.join(', ') }) : t('cb.cause.here')];
    const value = v.finding.values?.find((w) => w.objects.includes(String(v.brokers[0]))) ?? v.finding.values?.[0];
    const long = cause({ ...v.finding, values: value ? [value] : [] }, context);
    if (textWidth(long[1], '13px sans-serif') <= zw - 34 || !value || v.finding.tie) return long;
    // A narrow rack takes the short words.
    const list = (s: string) => s.split(',').filter(Boolean);
    const major = v.finding.majority_value ?? '';
    if (v.finding.check === 'listeners_differ') return [long[0], t(list(value.value).some((l) => !list(major).includes(l)) ? 'cb.cause.onlyHere' : 'cb.cause.missingHere')];
    if (major.includes(',') || value.value.includes(',')) return long;
    const word = (s: string, absent?: boolean) => (absent ? t('cb.unset') : said(v.finding!.key ?? '', s, context));
    return [long[0], t('cb.cause.instead', { here: word(value.value, value.absent), there: word(major, v.finding.majority_absent) })];
  };

  const columns = $derived(
    racks.map((r, i) => {
      const x = box.x + i * (zw + 12);
      const at = places(r.brokers, x);
      const all = under[i].map((v) => ({ ...v, said: lines(v) }));
      // Two at most, one below the other: the second place counts what does not fit.
      const { shown, more } = fold(all, 2, () => 0);
      return { x, ...at, causes: shown, rest: more };
    }),
  );

  function bubble(b: PopulationBroker, tile: Tile, causes: { brokers: number[]; said: [string, string] }[]): string {
    const who = t('cb.broker', { id: b.id });
    const old = b.config === 'old' && b.config_at ? t('cb.old', { time: context.clock(b.config_at) }) : '';
    let what: string;
    if (tile === 'unread' && b.config !== 'unread') what = t('cb.tile.unjudged');
    else if (tile === 'unread') what = [t('cb.tile.unread'), b.reason ? t(`cb.reason.${b.reason}` as Key) : ''].filter(Boolean).join(' · ');
    else if (tile === 'plain') what = t('cb.tile.none');
    else if (b.apart.includes(k)) what = causes.filter((v) => v.brokers.includes(b.id)).map((v) => v.said.join(' : ')).join(' ; ');
    else what = t('cb.tile.passed');
    return [`${who} : ${what}`, old].filter(Boolean).join(' · ');
  }
  const signOf = (tile: Tile) => (tile === 'unread' ? '?' : tile === 'plain' ? '' : tile === 'good' || tile === 'past' ? '✓' : '✗');
  const open = (id: number) => router.set({ control: k, lu: `broker:${id}` }, false);
  const key = (e: KeyboardEvent, id: number) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), open(id));
  const cut = (s: string, room: number, bold = false) => fitLines(s, room, `${bold ? '600 ' : ''}13px sans-serif`, 1);

  const banner = $derived.by(() => {
    if (topics) {
      const name = topics.total > 1 ? `${topics.objects[0]} ${tn('cb.andOthers', topics.total - 1)}` : topics.objects[0];
      return { name, tail: t(narrow ? 'cb.topicAllows.short' : 'cb.topicAllows'), lu: `topic:${topics.objects[0]}` };
    }
    if (!ties.length) return null;
    const f = ties[0];
    const list = (f.values ?? []).map((v) => t('cb.cause.for', { value: v.absent ? t('cb.unset') : said(f.key ?? '', v.value, context), list: v.objects.join(', ') })).join(' ; ');
    return { name: ties.length > 1 ? `${f.key} ${tn('cb.andOthers', ties.length - 1)}` : (f.key ?? ''), tail: list, lu: null };
  });
  const bannerY = $derived(c + ch / 2 + 9 + Math.max(0, ...columns.map((v) => v.causes.length)) * CAUSE);
</script>

<g data-testid="checks-brokers-{k}">
  {#each columns as col, i (racks[i].name)}
    {@const ids = new Map(col.tiles.map((v) => [v.b.id, v.x + v.s / 2]))}
    {#each col.tiles as v (v.b.id)}
      {@const tile = tileOf(report, k, v.b, stale)}
      <g class="tile {tile}" data-tile={tile} role="button" tabindex="0" onclick={() => open(v.b.id)} onkeydown={(e) => key(e, v.b.id)}>
        <title>{bubble(v.b, tile, under[i].map((w) => ({ ...w, said: lines(w) })))}</title>
        <rect x={v.x} y={v.y} width={v.s} height={col.many ? v.s : col.th} rx={col.many ? 2 : 7} style={tile === 'unread' ? 'fill: url(#gd-missing)' : col.many && tile === 'good' ? `fill: ${tint('ok', 'chip')}` : undefined} />
        {#if !col.many}
          <text x={v.x + v.s / 2} y={v.y + col.th / 2 + 4.5} text-anchor="middle"><tspan class="sign">{signOf(tile)}</tspan> {v.b.id}</text>
        {/if}
      </g>
    {/each}
    {#if col.more.length}
      <text class="muted" x={col.x + zw - 8} y={c + 4.5} text-anchor="end"><title>{col.more.map((b) => b.id).join(', ')}</title>{tn('cb.andOthers', col.more.length)}</text>
    {/if}
    {#each col.causes as v, q (q)}
      {@const y = c + ch / 2 + 9 + q * CAUSE}
      {@const px = ids.get(v.brokers[0])}
      {@const w = zw - 16}
      {@const folded = q === col.causes.length - 1 ? col.rest.length : 0}
      {#if px !== undefined && q === 0 && (col.many || col.th === ch)}<path class="tie {level}" d="M{px} {y - 9}V{y}" />{/if}
      <g class="cause {level}" data-testid="checks-cause">
        <title>{[...[v, ...(folded ? col.rest : [])].map((w2) => `${t('cb.broker', { id: w2.brokers.join(', ') })} : ${w2.said.join(' : ')}`)].join(' ; ')}</title>
        <rect x={col.x + 8} {y} width={w} height="41" rx="7" />
        <text class="strong" x={col.x + 17} y={y + 17}>{cut(v.said[0], w - 16, true)}</text>
        <text class="muted" x={col.x + 17} y={y + 33}>{cut(folded ? `${v.said[1]} · ${tn('cb.andOthers', folded)}` : v.said[1], w - 16)}</text>
      </g>
    {/each}
  {/each}
  {#if banner}
    {@const name = cut(banner.name, box.w / 2, true)}
    {@const nameW = textWidth(name, '600 13px sans-serif')}
    {@const tail = cut(banner.tail, box.w - nameW - 60)}
    <g class="cause {level}" data-testid="checks-banner">
      <title>{banner.name} {banner.tail}</title>
      <rect class="wide" x={box.x + 8} y={bannerY} width={nameW + textWidth(tail, '13px sans-serif') + 46} height="27" rx="7" />
      <text x={box.x + 19} y={bannerY + 18}>{#if banner.lu}<tspan class="sign">✗</tspan> {/if}<tspan class="strong">{name}</tspan> {tail}</text>
    </g>
  {/if}
</g>

<style>
  .tile {
    cursor: pointer;
    outline: none;
  }
  .tile rect {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .tile text {
    font-weight: 600;
  }
  .good rect {
    stroke: color-mix(in srgb, var(--ok) 55%, var(--surface));
  }
  .good .sign {
    fill: var(--ok);
  }
  .past rect {
    fill: color-mix(in srgb, var(--muted) 16%, var(--surface));
  }
  .past .sign,
  .unread .sign,
  .muted {
    fill: var(--muted);
  }
  .unread rect {
    stroke-dasharray: 4 3;
  }
  .warn rect {
    fill: color-mix(in srgb, var(--warn) 10%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .bad rect {
    fill: color-mix(in srgb, var(--bad) 9%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .info rect {
    fill: color-mix(in srgb, var(--text) 8%, var(--surface));
    stroke: var(--text);
    stroke-width: 2;
  }
  .warn .sign {
    fill: var(--warn-ink);
  }
  .bad .sign {
    fill: var(--bad-ink);
  }
  .tile:focus-visible rect {
    stroke: var(--accent);
    stroke-width: 3;
  }
  .cause rect {
    fill: var(--surface);
    stroke-width: 1;
  }
  .cause rect.wide {
    stroke-width: 2;
  }
  .strong {
    font-weight: 600;
  }
  .tie {
    stroke-width: 2;
  }
  .tie.warn,
  .cause.warn rect {
    stroke: var(--warn);
  }
  .tie.bad,
  .cause.bad rect {
    stroke: var(--bad);
  }
  .tie.info,
  .cause.info rect {
    stroke: var(--text);
  }
</style>
