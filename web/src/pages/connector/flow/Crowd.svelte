<script lang="ts">
  // A connector on several topics: a line each, those it is late on first. A sink then says who else reads them and where it writes; a
  // source has no box for the readers, its lines say them.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawRibbon from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Connector } from '../../../lib/api/ecosystem';
  import { outsideOf, taskWord } from '../../../lib/connectSay';
  import { count, date, kilo } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { unread as unreadOf } from '../top';
  import { blocked } from './facts';
  import { ageSaid, atLeast, delayWord, nothingLines } from './say';
  import { CROWD_OTHERS, CROWD_TOPICS, crowdFrame, sourceCrowdFrame, type Box } from './frame';
  import { dashed, fit, heads, legend, nobody, paints, outer, plain, reader, ribbon, speed, stop, SYSTEM_PICTO, writers, type Sign } from './Parts.svelte';
  import { crowdOf, delaySaid, rowsOf, type CrowdLine, type Row } from './table';

  let { connector: c, picked, onpick }: { connector: Connector; picked?: string; onpick: (name: string) => void } = $props();
  const words = { t, tn };

  const sink = $derived(c.type === 'sink');
  const d = $derived(crowdOf(c, CROWD_TOPICS));
  const lines = $derived(d.lines);
  const topics = $derived(c.flows?.length ?? 0);
  const running = $derived(c.tasks.filter((x) => x.state === 'RUNNING').length);
  const failed = $derived(c.state === 'FAILED' || c.tasks.some((x) => x.state === 'FAILED'));
  const system = $derived(outsideOf(c.outside, { t }) ?? t('csay.system.other'));
  const ownRows = $derived(rowsOf(c).filter((r) => r.own));
  const lateOwn = $derived(ownRows.filter((r) => delaySaid(r) === 'late').length);
  /** Its delay is not known on every topic: the count of the late ones is then a lower bound. */
  const blind = $derived(!!c.readers_cut || ownRows.some((r) => !['late', 'upToDate'].includes(delaySaid(r))));
  /** Its own reader over all its topics: the worst of its lines. */
  const own = $derived.by((): Row => {
    const lag = unreadOf(c), age = c.sink?.behind_ms ?? c.behind_ms;
    const health = (['bad', 'warn', 'ok'] as const).find((h) => lines.some((l) => l.own.health === h));
    return { ...lines[0].own, own: true, health, read: d.read, readPartial: d.readPartial, unread: lag, oldest: lag === 0 ? 0 : (age ?? null), oldestOpen: ownRows.some((r) => r.oldestOpen), loss: undefined };
  });
  const total = $derived(Math.max(d.readers.length, c.others?.total ?? 0));
  /** Over all the topics: how many others, and the late ones; a 0 late is not said when some may be missing. */
  const otherSaid = $derived.by(() => {
    const late = c.others?.late ?? d.readers.filter((r) => r.late).length;
    return d.missing && !late ? atLeast(tn('cflow.draw.otherOnly', total, { n: count(total) }), true, words, true)
      : atLeast(tn('cflow.draw.otherReaders', total, { n: count(total), late: count(late) }), d.missing, words, true);
  });
  const listed = $derived((c.others !== undefined || d.readers.length > 0) && !d.missing);
  const signs = (narrow: boolean): Sign[] => sink ? [
    { kind: 'ribbon', tint: 'produced', text: t('cflow.draw.sign.produced') },
    { kind: 'ribbon', tint: 'read', text: t('cflow.draw.sign.read') },
    { kind: 'ribbon', tint: 'bad', text: t('cflow.draw.sign.late') },
    { kind: 'waits', text: t('cflow.draw.sign.waits') },
    ...(lines.some((l) => l.own.read === null || l.made === null) ? [{ kind: 'unknown' as const, text: t('cflow.draw.sign.unknown') }] : []),
    { kind: 'ribbon', tint: 'plain', text: t(narrow ? 'cflow.draw.sign.sentShort' : 'cflow.draw.sign.sent') },
    { kind: 'words', text: t('cflow.draw.sign.thick') },
  ] : [
    { kind: 'ribbon', tint: 'plain', text: t('cflow.draw.sign.outside') },
    { kind: 'ribbon', tint: 'produced', text: t('cflow.draw.sign.written') },
    { kind: 'words', text: t('cflow.draw.sign.thick') },
  ];

  /** Under the name of a topic of a sink: who else reads it. */
  function beside(l: CrowdLine): string {
    if (l.others === null) return t('cflow.draw.readersUnread');
    const partial = !!l.flow.readers_partial;
    if (!l.others) return t(partial ? 'cflow.draw.readersUnread' : 'cflow.draw.onlyReader');
    if (l.late) return atLeast(tn('cflow.draw.othersLate', l.late, { n: count(l.late) }), l.unsent, words);
    if (l.judged && delaySaid(l.own) === 'late') return tn('cflow.draw.othersOk', l.others, { n: count(l.others) });
    return atLeast(tn('cflow.fig.others', l.others, { n: count(l.others) }), partial, words);
  }
  /** Under the name of a topic of a source. */
  function readersOf(l: CrowdLine): string {
    if (l.flow.no_reader) return t('cflow.draw.noGroup');
    if (l.others === null) return t('cflow.draw.readersUnread');
    const partial = !!l.flow.readers_partial;
    if (!l.others) return t(partial ? 'cflow.draw.readersUnread' : 'cflow.draw.noneKnown');
    return l.late ? atLeast(tn('cflow.draw.readersLate', l.late, { n: count(l.late) }), l.unsent, words) : atLeast(tn('cflow.draw.readers', l.others, { n: count(l.others) }), partial, words);
  }
  const restName = $derived(!d.rest ? '' : d.rest.upToDate ? tn('cflow.draw.restOk', d.rest.topics.length, { n: count(d.rest.topics.length) })
    : tn('cflow.draw.rest', d.rest.topics.length, { n: count(d.rest.topics.length) }));
  const restSay = $derived(!d.rest ? '' : d.rest.late ? t('cflow.draw.restLate', { late: atLeast(count(d.rest.late), d.unsent, words) }) : speed(d.rest.made));
  /** The share of what is produced that is read; null when either is not had. */
  const share = (made: number | null, read: number | null, waiting: number | null) =>
    made === null || read === null ? null : made > 0 ? Math.min(1, read / made) : waiting ? 0 : 1;

  /** Where ribbons of these widths land, one under the other around `y`. */
  function lands(widths: number[], y: number, gap = 1): number[] {
    let at = y - (widths.reduce((a, b) => a + b, 0) + gap * Math.max(0, widths.length - 1)) / 2;
    return widths.map((w) => {
      const mid = at + w / 2;
      at += w + gap;
      return mid;
    });
  }
