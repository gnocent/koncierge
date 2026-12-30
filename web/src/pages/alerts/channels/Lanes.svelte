<script lang="ts">
  import { room as measured } from '../../../lib/room';
  // The channels drawn: what rang at the left, a ribbon to the door of each channel, the least gravity it hears, its reminder,
  // then to its address. What does not get through is seen where it stops. Beyond five, each channel is a line.
  import type { Snippet } from 'svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import type { ChannelEntry } from '../../../lib/channels';
  import { fitLines, textWidth } from '../../../lib/fitText';
  import { num } from '../../../lib/format';
  import { ribbon } from '../../../lib/groupDraw';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { crowd, CROWD, frame, type Lane, type Ribbon } from './frame';
  import { GRAVITIES, type Channel, type Day, type Screen } from './read';
  import { every, nameOf, rungSaid, receivedWords, stateWords, type Words } from './top';
  import { goDuration } from './write';

  interface Props {
    screen: Screen;
    chosen?: string;
    words: Words;
    canWrite: boolean;
    onpick: (id: string) => void;
    onset: (channel: Channel, change: Partial<ChannelEntry>) => void;
    /** Where the teams are given a channel. */
    teams: string;
    /** What stands between the drawing and its key. */
    children: Snippet;
  }
  let { screen, chosen, words, canWrite, onpick, onset, teams, children }: Props = $props();

  let width = $state(0);
  const crowded = $derived(screen.channels.length > CROWD);
  let room = $state(0);
  const laid = (height: number) => (crowded ? crowd : frame)(screen.channels, { width, height, bare: !!screen.bare?.length });
  const least = $derived(laid(0).height);
  const f = $derived(laid(room));
  const OPACITY = { severe: 0.95, warn: 0.75, info: 0.5 };

  const font = (px: number, weight = 400) => `${weight} ${px}px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const cut = (text: string, avail: number, px = 13, weight = 400) => (width ? fitLines(text, Math.max(0, avail), font(px, weight), 1) : text);
  const at = (ms: number) => (new Date(ms).toDateString() === new Date(screen.at).toDateString() ? words.hour(ms) : words.day(ms));

  function path(r: Ribbon): string {
    const [[x0, y0], [x1, y1]] = [r.from, r.to];
    if (r.w) return ribbon([{ x: x0, y: y0, w: r.w }, { x: x1, y: y1, w: r.w }]).body;
    const m = (x0 + x1) / 2;
    return `M${x0} ${y0}C${m} ${y0} ${m} ${y1} ${x1} ${y1}`;
  }
  const lines = $derived(f.ribbons.map((r) => ({ d: path(r), r })));

  /** What a channel hears: everything for a common one, what its team owns on this cluster otherwise. */
  function hears(c: Channel): { text: string; tip?: string } {
    if (!c.team) {
      const scope = screen.out?.scope;
      return { text: scope?.all ? tn('chan.draw.all', scope.clusters) : t('chan.draw.all.bare') };
    }
    const owns = [c.owned?.topics ? tn('chan.draw.topics', c.owned.topics) : '', c.owned?.groups ? tn('chan.draw.groups', c.owned.groups) : ''].filter(Boolean);
    return owns.length ? { text: t('chan.draw.owns', { what: owns.join(t('chan.draw.and')) }), tip: t('chan.draw.owns.tip') } : { text: '' };
  }
  const head = (c: Channel) => (c.tone === 'bad' ? t('chan.draw.downSince', { at: at(c.out?.failing?.since ?? screen.at) }) : c.tone === 'ok' ? t('chan.draw.up') : stateWords(c, screen, words).head);
  const kindOf = (c: Channel) => (c.setting.kind === 'webhook' ? 'plug' : 'mail');
  // A gravity heads its box and its blocks: it takes a capital there.
  const gravity = (g: (typeof GRAVITIES)[number]) => t(`events.severity.${g}` as Key).replace(/^./, (x) => x.toUpperCase());
  const most = (days: Day[]) => Math.max(1, ...days.map((d) => d.sent ?? 0));
  const blocks = (lane: Lane, c: Channel) => ({ named: nameOf(c, words), room: lane.w - 40 - textWidth(head(c), font(13, 600)) - 24 });
  const rang = $derived(screen.countedSince === undefined ? t(crowded && f.narrow ? 'chan.crowd.rang' : 'chan.draw.rang') : t('chan.draw.rangSince', { at: at(screen.countedSince) }));
  const reminderSaid = (ms: number) => every(ms, words);
  const typeSaid = (c: Channel) => (c.setting.kind === 'webhook' ? t(`al.ch.type.${c.setting.type || 'generic'}` as Key) : t('chan.d.mail'));
  const told = (c: Channel) => [stateWords(c, screen, words).head, ...stateWords(c, screen, words).more].join(' · ');
  /** At the end of a line: what waits where the way is cut, else what left. */
  function count(c: Channel): string {
    if (c.kind === 'unread') return t('chan.d.notRead');
    if (c.tone === 'bad') return c.waiting ? tn('chan.waiting', c.waiting) : c.givenUp ? tn('chan.givenUp', c.givenUp) : c.lost ? tn('chan.lost', c.lost) : t('chan.crowd.nothing');
    return c.sent ? num(c.sent) : t('chan.crowd.nothing');
  }
</script>

{#snippet block(x: number, y: number, w: number, h: number, text: string, on: boolean, start: number)}
  <rect class="block" class:on {x} {y} width={w} height={h} rx="6" />
  <text class="t" class:on x={start ? x + start : x + w / 2} y={y + h / 2 + 4.5} text-anchor={start ? 'start' : 'middle'}>{text}</text>
{/snippet}

{#snippet sign(g: (typeof GRAVITIES)[number], x: number, y: number)}
  {#if g === 'severe'}<rect class="sign" x={x + 2} y={y + 2} width="12" height="12" rx="1" />
  {:else if g === 'warn'}<path class="sign" d={`M${x + 8} ${y + 1}L${x + 15.5} ${y + 14.5}H${x + 0.5}Z`} />
  {:else}<circle class="ring" cx={x + 8} cy={y + 8} r="5.4" />{/if}
{/snippet}

<DrawDefs />
<svg width="0" height="0" aria-hidden="true" style="position:absolute">
  <linearGradient id="chan-flow" x1="0" x2="1"><stop offset="0" stop-color="var(--accent)" stop-opacity="0.3" /><stop offset="1" stop-color="var(--accent)" stop-opacity="0.65" /></linearGradient>
  <linearGradient id="chan-late" x1="0" x2="1"><stop offset="0" stop-color="var(--accent)" stop-opacity="0.5" /><stop offset="1" stop-color="var(--bad)" stop-opacity="0.8" /></linearGradient>
</svg>
<div class="scroll" style:min-height="{least}px" {@attach measured((w, h) => { width = w; room = h; })}>
  {#if width}
    <svg viewBox={`0 0 ${f.width} ${f.height}`} width={f.width} height={f.height} role="group" aria-label={t('chan.question')} data-testid="channels-drawing">
      <text class="m" x={f.columns.rings} y="22">{rang}<title>{t('chan.draw.rang.tip')}</title></text>
      {#if crowded}
        {@const first = f.lanes[0]}
        <text class="m" x={f.columns.channel} y="22">{t('chan.col.channel')}</text>
        <text class="m" x={first.gates[0].x} y="22">{t('chan.d.min')}</text>
        {#if first.gates[2].x + first.gates[2].w + 70 < first.reminders[0].x}<text class="m" x={first.reminders[0].x - 10} y="22" text-anchor="end">{t('chan.draw.reminder')}<title>{t('chan.draw.reminder.tip')}</title></text>{/if}
        {#each first.reminders as r (r.ms)}<text class="m" x={r.x + r.w / 2} y="22" text-anchor="middle">{reminderSaid(r.ms)}</text>{/each}
        <text class="m" x={f.columns.to} y="22">{t('chan.draw.toHead')}</text>
        <text class="m" x={first.to.x + first.to.w - 11} y="22" text-anchor="end">{t('chan.crowd.sent')}</text>
      {:else}
        <text class="m" x={f.columns.channel} y="22">{t('chan.draw.channelHead')}</text>
        <text class="m" x={f.columns.to} y="22">{t('chan.draw.toHead')}</text>
      {/if}

      {#each f.lanes as lane (lane.id)}
        {@const pad = crowded ? 3 : 4}
        {#if lane.id === chosen}<rect class="chosen" x={lane.x - 4} y={lane.y - pad} width={lane.to.x + lane.to.w - lane.x + 8} height={lane.h + 2 * pad} rx={crowded ? 9 : 14} />{/if}
        <rect class="box" class:down={lane.down} x={lane.x} y={lane.y} width={lane.w} height={lane.h} rx={crowded ? 7 : 11} />
      {/each}

      {#each lines as { d, r }, i (i)}
        {#if r.w}<path {d} fill="url(#chan-flow)" opacity={OPACITY[r.gravity]} />{:else}<path class="nothing" {d} />{/if}
      {/each}

      {#each f.rings as box (box.gravity)}
        {@const rung = rungSaid(screen, box.gravity, words)}
        {@const c = box.y + box.h / 2}
        <rect class="paper" x={box.x} y={box.y} width={box.w} height={box.h} rx="11" />
        {@render sign(box.gravity, box.x + 12, c - 41)}
        <text class="b big" x={box.x + 36} y={c - 28}>{gravity(box.gravity)}</text>
        <text class="b fig" x={box.x + 12} y={c + 3}>{rung.count === null ? '–' : num(rung.count)}</text>
        <text class="m" x={box.x + 12} y={c + 22}>{rung.label}</text>
        {#if rung.where}<text class="m" x={box.x + 12} y={c + 41}>{rung.where}</text>{/if}
      {/each}

      {#each crowded ? f.lanes : [] as lane (lane.id)}
        {@const c = screen.channels.find((x) => x.id === lane.id)!}
        {@const named = nameOf(c, words)}
        {@const to = lane.to}
        {@const said = count(c)}
        {@const saidW = width ? textWidth(said, font(13, 600)) : 0}
        <DrawPick label={named} pressed={lane.id === chosen} onpick={() => onpick(c.id)} data-testid="alert-channel" data-channel={c.id}>
          <rect class="hit" x={lane.x} y={lane.y} width={lane.gates[0].x - lane.x - 4} height={lane.h} />
          <DrawPicto name={kindOf(c)} x={lane.x + 8} y={lane.mid - 8} size={16} />
          <text class="b" x={lane.x + 30} y={lane.mid + 4.5}>{cut(named, lane.gates[0].x - lane.x - 36, 13, 600)}<title>{`${named}, ${typeSaid(c)} · ${told(c)}`}</title></text>
        </DrawPick>
        {#each lane.gates as gate (gate.gravity)}
          {#snippet face()}
            <rect class="block" class:on={gate.least} x={gate.x} y={gate.y} width={gate.w} height={gate.h} rx="5" />
            <g transform={`translate(${gate.x + gate.w / 2 - 6.4} ${gate.y + gate.h / 2 - 6.4}) scale(.8)`}>{@render sign(gate.gravity, 0, 0)}</g>
          {/snippet}
          <g opacity={gate.pass ? 1 : 0.34}>
            {#if canWrite}
              <DrawPick label={`${named}, ${t('chan.d.min')} ${t(`events.severity.${gate.gravity}` as Key)}`} pressed={gate.least} onpick={() => onset(c, { min_severity: gate.gravity })} data-testid={`channel-min-${c.id}-${gate.gravity}`}>{@render face()}</DrawPick>
            {:else}
              <g data-testid={gate.least ? 'channel-min-read' : undefined}>{@render face()}</g>
            {/if}
          </g>
        {/each}
        {#each lane.reminders as r (r.ms)}
          {#snippet face()}
            <rect class="block" class:on={r.on} x={r.x} y={r.y} width={r.w} height={r.h} rx="5" />
            {#if r.on}<circle class="dot" cx={r.x + r.w / 2} cy={lane.mid} r="3.2" />{/if}
          {/snippet}
          {#if canWrite}
            <DrawPick label={`${named}, ${t('chan.draw.reminder')} ${reminderSaid(r.ms)}`} pressed={r.on} onpick={() => onset(c, { reminder: goDuration(r.ms) })} data-testid={`channel-every-${c.id}-${r.ms}`}>{@render face()}</DrawPick>
          {:else}
            <g data-testid={r.on ? 'channel-every-read' : undefined}>{@render face()}</g>
          {/if}
        {/each}
        {#if lane.flat}
          <path d={ribbon([{ x: lane.flat.x, y: lane.mid, w: lane.flat.h }, { x: lane.flat.x + lane.flat.w, y: lane.mid, w: lane.flat.h }]).body} fill={`url(#chan-${lane.down ? 'late' : 'flow'})`} opacity="0.75" />
          {#if !lane.down}<path d={ribbon([{ x: lane.x + lane.w, y: lane.mid, w: lane.flat.h }, { x: to.x, y: lane.mid, w: lane.flat.h }]).body} fill="url(#chan-flow)" opacity="0.75" />{/if}
        {/if}
        {#if lane.cut}
          {@const mx = (lane.cut.x1 + lane.cut.x2) / 2}
          <path class="cut" d={`M${lane.cut.x1} ${lane.cut.y}H${lane.cut.x2}`} />
          <circle class="cross" cx={mx} cy={lane.cut.y} r="9" />
          <path class="x" d={`M${mx - 3.2} ${lane.cut.y - 3.2}l6.4 6.4m0 -6.4l-6.4 6.4`} />
        {/if}
        <rect class="box to" class:down={lane.down} x={to.x} y={to.y} width={to.w} height={to.h} rx="7" />
        <text class="t" x={to.x + 11} y={lane.mid + 4.5} data-testid="channel-dest">{cut(c.setting.destination.replace(/^https?:\/\//, ''), to.w - saidW - 30)}<title>{c.setting.destination}</title></text>
        <text class={c.kind === 'unread' ? 'm' : `b ${c.tone}`} x={to.x + to.w - 11} y={lane.mid + 4.5} text-anchor="end" data-testid="channel-state">{said}<title>{told(c)}</title></text>
        {#if lane.down && c.out?.failing}<rect class="hit" x={lane.cut!.x1} y={lane.y} width={lane.cut!.x2 - lane.cut!.x1} height={lane.h} data-testid="channel-failing"><title>{t(`al.reason.${c.out.failing.reason}` as Key)}</title></rect>{/if}
      {/each}

      {#each crowded ? [] : f.lanes as lane (lane.id)}
        {@const c = screen.channels.find((x) => x.id === lane.id)!}
        {@const named = blocks(lane, c)}
        {@const name = cut(named.named, named.room, 15, 600)}
        {@const what = hears(c)}
        {@const whatX = lane.x + 52 + (width ? textWidth(name, font(15, 600)) : 0)}
        <DrawPick label={named.named} pressed={lane.id === chosen} onpick={() => onpick(c.id)} data-testid="alert-channel" data-channel={c.id}>
          <rect class="hit" x={lane.x} y={lane.y} width={lane.w} height="32" />
          <DrawPicto name={kindOf(c)} x={lane.x + 12} y={lane.y + 8} size={20} />
          <text class="b big" x={lane.x + 40} y={lane.y + 23}>{name}</text>
          <text class="m" x={whatX} y={lane.y + 23}>{cut(what.text, lane.x + named.room + 36 - whatX)}{#if what.tip}<title>{what.tip}</title>{/if}</text>
        </DrawPick>
        <text class="m {c.tone}" x={lane.x + lane.w - 13} y={lane.y + 23} text-anchor="end">{head(c)}</text>

        {#each lane.gates as gate (gate.gravity)}
          {#snippet face()}
            {@render block(gate.x, gate.y, gate.w, gate.h, gravity(gate.gravity), gate.least, 29)}
            {@render sign(gate.gravity, gate.x + 8, gate.y + gate.h / 2 - 8)}
          {/snippet}
          {#if canWrite}
            <DrawPick label={`${named.named}, ${t('chan.d.min')} ${t(`events.severity.${gate.gravity}` as Key)}`} pressed={gate.least} onpick={() => onset(c, { min_severity: gate.gravity })} data-testid={`channel-min-${c.id}-${gate.gravity}`}>{@render face()}</DrawPick>
          {:else}
            <g data-testid={gate.least ? 'channel-min-read' : undefined}>{@render face()}</g>
          {/if}
        {/each}

        {#if !width || lane.reminders[0].x - 8 - textWidth(t('chan.draw.reminder'), font(13)) > lane.gates[0].x + lane.gates[0].w}
          <text class="m" x={lane.reminders[0].x - 8} y={lane.reminders[0].y + 16.5} text-anchor="end">{t('chan.draw.reminder')}<title>{t('chan.draw.reminder.tip')}</title></text>
        {/if}
        {#each lane.reminders as r (r.ms)}
          {@const said = reminderSaid(r.ms)}
          {#if canWrite}
            <DrawPick label={`${named.named}, ${t('chan.draw.reminder')} ${said}`} pressed={r.on} onpick={() => onset(c, { reminder: goDuration(r.ms) })} data-testid={`channel-every-${c.id}-${r.ms}`}>{@render block(r.x, r.y, r.w, r.h, said, r.on, 0)}</DrawPick>
          {:else}
            <g data-testid={r.on ? 'channel-every-read' : undefined}>{@render block(r.x, r.y, r.w, r.h, said, r.on, 0)}</g>
          {/if}
        {/each}

        {#if lane.flat}<path d={ribbon([{ x: lane.flat.x, y: lane.mid, w: lane.flat.h }, { x: lane.flat.x + lane.flat.w, y: lane.mid, w: lane.flat.h }]).body} fill={`url(#chan-${lane.down ? 'late' : 'flow'})`} opacity="0.75" />{/if}
        {#if lane.cut}
          {@const mx = (lane.cut.x1 + lane.cut.x2) / 2}
          {#each lane.waiting as box, q (q)}
            <rect class="envelope" x={box.x} y={box.y} width={box.w} height={box.h} rx="6" />
            <DrawPicto name={'mail'} x={box.x + 4.5} y={box.y + 3.5} size={15} />
          {/each}
          <text class="b bad" x={(lane.waiting.at(-1)?.x ?? lane.cut.x1 - 30) - 9} y={lane.mid + 4.5} text-anchor="end">{c.waiting ? tn('chan.waiting', c.waiting) : c.givenUp ? tn('chan.givenUp', c.givenUp) : c.lost ? tn('chan.lost', c.lost) : ''}</text>
          <path class="cut" d={`M${lane.cut.x1} ${lane.cut.y}H${lane.cut.x2}`} />
          <circle class="cross" cx={mx} cy={lane.cut.y} r="11" />
          <path class="x" d={`M${mx - 4} ${lane.cut.y - 4}l8 8m0 -8l-8 8`} />
        {/if}

        {@const to = lane.to}
        <rect class="box to" class:down={lane.down} x={to.x} y={to.y} width={to.w} height={to.h} rx="11" />
        <DrawPicto name={'people'} x={to.x + 11} y={to.y + 8} size={20} />
        <text class="b" x={to.x + 38} y={to.y + 23} data-testid="channel-dest">{cut(c.setting.destination, to.w - 48, 13, 600)}<title>{c.setting.destination}</title></text>
        {#if lane.down}
          {@const fail = c.out?.failing}
          <text class="b bad big" x={to.x + 13} y={to.y + 47}>{t('chan.draw.received')}</text>
          <text class="bad" x={to.x + 13} y={to.y + 66} data-testid="channel-failing">{cut(fail ? t(`al.reason.${fail.reason}` as Key) : '', to.w - 26)}</text>
          {#if fail?.tries !== undefined && fail.max}
            {#each Array.from({ length: fail.max }, (_, q) => q) as q (q)}
              <rect class="try" class:done={q < fail.tries} x={to.x + 13 + (q * (to.w - 26)) / fail.max} y={to.y + 76} width={Math.max(1, (to.w - 26) / fail.max - 2)} height="9" rx="1" />
            {/each}
            <text class="m" x={to.x + 13} y={to.y + 103}>{t(f.narrow ? 'chan.draw.retryShort' : 'chan.draw.retry', { tries: fail.tries, max: fail.max, at: at(fail.next ?? screen.at) })}</text>
          {/if}
        {:else if c.days}
          {@const top = most(c.days)}
          {@const bx = to.x + (f.narrow ? 92 : 106)}
          {@const bw = to.w - (f.narrow ? 101 : 117)}
          <text class="b fig" x={to.x + 13} y={to.y + 52}>{num(c.sent)}</text>
          <text class="m" x={to.x + 13} y={to.y + 71}>{tn('chan.draw.messages', c.sent)}</text>
          {#each c.days as d, i (d.from)}
            {@const h = d.sent === null ? 9 : d.sent ? Math.max(3, ((to.h - 78) * d.sent) / top) : d.failing ? 3 : 0}
            <rect class={d.sent === null ? 'uncounted' : 'day'} class:failing={d.failing} x={bx + (i * bw) / 7} y={to.y + to.h - 42 - h} width={bw / 7 - 3} height={h} rx="2" data-testid="channel-sends-day">
              <title>{t('chan.draw.day', { d: words.day(d.from), n: d.sent === null ? t('chan.draw.key.uncounted') : num(d.sent) })}</title>
            </rect>
          {/each}
          <path class="axis" d={`M${bx} ${to.y + to.h - 42}H${bx + bw - 3}`} />
          {@const foot = receivedWords(c, screen, words)}
          <text class="m" class:warn={foot.warn} x={to.x + 13} y={to.y + to.h - 14} data-testid="channel-state">{cut(foot.text, to.w - 26)}</text>
        {:else}
          <text class="m" x={to.x + 13} y={to.y + 52} data-testid="channel-state">{t('chan.state.unread')}</text>
          <rect class="uncounted" x={to.x + 13} y={to.y + 62} width={to.w - 26} height="14" rx="3" />
        {/if}
      {/each}

      {#if f.bare && screen.bare}
        {@const b = f.bare}
        {@const names = screen.bare.map((x) => x.name).join(', ')}
        {@const common = screen.channels.some((c) => !c.team)}
        <rect class="free" x={b.x} y={b.y} width={b.w} height={b.h} rx="9" />
        <DrawPicto name={'team'} x={b.x + 13} y={b.y + 7} size={16} />
        <text class="t" x={b.x + 40} y={b.y + 19.5}>{cut(`${tn('chan.draw.bare', screen.bare.length, { names })} : ${t(common ? 'chan.draw.bare.common' : 'chan.draw.bare.nobody')}`, b.w - 150)}<title>{names}</title></text>
        <a href={teams}><text class="go" x={b.x + b.w - 13} y={b.y + 19.5} text-anchor="end">{t('chan.link.teams')}</text></a>
      {/if}
    </svg>
  {/if}
</div>
{@render children()}
<p class="key">
  <span><i class="k-flow"></i>{t('chan.draw.key.alerts')}</span>
  {#if !crowded}<span><i class="k-none"></i>{t('chan.draw.key.none')}</span>{/if}
  <span><i class="k-on"></i>{t('chan.draw.key.on')}</span>
  <span><i class="k-down"></i>{t('chan.draw.key.down')}</span>
  {#if !crowded && screen.countedSince !== undefined}<span><i class="k-blind"></i>{t('chan.draw.key.uncounted')}</span>{/if}
</p>

<style>
  .scroll {
    position: relative;
    flex: 1 0 auto;
    overflow-y: hidden;
    overflow-x: auto;
    min-width: 0;
  }
  svg {
    position: absolute;
    display: block;
    font-size: var(--t2);
  }
  text {
    fill: var(--text);
  }
  .m {
    fill: var(--muted);
  }
  .b,
  .t.on,
  .go {
    font-weight: 600;
  }
  .big {
    font-size: var(--t3);
  }
  .fig {
    font-size: var(--t4);
  }
  .bad {
    fill: var(--bad-ink);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .t.on,
  .go {
    fill: var(--accent);
  }
  .picto {
    fill: none;
    stroke-width: 1.25;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .paper,
  .block,
  .free,
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box:not(.to) {
    fill: url(#gd-body);
  }
  .box.down {
    fill: url(#gd-stripe-bad);
    fill-opacity: 0.18;
    stroke: var(--bad);
    stroke-width: 2;
  }
  .block.on,
  .chosen {
    fill: var(--accent-soft);
    stroke: var(--accent);
    stroke-width: 1.8;
  }
  .chosen {
    fill-opacity: 0.35;
  }
  .free {
    stroke-dasharray: 5 4;
  }
  .hit {
    fill: transparent;
  }
  .sign {
    fill: var(--rack-n);
  }
  .ring {
    fill: none;
    stroke: var(--rack-n);
    stroke-width: 2;
  }
  .dot {
    fill: var(--accent);
  }
  .nothing,
  .axis {
    fill: none;
    stroke: var(--border-strong);
    stroke-width: 1.2;
  }
  .envelope,
  .cross {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 1.4;
  }
  .cut {
    stroke: var(--bad);
    stroke-width: 1.6;
    stroke-dasharray: 4 4;
  }
  .x {
    fill: none;
    stroke: var(--bad);
    stroke-width: 2.2;
    stroke-linecap: round;
  }
  .try {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .try.done {
    fill: url(#gd-stripe-bad);
    stroke: var(--bad);
  }
  .day {
    fill: url(#gt-produced-bed);
    stroke: var(--series-1);
  }
  .day.failing {
    fill: url(#gt-bad-bed);
    stroke: var(--bad);
  }
  .uncounted {
    fill: url(#gd-missing);
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: 0;
    padding: var(--s2) var(--s3);
    border-top: 1px solid var(--border);
    color: var(--muted);
    font-size: var(--t2);
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .key i {
    width: 24px;
    height: 11px;
    border-radius: var(--r1);
  }
  .k-flow {
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 20%, transparent), color-mix(in srgb, var(--accent) 65%, transparent));
  }
  .key .k-none {
    height: 0;
    border-top: 1.5px solid var(--border-strong);
  }
  .k-on {
    border: 2px solid var(--accent);
    background: var(--accent-soft);
  }
  .k-down {
    border: 2px solid var(--bad);
  }
  .k-blind {
    border: 1px solid var(--border-strong);
    background: repeating-linear-gradient(45deg, var(--border-strong) 0 2px, var(--surface) 2px 5px);
  }
</style>
