<script lang="ts">
  // The blocks of the causes: the box of each, who takes care of it, and a branch to every line that followed it: plain when
  // the link is known, dotted when only the hour brings them together. A cause that is over is grey.
  import DrawObject from '../../../components/group/draw/DrawObject.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import Glyph from '../../../components/lanes/Glyph.svelte';
  import Link from '../../../components/lanes/Link.svelte';
  import type { AlertCause, FollowedAlert } from '../../../lib/api/alerts';
  import { fitMiddle } from '../../../lib/fitText';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { Line } from './rows';
  import { PICTOS } from './pictos';
  import { atTime, objectSaid } from './top';

  export interface Block {
    cause: AlertCause;
    y: number;
    h: number;
    rows: { line: Line; y: number }[];
  }

  let { blocks, items, width, box, to, now, font, chosen, onpick, zoom }: { /** The alert chosen that a second click shows alone. */ zoom?: { id: string; name: string }; blocks: Block[]; items: FollowedAlert[]; width: number; /** The width of the boxes. */ box: number; /** Where the branches end. */ to: number; now: number; font: string; chosen?: string; onpick: (line: Line) => void } = $props();

  const X = 26;
  const words = { t, tn };

  function sub(c: AlertCause): string {
    const time = atTime(c.end ?? c.at, now);
    if (c.end !== undefined) return t('anow.box.closed', { time });
    if (c.kind === 'broker_mute') return t('anow.box.mute', { time });
    const k = c.object.kind;
    return k === 'broker' || k === 'machine' || k === 'rack' ? tn(`anow.box.down.${k}`, c.object.name ? 1 : c.object.n, { time }) : t('anow.box.at', { time });
  }

  /** The box stands for the alert of the cause: it is chosen as a line is; over, its address opens it. */
  const open = (c: AlertCause, a: FollowedAlert | undefined) => (a ? onpick({ key: a.id, alerts: [a] }) : router.set({ a: c.episode }));
</script>

{#each blocks as b (b.cause.episode)}
  {@const root = items.find((a) => a.episode?.id === b.cause.episode)}
  {@const cy = b.y + b.h / 2}
  {@const taken = root?.episode?.taken}
  {@const title = objectSaid({ kind: b.cause.kind, object: b.cause.object, subject: '', items: [], total: b.cause.object.n }, words)}
  <rect class="block" x="14" y={b.y} width={width - 28} height={b.h} rx="12" />
  {#each b.rows as r (r.line.key)}
    <Link from={{ x: X + box, y: cy, h: 52 }} to={{ x: to, y: Math.abs(r.y - cy) < 1 ? r.y + 1 : r.y }} tie={r.line.alerts[0].follows?.how ?? 'time'} n={r.line.alerts.length} />
  {/each}
  {@const narrows = root && root.id === zoom?.id ? zoom.name : undefined}
  <g class="cause" class:zoom={!!narrows} use:tip={narrows ? t('again.again', { name: narrows }) : ''} role="button" tabindex="0" aria-pressed={!!root && root.id === chosen} data-testid={root ? 'alert' : 'alert-cause'} data-kind={b.cause.kind} data-severity={root?.severity} data-count={root ? 1 : undefined} data-ids={root?.id} data-closed={b.cause.end !== undefined || undefined}
    onclick={() => open(b.cause, root)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), open(b.cause, root))}>
    <DrawObject x={X} y={cy - 26} w={box} h={52} icon={PICTOS[b.cause.object.kind]} {title} sub={sub(b.cause)} level={b.cause.end !== undefined ? 'stale' : root?.severity === 'warn' ? 'warn' : 'bad'} on={!!root && root.id === chosen} />
    {#if narrows}<Loupe x={X + box} y={cy - 26} />{/if}
  </g>
  {#if root && b.cause.end === undefined}
    {@const who = root.silenced ? t('anow.who.silence', { time: root.silence ? atTime(root.silence.until, now) : '' }) : taken ? `${taken.by}, ${atTime(taken.at, now)}` : root.expected ? t('anow.who.expected') : t('anow.box.nobody')}
    {#if root.silenced}<DrawPicto name="bell-off" x={X} y={cy + 33} size={14} />{:else if taken}<Glyph tone="person" x={X + 7} y={cy + 40} />{:else if !root.expected}<Glyph tone="nobody" x={X + 7} y={cy + 40} />{/if}
    <text class="who" x={X + 19} y={cy + 44.5}><title>{who}</title>{fitMiddle(who, box - 20, font)}</text>
  {/if}
{/each}

<style>
  .block {
    fill: color-mix(in srgb, var(--accent) 3%, var(--surface));
    stroke: var(--border-strong);
  }
  .cause {
    cursor: pointer;
  }
  .cause.zoom {
    cursor: zoom-in;
  }
  .who {
    font-size: var(--t1);
    fill: var(--text);
  }
</style>