</script>

<!-- Under 970 px, the names of the topics of a sink no longer fit beside their bar. -->
<DrawBox label={t('cflow.question')} minW={sink ? 970 : 835} minH={468}>
  {#snippet children(width, height)}
    <DrawDefs />
    {@render paints()}
    {#if sink}{@render sinks(width, height)}{:else}{@render sources(width, height)}{/if}
    {@render legend(signs(width < 1131), width, height - 36)}
  {/snippet}
</DrawBox>

{#snippet cardHead(b: Box, sub: string, cols: [number, string, boolean][])}
  {@render plain(b, undefined, false, 'url(#gd-body)')}
  <DrawPicto name="messages" x={b.x + 14} y={b.y + 11} size={26} />
  <text class="b" x={b.x + 50} y={b.y + 24} font-size="15">{tn('cflow.fig.topics', topics, { n: count(topics) })}</text>
  <text class="m" x={b.x + 50} y={b.y + 42}>{sub}</text>
  {#each cols as [x, text, end] (text)}<text class="m" {x} y={b.y + 42} text-anchor={end ? 'end' : undefined}>{text}</text>{/each}
{/snippet}

{#snippet line(b: Box, name: string, say: string, bad: boolean, to: number)}
  {@const m = b.y + b.h / 2}
  <rect x={b.x} y={b.y} width={b.w} height={b.h} rx="7" fill={bad ? 'color-mix(in srgb, var(--bad) 7%, var(--panel))' : 'var(--panel)'} stroke={bad ? 'var(--bad)' : 'var(--border)'} />
  {#if picked === name}<rect x={b.x + 2} y={b.y + 2} width={b.w - 4} height={b.h - 4} rx="5" fill="none" stroke="var(--accent)" stroke-width="2" />{/if}
  <text class="b" x={b.x + 9} y={m - 2}>{fit(name, to - b.x - 16, 13, true)}</text>
  <text class={bad ? 'bad' : 'm'} x={b.x + 9} y={m + 13} font-size="12">{fit(say, to - b.x - 16, 12)}</text>
{/snippet}

{#snippet bar(x: number, y: number, w: number, part: number | null)}
  {#if part === null}<rect {x} y={y - 6} width={w} height="12" rx="3.5" fill="url(#gd-missing)" stroke="var(--disk)" stroke-width="0.8" />
  {:else}
    {#if part > 0}<rect {x} y={y - 6} width={w * (part > 0.98 ? 1 : part)} height="12" rx="3.5" fill="url(#gt-read-chip)" stroke="var(--series-2)" stroke-width="0.8" />{/if}
    {#if part <= 0.98}<rect x={x + w * part + (part ? 1 : 0)} y={y - 6} width={w * (1 - part) - (part ? 1 : 0)} height="12" rx="3.5" fill="url(#cf-unread)" stroke="var(--bad)" stroke-width="0.8" />{/if}
  {/if}
{/snippet}

{#snippet sinks(width: number, height: number)}
  {@const f = crowdFrame(width, height, topics, total)}
  {@const narrow = width < 1131}
  {@const right = f.topic.x + f.topic.w - 14}
  {@const bw = (narrow ? 80 : 104) + Math.max(0, width - 1131) * 0.1}
  {@const bx = right - (narrow ? 64 : 70) - bw - 8}
  {@const rowH = f.rows[0].h + 2}
  {@const most = Math.max(0, ...lines.map((l) => l.made ?? 0), d.rest?.made ?? 0)}
  {@const k = d.made ? Math.min(((f.foot - f.topic.y) * 0.5) / d.made, (rowH - 6) / (most || 1)) : 0}
  {@const thick = (v: number | null) => Math.max(1.4, (v ?? 0) * k)}
  {@const all = [...lines.map((l) => ({ made: l.made, read: l.own.read, waits: l.own.unread, late: delaySaid(l.own) === 'late' })), ...(d.rest ? [{ made: d.rest.made, read: d.rest.read, waits: null, late: false }] : [])]}
  {@const from = lands(all.map((l) => thick(l.made)), f.topic.y + f.topic.h / 2, 9)}
  {@const boxes = d.readers.slice(0, f.others.length)}
  {@const rates = [...lines.map((l) => (r: string) => l.flow.readers?.find((x) => x.group === r && !x.own)), ...(d.rest ? [(r: string) => {
    const on = d.readers.find((x) => x.group === r)!.topics.filter((x) => d.rest!.topics.includes(x.topic));
    return on.length ? { rate: on.reduce((n, x) => n + (x.rate ?? 0), 0), health: undefined } : undefined;
  }] : [])]}
  <!-- What leaves each line: first to its own reader, then to the others shown. -->
  {@const leaves = all.map((l, i) => {
    const list = [...(l.read ? [{ to: -1, w: thick(l.read), late: l.late }] : []), ...boxes.flatMap((o, j) => {
      const r = rates[i](o.group);
      return r?.rate ? [{ to: j, w: Math.max(1.2, r.rate * k * 0.5), late: r.health === 'warn' || r.health === 'bad' }] : [];
    })];
    const ys = lands(list.map((x) => x.w), f.rows[i].y + f.rows[i].h / 2, 1.5);
    return list.map((x, n) => ({ ...x, from: ys[n], row: i }));
  }).flat()}
  {@const into = [-1, ...boxes.map((_, j) => j)].flatMap((j) => {
    const box = j < 0 ? f.own : f.others[j];
    const list = leaves.filter((x) => x.to === j);
    const ys = lands(list.map((x) => x.w), box.y + box.h / 2);
    return list.map((x, n) => ({ ...x, at: ys[n], x: box.x }));
  }).sort((a, b) => Number(a.to < 0) - Number(b.to < 0) || Number(a.late) - Number(b.late))}
  {@const sent = d.read}
  {@const mid = Math.max(f.outer.y + f.outer.h / 2, f.own.y + f.own.h / 2)}

  {@render heads([[f.writers.x, t('cflow.draw.head.writers')], [f.topic.x, t('cflow.draw.head.reads')], [f.own.x, t('cflow.draw.head.readersOf')], [f.outer.x, t('cflow.draw.head.writes')]])}
  {#each all as l, i (i)}
    {#if l.made === null}{@render dashed(f.writers.x + f.writers.w + 4, f.topic.x - 4, f.rows[i].y + f.rows[i].h / 2)}
    {:else}{@render slope(f.writers.x + f.writers.w - 1, from[i], f.topic.x, f.rows[i].y + f.rows[i].h / 2, thick(l.made), 'produced')}{/if}
  {/each}
  {@render writers(f.writers, c.producers, d.made, d.madePartial)}
  {@render cardHead(f.topic, lateOwn || !blind ? atLeast(t('cflow.draw.lateCount', { n: count(lateOwn) }), blind, words) : t('cflow.draw.lateUnknown'), [[bx, t('cflow.draw.readOfMade'), false], [right, t('cflow.draw.delay'), true]])}
  {#each into as r, i (i)}
    <DrawRibbon points={[{ x: f.topic.x + f.topic.w - 8, y: r.from, w: r.w }, { x: r.x, y: r.at, w: r.w }]} tint={r.late ? 'bad' : 'read'} strong={r.to < 0 || r.late} />
  {/each}

  {#each lines as l, i (l.topic)}
    {@const b = f.rows[i]}
    {@const y = b.y + b.h / 2}
    {@const is = delaySaid(l.own)}
    <DrawPick label={l.topic} pressed={picked === l.topic} onpick={() => onpick(l.topic)} data-testid="connector-flow-node">
      <g>
      <title>{l.topic}&nbsp;: {speed(l.made)}, {t('cflow.draw.read')} {speed(l.own.read)}</title>
      {@render line(b, l.topic, beside(l), is === 'late' || l.late > 0, bx)}
      {@render bar(bx, y, bw, share(l.made, l.own.read, l.own.unread))}
      <text class={is === 'late' ? 'b bad' : 'm'} x={right} y={y + 4.5} text-anchor="end">{delayWord(l.own, words, undefined, true)}</text>
      {#if blocked(l.own)}{@render stop(f.topic.x + f.topic.w, f.own.x - 2, y, 'var(--bad)')}{/if}
      </g>
    </DrawPick>
  {/each}
  {#if d.rest}
    {@const b = f.rows[lines.length]}
    {@const y = b.y + b.h / 2}
    <DrawPick label={restName} pressed={picked === '+rest'} onpick={() => onpick('+rest')} data-testid="connector-flow-rest">
      <g><title>{d.rest.topics.join(', ')}</title>
      {@render line(b, restName, restSay, d.rest.late > 0, bx)}
      {@render bar(bx, y, bw, share(d.rest.made, d.rest.read, d.rest.late))}
      {#if !d.rest.late}<text class="m" x={right} y={y + 4.5} text-anchor="end">{t(d.rest.upToDate ? 'cflow.draw.upToDate' : 'cflow.loss.unread')}</text>{/if}
      </g>
    </DrawPick>
  {/if}

  {@render reader(f.own, own, c.name, d.made, failed && d.read === 0 && !d.readPartial ? tn('cflow.draw.tasksIdle', c.tasks.length) : tn('cflow.draw.running', running), c.sink?.members, d.madePartial)}
  {#if total}
    <text class="m" x={f.own.x} y={f.own.y + f.own.h + 17}>{fit(otherSaid, f.own.w)}</text>
  {:else}
    {@const b = { x: f.own.x, y: f.own.y + f.own.h + 26, w: f.own.w, h: Math.min(120, f.foot - f.own.y - f.own.h - 26) }}
    {@render nobody(b, listed ? t('cflow.draw.nobodyElse') : t('cflow.draw.readersUnread'), listed ? [t('cflow.draw.noOtherGroup')] : [])}
  {/if}
  {#each boxes as o, i (o.group)}
    {@const b = f.others[i]}
    {@const m = b.y + b.h / 2}
    <DrawPick label={o.group} pressed={picked === `group:${o.group}`} onpick={() => onpick(`group:${o.group}`)} data-testid="connector-flow-reader">
      <g>
      <title>{o.group}&nbsp;: {o.topics.map((x) => x.topic).join(', ')}</title>
      {@render plain(b, o.late ? 'bad' : undefined, picked === `group:${o.group}`, 'var(--panel)')}
      <DrawPicto name="people" x={b.x + 10} y={m - 16} size={17} />
      <text class="b" x={b.x + 34} y={m - 3}>{fit(o.group, b.w - 42, 13, true)}</text>
      <text class="m" x={b.x + 34} y={m + 14}>{atLeast(tn('cflow.fig.topics', o.topics.length, { n: count(o.topics.length) }), d.unsent, words, true)}</text>
      <text class={o.late ? 'b bad' : 'm'} x={b.x + b.w - 12} y={m + 14} text-anchor="end">{o.late ? (o.oldest === null ? t('cflow.loss.ageUnknown') : ageSaid(o, words)) : t(o.judged && !d.unsent ? 'cflow.draw.upToDate' : 'cflow.fig.notAllJudged')}</text>
      </g>
    </DrawPick>
  {/each}
  {#if f.fold}
    <text class="m" x={f.fold.x + f.fold.w / 2} y={f.fold.y + 15} text-anchor="middle">{atLeast(tn('cflow.draw.moreReaders', total - boxes.length, { n: count(total - boxes.length) }), d.missing, words)}</text>
  {/if}

  {@const to = f.own.x + f.own.w}
  {#if sent === null}{@render dashed(to + 4, f.outer.x - 4, mid)}
  {:else if blocked(own)}{@render stop(to, f.outer.x - 2, mid, 'var(--disk)')}
  {:else}{@render ribbon(to - 1, f.outer.x, mid, thick(sent), 'plain')}{/if}
  {@render outer(f.outer, SYSTEM_PICTO[c.outside?.system ?? 'other'], system, c.outside?.place,
    sent === null ? [t('cflow.draw.whatItReceives'), t('cflow.draw.notKnown')] : blocked(own) ? nothingLines(c, own, words) : d.readPartial ? [speed(sent, true, true)] : [`≈ ${speed(sent)}`],
    blocked(own))}
{/snippet}

{#snippet sources(width: number, height: number)}
  {@const f = sourceCrowdFrame(width, height, topics)}
  {@const x = f.connector.x}
  {@const mid = f.outer.y + f.outer.h / 2}
  {@const right = f.topic.x + f.topic.w - 14}
  {@const rate = right - 96}
  {@const all = [...lines.map((l) => l.made), ...(d.rest ? [d.rest.made] : [])]}
  {@const k = d.made ? Math.min(((f.foot - f.topic.y) * 0.3) / d.made, (f.rows[0].h - 4) / Math.max(1, ...all.map((v) => v ?? 0))) : 0}
  {@const thick = (v: number | null) => Math.max(1.4, (v ?? 0) * k)}
  {@const from = lands(all.map(thick), mid, 1)}
  {@const trunk = Math.max(1.4, Math.min(45, (d.made ?? 0) * k))}

  {@render heads([[f.outer.x, t('cflow.draw.head.from')], [x, t('cflow.draw.head.connector')], [f.topic.x, t('cflow.draw.head.writes')]])}
  {#if d.made === null}{@render dashed(f.outer.x + f.outer.w + 4, x - 4, mid)}
  {:else}{@render ribbon(f.outer.x + f.outer.w - 1, x, mid, trunk, 'plain')}{/if}
  {#each all as made, i (i)}
    {@const y = f.rows[i].y + f.rows[i].h / 2}
    {#if made === null}{@render dashed(x + f.connector.w + 4, f.topic.x - 4, y)}
    {:else}{@render slope(x + f.connector.w - 1, from[i], f.topic.x + 6, y, thick(made), 'produced')}{/if}
  {/each}
  {@render outer(f.outer, SYSTEM_PICTO[c.outside?.system ?? 'other'], system, c.outside?.place, [d.made === null || d.madePartial ? speed(d.made, d.madePartial, true) : `≈ ${speed(d.made)}`], false)}
  {@render plain(f.connector, failed ? 'bad' : undefined, true, 'var(--panel)')}
  <DrawPicto name="plug" x={x + 14} y={mid - 60} size={24} />
  <text class="b" x={x + 46} y={mid - 46}>{fit(c.name, f.connector.w - 54, 13, true)}</text>
  <text class={failed ? 'bad' : 'm'} x={x + 46} y={mid - 27}>{taskWord(failed ? 'FAILED' : c.state, { t })}</text>
  <text class="m" x={x + 16} y={mid + 14}>{t('cflow.draw.writes')}</text>
  <text x={x + f.connector.w - 14} y={mid + 14} text-anchor="end">{speed(d.made, d.madePartial)}</text>
  <text class="m" x={x + 16} y={mid + 42}>{t('cflow.draw.tasks')}</text>
  <text x={x + f.connector.w - 14} y={mid + 42} text-anchor="end">{count(c.tasks.length)}</text>

  {@render cardHead(f.topic, (c.flows ?? []).some((x) => x.partitions === undefined) ? t('cflow.draw.partitionsUnread') : tn('cflow.fig.partitions', (c.flows ?? []).reduce((n, x) => n + x.partitions!, 0)), [[rate, t('cflow.draw.written'), true], [right, t('cflow.draw.delay'), true]])}
  {#each lines as l, i (l.topic)}
    {@const b = f.rows[i]}
    {@const y = b.y + b.h / 2}
    {@const read = !!l.others}
    {@const is = delaySaid(l.own)}
    <DrawPick label={l.topic} pressed={picked === l.topic} onpick={() => onpick(l.topic)} data-testid="connector-flow-node">
      <g>
      <title>{l.topic}{l.flow.kept === undefined ? '' : ` : ${kilo(l.flow.kept)}, ${t('cflow.draw.keptMessages')}`}</title>
      {@render line(b, l.topic, readersOf(l), l.late > 0, rate - 84)}
      <text x={rate} y={y + 4.5} text-anchor="end">{speed(l.made)}</text>
      <text class={read && is === 'late' ? 'b bad' : 'm'} x={right} y={y + 4.5} text-anchor="end">{read ? delayWord(l.own, words) : '–'}</text>
      </g>
    </DrawPick>
  {/each}
  {#if d.rest}
    {@const b = f.rows[lines.length]}
    <DrawPick label={restName} pressed={picked === '+rest'} onpick={() => onpick('+rest')} data-testid="connector-flow-rest">
      <g><title>{d.rest.topics.join(', ')}</title>
      {@render line(b, tn('cflow.draw.rest', d.rest.topics.length, { n: count(d.rest.topics.length) }), d.rest.late ? t('cflow.draw.restLate', { late: count(d.rest.late) }) : '', d.rest.late > 0, rate - 84)}
      <text x={rate} y={b.y + b.h / 2 + 4.5} text-anchor="end">{speed(d.rest.made)}</text>
      </g>
    </DrawPick>
  {/if}
{/snippet}

{#snippet slope(x0: number, y0: number, x1: number, y1: number, w: number, tint: 'produced' | 'read')}
  <DrawRibbon points={[{ x: x0, y: y0, w }, { x: x1, y: y1, w }]} {tint} strong />
{/snippet}
