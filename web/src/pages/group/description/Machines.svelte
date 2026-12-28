<script lang="ts">
  // On the right: the machines of each rack, their members and what each holds; without any member, the empty place.
  import { zoomable } from '../zoom.svelte';
  import { readable as readableOf } from '../activity/facts';
  import { lateTone } from '../../../lib/groupHolder';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { textWidth, fitMiddle } from '../../../lib/fitText';
  import type { Chosen } from '../../../lib/groupChoice';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, kilo, list, per, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { assignWords } from '../../../lib/topologyText';
  import type { Leader } from '../../../lib/api';
  import { tip } from '../../../lib/tip';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Chip from './Chip.svelte';
  import type { Chip as ChipBox, DescriptionPlan, Panel, Seat } from './plan';

  const zoomAt = zoomable();
  let { p, model, part, leader, epoch, chosen, onpick, lost = false }: { lost?: boolean; p: DescriptionPlan; model: GroupModel; part: 'back' | 'front'; leader: Leader | undefined; epoch: number | null; chosen: Chosen | null; onpick: (c: Chosen) => void } = $props();

  const font = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const on = (kind: Chosen['kind'], key: string) => chosen?.kind === kind && chosen.key === key;

  function note(m: Panel): string {
    if (m.late) return t('gdescription.machine.unread', { n: kilo(m.lag) });
    if (m.part && m.also.length) return t('gdescription.machine.also', { racks: list(m.also) });
    if (m.part) return tn('gdescription.machine.part', m.seats.length, { total: m.machine.members.length });
    return p.idle ? '' : t('gdescription.reads', { v: per(m.read) });
  }
  function head(m: Panel, rack: string | null) {
    const said = note(m);
    const room = m.x1 - m.x0 - 36 - 12 - (said ? textWidth(said, `${m.late ? 600 : 400} 13px ${font()}`) + 12 : 0);
    const where = rack ? (p.narrow ? rack : t('gdescription.rack', { rack })) : '';
    const wide = where ? textWidth(where, `13px ${font()}`) + 12 : 0;
    const host = fitMiddle(m.machine.host, room - (room - wide > 90 ? wide : 0), `600 15px ${font()}`);
    const at = textWidth(host, `600 15px ${font()}`) + 12;
    return { said, host, at, where: at + wide - 12 <= room ? where : '' };
  }

  function beside(c: ChipBox): { text: string; tone: string } {
    const r = c.row;
    if (c.how === 'keeps') return { text: t(p.narrow ? 'gdescription.seat.keepsShort' : 'gdescription.seat.keeps'), tone: 'b warn' };
    if (c.how === 'waits') return { text: t(p.narrow ? 'gdescription.seat.waitsShort' : 'gdescription.seat.waits'), tone: 'm' };
    if (r.late) return { text: t(p.narrow ? 'gdescription.seat.ofShort' : 'gdescription.seat.of', { read: per(r.read, r.produced), produced: per(r.produced) }), tone: lateTone(r) ?? 'bad' };
    if (r.undated) return { text: t('gdescription.unmeasured'), tone: 'm' };
    return { text: p.idle ? t('gdescription.seat.nothing') : t('gdescription.reads', { v: per(r.read) }), tone: 'm' };
  }
  function under(s: Seat): { text: string; tone: string } | null {
    const m = s.member;
    if (m.leads && leader?.assign_slow && leader.assign_ms !== undefined) return { text: t('gdescription.seat.leaderSlow', { d: assignWords(leader.assign_ms) }), tone: 'bad' };
    if (p.tight) return { text: t('gdescription.reads', { v: per(m.read) }), tone: 'm' };
    if (m.leads) return { text: t('gdescription.seat.leader'), tone: 'm' };
    if (epoch !== null && m.epoch !== null && m.epoch !== epoch) return { text: t('gdescription.seat.epoch', { epoch: m.epoch, of: epoch }), tone: 'm' };
    return null;
  }
  const bubble = (s: Seat) => [`${s.member.client} (${s.member.id})`, s.member.leads && leader?.assign_ms !== undefined ? t('gdescription.seat.leaderTip', { d: assignWords(leader.assign_ms) }) : ''].filter(Boolean).join('\n');
  const nameRoom = (s: Seat) => (s.crown ? s.crown.x - 2 : s.x1 - 4) - s.name.x - 26;

  const last = $derived(Math.max(0, ...model.rows.map((r) => r.lastAdvance ?? 0)));
  const readable = $derived(readableOf(model.total));
  const tieWords = (racks: number) => tn('gdescription.machine.same', racks);
</script>

