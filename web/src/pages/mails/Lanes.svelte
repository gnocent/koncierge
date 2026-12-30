<script lang="ts">
  import { countsOf, cut as floor, kindOf, unsent } from './read.ts';
  // The drawing of the mails: a row per recipient or genre on the line of time, an envelope per mail (touching ones make a stack), a bar per
  // alert from its first to its last send, red and up to now when it has not arrived; in a crowd, those with nothing to look at are cells.
  import type { Lanes, Row } from './lanes.ts';
  import type { Item, Line } from './read.ts';
  import { shortTime } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { itemName } from './failure.ts';
  import { prefs } from '../../lib/prefs.svelte';
  import { pictos } from '../../lib/pictos';

  interface Props {
    geo: Lanes;
    /** Says of a count that its list was cut: it is then a floor. */
    short?: (col: Parameters<typeof floor>[2]) => boolean;
    width: number;
    name: (line: Line) => string;
    /** The period is a day: the ticks are hours. */
    hours: boolean;
    channel?: string;
    mail?: number;
    online: (line: Line) => void;
    onmails: (line: Line, items: Item[]) => void;
  }
  const say = (k: string, v?: Record<string, string>) => t(k as Key, v);
  let { geo, width, name, hours, channel, mail, online, onmails, short = () => false }: Props = $props();

  const date = (at: number) => new Intl.DateTimeFormat(prefs.lang, { day: '2-digit', month: '2-digit' }).format(at);
  const icon = (l: Line) => (l.genre ? (l.genre === 'alert' ? pictos.bell : pictos.mail) : l.channel?.kind === 'webhook' ? pictos.plug : pictos.mail);
  const kind = (l: Line) => {
    const k = kindOf(l);
    return k ? t(`mlb.kind.${k}`) : '';
  };
  const cut = (s: string, px: number) => {
    const max = Math.max(3, Math.floor(px / 7.4));
    const a = Array.from(s);
    return a.length <= max ? s : `${a.slice(0, max - 1).join('')}…`;
  };
  const key = (run: () => void) => (e: KeyboardEvent) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), run());

  const RANK: Record<string, number> = { lost: 4, refused: 3, unsure: 2, sending: 1 };
  /** Envelopes that touch are one, with their number and the state to look at first. */
  function stacks(row: Row) {
    const out: { x: number; items: Item[]; state: string }[] = [];
    for (const m of [...row.mails].sort((a, b) => a.x - b.x)) {
      const prev = out[out.length - 1];
      if (prev && m.x - prev.x < 24) prev.items.push(m.item);
      else out.push({ x: m.x, items: [m.item], state: 'sent' });
    }
    for (const s of out) s.state = s.items.reduce((w, i) => ((RANK[i.state] ?? 0) > (RANK[w] ?? 0) ? i.state : w), 'sent');
    return out;
  }
  const mailState = (s: string) => (s === 'refused' ? 'failed' : s === 'unsure' ? 'unknown' : s);
  const words = (l: Line) => {
    const c = countsOf(l, short);
    return [
      ...(c.late.n > 0 ? [{ tone: 'bad', text: tn('mlb.row.late', c.late.n, { n: c.late.text }) }] : []),
      ...(c.unsure.n > 0 ? [{ tone: 'warn', text: tn('mlb.row.unsure', c.unsure.n, { n: c.unsure.text }) }] : []),
      ...(c.held.n > 0 ? [{ tone: 'mute', text: tn('mlb.row.held', c.held.n, { n: c.held.text }) }] : []),
    ];
  };
  const sentOf = (l: Line) => tn('mlb.row.sent', l.sent, { n: countsOf(l, short).sent.text });
  const tip = (l: Line) =>
    [name(l), kind(l), l.channel?.gone ? t('mlb.row.gone') : '', l.channel?.addresses ? tn('mlb.row.addresses', l.channel.addresses) : ''].filter(Boolean).join(', ');
</script>

