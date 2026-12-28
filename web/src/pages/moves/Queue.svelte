<script lang="ts">
  // What arrives on one broker, in the order it is copied, inside its box: what arrived in one piece, each partition on its way with how
  // far it is, what failed, what is to come. A copy that is not read has no dense part. Presentation only.
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { bytes, num } from '../../lib/format';
  import { TINTS, type Tint } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { CHIP_GAP, chipWidth, type Chip, type Part, type Queue } from './model';

  let { queue, chips, k, x, y, w, h, tint, paused }: { queue: Queue; chips: Chip[]; k: number; x: number; y: number; w: number; h: number; tint: Tint; paused: boolean } = $props();

  // The names of the partitions on their way are written under the pieces when the box is high enough for both.
  const noted = $derived(h >= 46);
  const high = $derived(Math.min(22, h - 8));
  const top = $derived(noted ? y + h / 2 - 18 : y + (h - high) / 2);
  const placed = $derived(
    chips.reduce<{ c: Chip; at: number; wide: number }[]>((list, c) => {
      const before = list.at(-1);
      list.push({ c, at: before ? before.at + before.wide + CHIP_GAP : x, wide: chipWidth(c, k) });
      return list;
    }, []),
  );

  /** The word of a topic that tells it from its neighbours: `web.clickstream.raw.v1` is « clickstream ». */
  const word = (topic: string) => topic.replace(/\.v\d+$/, '').split('.')[1] ?? topic;
  const short = (p: Part) => `${word(p.topic)} p${p.partition}`;
  const full = (p: Part) => `${p.topic} p${p.partition}`;
  const size = (parts: Part[]) => bytes(parts.reduce((n, p) => n + p.bytes, 0));
  const share = (p: Part) => (p.copied === null || !p.bytes ? null : p.copied / p.bytes);
  const fit = (texts: string[], avail: number) => texts.find((s) => textWidth(s, '600 13px sans-serif') <= avail);

  function said({ kind, parts }: Chip): string {
    if (kind === 'done') return tn('movesp.queue.arrivedSaid', parts.length, { size: size(parts) });
    if (kind === 'pending') return tn('movesp.queue.pendingSaid', parts.length, { size: size(parts) });
    return parts
      .map((p) =>
        kind === 'failed'
          ? t('movesp.queue.failedSaid', { part: full(p) })
          : p.copied === null
            ? t('movesp.queue.movingUnread', { part: full(p), size: bytes(p.bytes) })
            : t('movesp.queue.movingSaid', { part: full(p), copied: bytes(p.copied), size: bytes(p.bytes) }),
      )
      .join('\n');
  }

  function words({ kind, parts }: Chip): string[] {
    const n = num(parts.length);
    if (kind === 'done') return [tn('movesp.queue.arrived', parts.length), n];
    if (kind === 'pending') return [t('movesp.queue.pending', { n }), n];
    if (parts.length > 1) return [t(kind === 'failed' ? 'movesp.queue.failed' : 'movesp.queue.moving', { n }), n];
    const p = parts[0];
    const v = kind === 'moving' ? share(p) : null;
    const pct = v === null ? [] : [`${short(p)}, ${Math.round(100 * v)} %`, `p${p.partition}, ${Math.round(100 * v)} %`];
    return [...pct, `p${p.partition}`];
  }

  /** The dense part of a piece: the whole of what arrived, the copied share of what is on its way, nothing where it is not read. */
  function dense({ kind, parts }: Chip): number {
    if (kind === 'done') return 1;
    if (kind !== 'moving') return 0;
    const all = parts.reduce((n, p) => n + p.bytes, 0);
    return parts.some((p) => p.copied === null) || !all ? 0 : parts.reduce((n, p) => n + p.copied!, 0) / all;
  }

  const note = $derived.by<{ text: string; bad: boolean } | null>(() => {
    if (queue.failed.length) return { bad: true, text: t('movesp.queue.underFailed', { part: short(queue.failed[0]) }) };
    if (!queue.moving.length) return null;
    const by = new Map<string, number[]>();
    for (const p of queue.moving) by.set(p.topic, [...(by.get(p.topic) ?? []), p.partition]);
    const names = [...by].map(([topic, ps]) => {
      const list = ps.sort((a, b) => a - b).map((p) => `p${p}`);
      const last = list.pop()!;
      return `${word(topic)} ${list.length ? `${list.join(', ')}${t('movesp.and')}${last}` : last}`;
    });
    return { bad: false, text: t(paused ? 'movesp.queue.started' : 'movesp.queue.under', { list: names.join(', ') }) };
  });
</script>

<g data-testid="move-queue">
  {#each placed as { c, at, wide }, i (i)}
    {@const part = dense(c)}
    {@const label = fit(words(c), wide - 6)}
    <g data-kind={c.kind}>
      <title>{said(c)}</title>
      <rect class={['chip', c.kind]} style:stroke={c.kind === 'failed' ? undefined : TINTS[tint]} x={at} y={top} width={wide} height={high} rx="5" />
      {#if part > 0}<rect x={at} y={top} width={Math.max(3, wide * part)} height={high} rx="4" fill="url(#gt-{tint}-chip)" />{/if}
      {#if label}<text class={c.kind === 'pending' ? 'm' : 'b'} x={at + wide / 2} y={top + high / 2 + 4.5} font-size="13" text-anchor="middle">{label}</text>{/if}
    </g>
  {/each}
  {#if noted && note}
    <text class={note.bad ? 'bad' : 'm'} x={x} y={top + high + 14} font-size="12">{fitMiddle(note.text, w, '400 12px sans-serif')}<title>{note.text}</title></text>
  {/if}
</g>

<style>
  .chip {
    fill: var(--surface);
    stroke-width: 1.2;
  }
  .chip.moving {
    stroke-width: 1.8;
  }
  .chip.pending {
    stroke-dasharray: 3 3;
  }
  .chip.failed {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
</style>