{#each p.lanes as l (l.rack)}
  {#each l.machines as m (m.machine.host)}
    {#if part === 'back'}
      <rect class="panel" class:late={m.late} class:warn={lateTone(m.machine) === 'warn'} x={m.x0} y={m.y0} width={m.x1 - m.x0} height={m.y1 - m.y0} rx="10" />
      {#each m.seats as s (s.member.id)}
        <rect class="seat" class:keeps={s.keeps} class:on={s.on} x={s.x0} y={s.y0} width={s.x1 - s.x0} height={s.y1 - s.y0} rx="6" />
      {/each}
    {:else}
      {@const h = head(m, l.rack)}
      <DrawPick label={m.machine.host} pressed={on('host', m.machine.host)} zoom={zoomAt({ kind: 'host', key: m.machine.host }, m.x1 - 2, m.y0 + 2)} onpick={() => onpick({ kind: 'host', key: m.machine.host })} data-testid="group-sankey-machine" data-machine={m.machine.host}>
        <g use:tip={[m.machine.host, tn('gdescription.top.members', m.machine.members.length), tn('gdescription.top.partitions', m.machine.partitions, { count: count(m.machine.partitions) })].join(' · ')}>
          <rect class="hit" class:on={on('host', m.machine.host)} x={m.x0} y={m.y0} width={m.x1 - m.x0} height="28" rx="10" />
          <Pic name="host" x={m.x0 + 10} y={m.y0 + 6} size={18} />
          <text class="b" x={m.x0 + 36} y={m.y0 + 20.5} font-size="15">{h.host}</text>
          {#if h.where}<text class="m" x={m.x0 + 36 + h.at} y={m.y0 + 20}>{h.where}</text>{/if}
          <text class={m.late ? `b ${lateTone(m.machine) ?? 'bad'}` : 'm'} x={m.x1 - 12} y={m.y0 + 20} text-anchor="end">{h.said}</text>
        </g>
      </DrawPick>
      {#each m.seats as s (s.member.id)}
        {@const sub = under(s)}
        <DrawPick label={s.member.label} pressed={s.on} zoom={zoomAt({ kind: 'member', key: s.member.id }, s.x1 - 2, s.y0 + 2)} onpick={() => onpick({ kind: 'member', key: s.member.id })} data-testid="group-desc-member" data-member={s.member.id}>
          <g use:tip={bubble(s)}>
            <rect class="hit" x={s.x0} y={s.y0} width={s.x1 - s.x0} height={s.y1 - s.y0} rx="6" />
            <Pic name="people" x={s.name.x} y={s.name.y - 9} size={18} />
            <text class="b" x={s.name.x + 26} y={s.two && sub ? s.name.y - 3 : s.name.y + 5} font-size={p.tight ? 13 : 15} data-testid={s.member.leads ? 'group-leader-name' : undefined}>{fitMiddle(s.member.label, nameRoom(s), `600 ${p.tight ? 13 : 15}px ${font()}`)}</text>
            {#if s.two && sub}<text class={sub.tone} x={s.name.x + 26} y={s.name.y + 14}>{sub.text}</text>{/if}
          </g>
        </DrawPick>
        {#if s.crown}
          <g data-testid="group-role-leader" data-kind="member" use:tip={bubble(s)}>
            <title data-testid="group-leader-note">{bubble(s)}</title>
            <Pic name="crown" x={s.crown.x} y={s.crown.y} size={20} />
          </g>
        {/if}
        {#each s.chips as c (c.row.key + c.how)}
          <Chip chip={c} {model} small={p.tight} {onpick} />
          {#if !p.tight}
            {@const said = beside(c)}
            <text class={said.tone} x={c.x + 48} y={c.y + 4.5}>{said.text}</text>
          {/if}
        {/each}
      {/each}
    {/if}
  {/each}
{/each}

{#if part === 'front'}
  {#each p.ties as tie (tie.host + tie.y0)}
    <path class="tie" d={`M${tie.x} ${tie.y0}V${tie.y1}`} />
    {#if tie.label}
      {@const words = tieWords(tie.racks)}
      <rect class="said" x={tie.label.x} y={tie.label.y - 11} width={textWidth(words, `600 13px ${font()}`) + 18} height="22" rx="6" />
      <text class="b" x={tie.label.x + 8} y={tie.label.y + 4.5}>{words}</text>
    {/if}
  {/each}
{/if}

{#if p.nobody}
  {@const cx = (p.nobody.x0 + p.nobody.x1) / 2}
  {@const cy = (p.nobody.y0 + p.nobody.y1) / 2}
  {#if part === 'back'}
    <rect class="nobody" class:unknown={lost} x={p.nobody.x0} y={p.nobody.y0} width={p.nobody.x1 - p.nobody.x0} height={p.nobody.y1 - p.nobody.y0} rx="10" />
  {:else}
    <g data-testid="group-desc-nobody">
      <Pic name="people" x={cx - 22} y={cy - 64} size={44} />
      <text class={lost ? 'm' : 'b bad'} x={cx} y={cy + 10} font-size="15" text-anchor="middle">{t(lost ? 'gdescription.top.unknown' : 'gdescription.nobody')}</text>
      {#if lost}<text class="m" x={cx} y={cy + 34} text-anchor="middle">{t('gdescription.top.coordLost')}</text>{:else if last}<text class="m" x={cx} y={cy + 34} text-anchor="middle">{t('gdescription.nobody.last', { d: span(model.now - last) })}</text>{/if}
      <text class="m" x={cx} y={cy + 54} text-anchor="middle">{tn('gdescription.nobody.readable', readable ?? 0, { n: readable === null ? DASH : count(readable) })}</text>
    </g>
  {/if}
{/if}

<style>
  .panel {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .panel.late {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .seat {
    fill: var(--surface);
    stroke: var(--border);
  }
  .seat.keeps {
    fill: color-mix(in srgb, var(--warn) 12%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .seat.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .tie {
    stroke: var(--text);
    stroke-width: 1.8;
    stroke-dasharray: 4 3;
  }
  .said {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .nobody {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-width: 2;
    stroke-dasharray: 6 5;
  }
  text.warn {
    fill: var(--warn-ink);
  }
  .panel.late.warn {
    fill: color-mix(in srgb, var(--warn) 9%, var(--surface));
    stroke: var(--warn);
  }
  .nobody.unknown {
    stroke: var(--muted);
  }
</style>