<svg viewBox={`0 0 ${width} ${geo.height}`} {width} height={geo.height} role="group" aria-label={t('mlb.question')} data-testid="sent-frise">
  <defs>
    <pattern id="mlb-late" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="7" height="7" fill="var(--surface)" /><rect width="3.5" height="7" fill="var(--bad)" opacity=".5" />
    </pattern>
  </defs>
  {#if geo.uncounted}
    <rect class="uncounted" x={geo.uncounted.x} y="22" width={geo.uncounted.w} height={geo.height - 22}><title>{t('mlb.key.uncounted')}</title></rect>
  {/if}
  {#each geo.ticks as k (k.at)}
    <path class="grid" d={`M${k.x} 22V${geo.height}`} />
    {#if geo.x1 - k.x > 44}<text class="m" x={k.x + 5} y="15">{hours ? shortTime(k.at) : date(k.at)}</text>{/if}
  {/each}
  <path class="now" d={`M${geo.x1} 22V${geo.height}`} />
  {#each geo.rows as row (row.line.key)}
    {@const l = row.line}
    {@const mid = row.y + row.h / 2}
    {@const bh = Math.min(30, row.h - 6)}
    {@const nw = geo.x0 - 30}
    {@const w = words(l)}
    <path class="sep" d={`M14 ${row.y}H${width - 14}`} />
    <g class="name" class:bad={l.tone === 'bad'} class:on={channel === l.key} role="button" tabindex="0" aria-pressed={channel === l.key} data-testid="sent-row" data-channel={l.key} onclick={() => online(l)} onkeydown={key(() => online(l))}>
      <title>{tip(l)}</title>
      <rect x="14" y={mid - bh / 2} width={nw} height={bh} rx="8" />
      <svg x="23" y={mid - 8} width="16" height="16" viewBox="0 0 24 24" fill="none" stroke-width="1.25">{@html icon(l)}</svg>
      <text class="b" x="46" y={mid + 4.5}>{cut(name(l), nw - 40 - (kind(l) ? 62 : 0))}</text>
      {#if kind(l)}<text class="m" x={4 + nw} y={mid + 4.5} text-anchor="end">{kind(l)}</text>{/if}
    </g>
    {#each row.columns ?? [] as c, i (i)}
      {#if c.n}
        {@const tall = Math.max(3, c.share * Math.min(row.h - 8, 30))}
        <rect class="col" x={c.x} y={mid + bh / 2 - tall} width={c.w} height={tall} rx="2"><title>{c.at === undefined ? tn('mlb.six', c.n) : tn('mlb.day', c.n, { day: date(c.at) })}</title></rect>
      {/if}
    {/each}
    {#each row.bars as b (b.item.key)}
      {@const a = b.item.alert}
      <a href={a ? `/c/${encodeURIComponent(a.cluster)}/alerts?a=${a.id}` : undefined} data-testid="sent-alert" data-episode={a?.id}>
        <title>{b.kind === 'late' ? t('mlb.bar.late', { subject: b.item.subject }) : b.kind === 'held' ? t('mlb.bar.held', { subject: b.item.subject }) : tn('mlb.bar.sent', b.item.sent, { subject: b.item.subject })}</title>
        {#if b.kind === 'late'}<rect class="late" x={b.x} y={mid - bh / 2 + 2} width={Math.max(8, b.w)} height={bh - 4} rx="4" />
        {:else}<rect class="bar" class:held={b.kind === 'held'} x={b.x} y={mid + Math.min(10, row.h / 4.5) - 4} width={b.w} height="8" rx="4" />{/if}
      </a>
    {/each}
    {#each stacks(row) as s (s.items[0].key)}
      {@const y = row.h > 30 ? mid - Math.min(9, row.h / 5) : mid}
      {@const run = () => onmails(l, s.items)}
      {@const on = s.items.some((i) => i.mail?.id === mail)}
      <g class="env {s.state}" class:on role="button" tabindex="0" aria-pressed={on} aria-label={`${name(l)}, ${itemName(s.items[0], say)}, ${s.state === 'lost' ? t('mlb.key.lost') : t(`compose.state.${mailState(s.state) as 'sent'}`)}${s.items.length > 1 ? `, ${t('compose.sent.stack', { n: s.items.length })}` : ''}`}
        data-testid="sent-mark" data-channel={l.key} data-state={mailState(s.state)} data-n={s.items.length} onclick={run} onkeydown={key(run)}>
        <title>{s.items.map((i) => itemName(i, say)).join('\n')}</title>
        <rect x={s.x - 11} y={y - 8} width="22" height="16" rx="3" />
        <path d={`M${s.x - 10} ${y - 6.5}l10 7.5l10 -7.5`} />
        {#if s.state === 'lost'}<path class="x" d={`M${s.x - 13} ${y + 10}L${s.x + 13} ${y - 10}`} />{/if}
        {#if s.items.length > 1}<circle cx={s.x + 12} cy={y - 7} r="8" /><text class="n" x={s.x + 12} y={y - 3}>{s.items.length}</text>{/if}
      </g>
    {/each}
    {#if !unsent(l) && (w.length === 0 || row.h > 33)}<text class="b" x={width - 18} y={w.length ? mid - 4 : mid + 4.5} text-anchor="end">{sentOf(l)}</text>{/if}
    {#if w.length}<text class="b {w[0].tone}" x={width - 18} y={row.h > 33 && !unsent(l) ? mid + 13 : mid + 4.5} text-anchor="end"><title>{w.map((x) => x.text).join(', ')}</title>{w[0].text}</text>{/if}
  {/each}
  {#if geo.cells.length}
    <text class="m" x="14" y={geo.cells[0].y - 8}>{tn('mlb.others', geo.cells.length)}</text>
    {@const top = Math.max(1, ...geo.cells.flatMap((c) => c.days.map((d) => d.n ?? 0)))}
    {#each geo.cells as c (c.line.key)}
      {@const mid = c.y + c.h / 2}
      {@const run = () => online(c.line)}
      <g class="cell" class:on={channel === c.line.key} role="button" tabindex="0" aria-pressed={channel === c.line.key} data-testid="sent-row" data-channel={c.line.key} onclick={run} onkeydown={key(run)}>
        <title>{tip(c.line)}, {sentOf(c.line)}</title>
        <rect class="hit" x={c.x} y={c.y} width={c.w} height={c.h} />
        <svg x={c.x} y={mid - 7} width="14" height="14" viewBox="0 0 24 24" fill="none" stroke-width="1.25">{@html icon(c.line)}</svg>
        <text x={c.x + 19} y={mid + 4.5}>{cut(name(c.line), (c.days[0]?.x ?? c.x + c.w) - c.x - 21)}</text>
        {#each c.days as d (d.at)}
          <rect class="day" class:none={!d.n} class:unmeasured={d.n === null} x={d.x} y={mid - Math.min(18, c.h - 4) / 2} width={d.w} height={Math.min(18, c.h - 4)} rx="2.5" style:fill-opacity={d.n ? 0.14 + 0.56 * Math.sqrt(d.n / top) : 1}>
            <title>{d.n === null ? t('mlb.day.unmeasured', { day: date(d.at) }) : tn('mlb.day', d.n, { day: date(d.at) })}</title>
          </rect>
        {/each}
        <text class="b" x={c.x + c.w} y={mid + 4.5} text-anchor="end">{countsOf(c.line, short).sent.text}</text>
      </g>
    {/each}
  {/if}
</svg>

<style>
  svg { display: block; }
  text { font-size: var(--t1); fill: var(--text); }
  .b { font-weight: 600; }
  .m { fill: var(--muted); }
  text.bad { fill: var(--bad); }
  text.warn { fill: var(--warn-ink); }
  text.mute { fill: var(--muted); }
  .grid { stroke: var(--border); }
  .now { stroke: var(--text); stroke-width: 1.5; }
  .sep { stroke: var(--border); opacity: 0.6; }
  .uncounted { fill: var(--muted); opacity: 0.08; }
  [role='button'] { cursor: pointer; }
  [role='button']:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .name rect { fill: var(--surface); stroke: var(--border-strong); }
  .name.bad rect { fill: color-mix(in srgb, var(--bad) 9%, var(--surface)); stroke: var(--bad); stroke-width: 2; }
  .name.on rect { stroke: var(--accent); stroke-width: 2; }
  .name :global(.k), .cell :global(.k) { stroke: var(--pic-line); }
  .name :global(.w), .cell :global(.w) { fill: var(--pic-paper); }
  .bar, .col { fill: color-mix(in srgb, var(--muted) 30%, var(--surface)); stroke: var(--muted); stroke-width: 0.9; }
  .bar.held { fill: var(--surface); stroke-dasharray: 3 2; }
  .late { fill: url(#mlb-late); stroke: var(--bad); stroke-width: 1.4; }
  .env rect { fill: var(--surface); stroke: var(--accent); stroke-width: 1.2; }
  .env path { fill: none; stroke: var(--accent); stroke-width: 1.3; }
  .env.lost rect { fill: color-mix(in srgb, var(--bad) 9%, var(--surface)); stroke: var(--bad); stroke-width: 2; }
  .env.lost path { stroke: var(--bad); }
  .env.lost .x { stroke-width: 2; }
  .env.refused rect { fill: color-mix(in srgb, var(--bad) 9%, var(--surface)); stroke: var(--bad); stroke-width: 2; }
  .env.refused path { stroke: var(--bad); }
  .env.unsure rect { stroke: var(--warn); stroke-width: 1.6; stroke-dasharray: 4 2.5; }
  .env.unsure path { stroke: var(--warn); }
  .env.sending rect { stroke: var(--muted); stroke-dasharray: 3 3; }
  .env.sending path { stroke: var(--muted); }
  .env.on rect { stroke-width: 2.6; }
  .env circle { fill: var(--accent); }
  .env .n { fill: #fff; font-weight: 700; text-anchor: middle; }
  .hit { fill: transparent; }
  .cell.on .hit { stroke: var(--accent); }
  .day { fill: var(--muted); }
  .day.none { fill: var(--border); }
  .day.unmeasured { fill: none; stroke: var(--border-strong); stroke-dasharray: 2 2; }
</style>
