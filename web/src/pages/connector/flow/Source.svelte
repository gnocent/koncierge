<script lang="ts">
  // A source on one topic: the system it reads, the connector, what the topic keeps, and who depends on it.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Connector } from '../../../lib/api/ecosystem';
  import { outsideOf, taskWord } from '../../../lib/connectSay';
  import { count, kilo, span } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { isLate } from './facts';
  import { foldSaid } from './say';
  import { OTHERS_SHOWN, sourceFrame } from './frame';
  import { dashed, fit, heads, legend, nobody, paints, outer, plain, reader, ribbon, speed, SYSTEM_PICTO, type Sign } from './Parts.svelte';
  import { foldReaders, rowsOf } from './table';
  import { workerName } from '../top';

  let { connector: c, picked, onpick }: { connector: Connector; picked?: string; onpick: (topic: string) => void } = $props();

  const flow = $derived(c.flows![0]);
  const readers = $derived(rowsOf(c).filter((r) => r.group !== null));
  const total = $derived(Math.max(readers.length, flow.readers_total ?? 0));
  const partial = $derived(!!flow.readers_partial);
  const shown = $derived(foldReaders(readers, OTHERS_SHOWN, total, partial));
  const made = $derived(flow.read ? (flow.rate ?? null) : null);
  const failed = $derived(c.state === 'FAILED' || c.tasks.some((x) => x.state === 'FAILED'));
  const workers = $derived([...new Set(c.tasks.map((x) => workerName(x.worker)).filter(Boolean))]);
  const system = $derived(outsideOf(c.outside, { t }) ?? t('csay.system.other'));
  const signs = $derived<Sign[]>([
    { kind: 'ribbon', tint: 'plain', text: t('cflow.draw.sign.outside') },
    { kind: 'ribbon', tint: 'produced', text: t('cflow.draw.sign.written') },
    ...(flow.no_reader ? [{ kind: 'none' as const, text: t('cflow.draw.sign.noReader') }] : [{ kind: 'ribbon' as const, tint: 'read' as const, text: t('cflow.draw.sign.read') }]),
    { kind: 'words', text: t('cflow.draw.sign.thick') },
  ]);
  const sub = $derived([
    flow.partitions === undefined ? t('cflow.draw.partitionsUnread') : tn('cflow.fig.partitions', flow.partitions),
    ...(flow.compacted ? [t('cflow.draw.isCompacted')] : flow.retention_ms === undefined ? [] : [flow.retention_ms < 0 ? t('cflow.draw.keptAll') : t('cflow.draw.keptFor', { age: span(flow.retention_ms / 1000) })]),
  ].join(', '));
</script>

<DrawBox label={t('cflow.question')} minW={835} minH={468}>
  {#snippet children(width, height)}
    <DrawDefs />
    {@render paints()}
    {@const f = sourceFrame(width, height, total)}
    {@const th = 30 * Math.min(1.5, height / 568)}
    {@const mid = f.outer.y + f.outer.h / 2}
    {@const x = f.connector.x}
    {@render heads([[f.outer.x, t('cflow.draw.head.from')], [x, t('cflow.draw.head.connector')], [f.topic.x, t('cflow.draw.head.writes')], [f.readers[0].x, t('cflow.draw.head.depends')]])}
    {#if made === null}
      {@render dashed(f.outer.x + f.outer.w + 4, x - 4, mid)}
      {@render dashed(x + f.connector.w + 4, f.topic.x - 4, mid)}
    {:else}
      {@render ribbon(f.outer.x + f.outer.w - 1, x, mid, made ? th : 0, 'plain')}
      {@render ribbon(x + f.connector.w - 1, f.topic.x, mid, made ? th : 0, 'produced')}
    {/if}
    {@render outer(f.outer, SYSTEM_PICTO[c.outside?.system ?? 'other'], system, c.outside?.place, [made === null ? speed(made) : `≈ ${speed(made)}`], false)}

    {@render plain(f.connector, failed ? 'bad' : undefined, true, 'var(--panel)')}
    <DrawPicto name="plug" x={x + 14} y={mid - 60} size={24} />
    <text class="b" x={x + 46} y={mid - 46}>{fit(c.name, f.connector.w - 54, 13, true)}</text>
    <text class={failed ? 'bad' : 'm'} x={x + 46} y={mid - 27}>{taskWord(failed ? 'FAILED' : c.state, { t })}</text>
    <text class="m" x={x + 16} y={mid + 14}>{t('cflow.draw.writes')}</text>
    <text x={x + f.connector.w - 14} y={mid + 14} text-anchor="end">{speed(made)}</text>
    <text class="m" x={x + 16} y={mid + 42}>{t('cflow.draw.tasks')}</text>
    <text x={x + f.connector.w - 14} y={mid + 42} text-anchor="end">{workers.length === 1 ? fit(t('cflow.draw.taskOn', { n: count(c.tasks.length), worker: workers[0]! }), f.connector.w - 80) : count(c.tasks.length)}</text>

    <DrawPick label={flow.topic} pressed={picked === flow.topic} onpick={() => onpick(flow.topic)} data-testid="connector-flow-node">
      {@const m = f.topic.x + f.topic.w / 2}
      {@render plain(f.topic, undefined, picked === flow.topic, 'url(#gd-body)')}
      <DrawPicto name="messages" x={f.topic.x + 10} y={f.topic.y + 12} size={24} />
      <text class="b" x={f.topic.x + 38} y={f.topic.y + 24}>{fit(flow.topic, f.topic.w - 44, 13, true)}</text>
      <text class="m" x={f.topic.x + 10} y={f.topic.y + 46} font-size="12">{fit(sub, f.topic.w - 16, 12)}</text>
      <rect x={f.topic.x + 12} y={mid - 30} width={f.topic.w - 24} height="60" rx="8" fill={flow.kept === undefined ? 'url(#gd-missing)' : 'url(#gt-produced-chip)'} stroke="var(--series-1)" />
      {#if flow.kept === undefined}
        <text class="b" x={m} y={mid + 4} text-anchor="middle">{fit(t('cflow.draw.keptUnread'), f.topic.w - 28, 13, true)}</text>
      {:else}
        <text class="b" x={m} y={mid + 8} font-size="18" text-anchor="middle">{kilo(flow.kept)}</text>
        <text x={m} y={mid + 50} font-size="12" text-anchor="middle">{fit(t(flow.no_reader ? 'cflow.draw.keptNoReader' : 'cflow.draw.keptMessages'), f.topic.w - 8, 12)}</text>
      {/if}
      {#if flow.compacted}<text class="m" x={m} y={f.foot - 14} font-size="12" text-anchor="middle">{fit(t('cflow.draw.lastPerKey'), f.topic.w - 8, 12)}</text>{/if}
    </DrawPick>

    {@const x1 = f.topic.x + f.topic.w}
    {#if shown.shown.length}
      {#each f.readers as box, i (i)}
        {@const r = shown.shown[i]}
        {@const y = box.y + box.h / 2}
        {#if r.read === null}{@render dashed(x1 + 4, box.x - 4, y)}
        {:else}{@render ribbon(x1 - 1, box.x, y, r.read === 0 ? 0 : made ? th * Math.min(1, r.read / made) : 6, isLate(r as never) ? 'bad' : 'read')}{/if}
        <DrawPick label={r.group!} pressed={picked === `group:${r.group}`} onpick={() => onpick(`group:${r.group}`)} data-testid="connector-flow-reader">
          <g>
            {@render reader(box, r, r.group!, made, undefined, flow.readers?.find((x) => x.group === r.group)?.members)}
            {#if picked === `group:${r.group}`}<rect x={box.x + 4} y={box.y + 4} width={box.w - 8} height={box.h - 8} rx="9" fill="none" stroke="var(--accent)" stroke-width="2" />{/if}
          </g>
        </DrawPick>
      {/each}
    {:else}
      {#if flow.no_reader}
        <path d={`M${x1} ${mid}H${x1 + 26}`} stroke="var(--disk)" stroke-width="2" stroke-dasharray="4 4" />
        <path d={`M${x1 + 29} ${mid - 11}v22`} stroke="var(--disk)" stroke-width="3" stroke-linecap="round" />
      {:else}{@render dashed(x1 + 4, f.readers[0].x - 4, mid)}{/if}
      {@render nobody(f.readers[0], t(flow.no_reader ? 'cflow.draw.nobody' : flow.readers_total !== undefined && !partial ? 'cflow.draw.noneKnown' : 'cflow.draw.readersUnread'), flow.no_reader ? [t('cflow.draw.noGroup')] : [])}
    {/if}
    {#if f.fold}
      <text class="m" x={f.fold.x + f.fold.w / 2} y={f.fold.y + 15} text-anchor="middle">{foldSaid(shown, { t, tn })}</text>
    {/if}
    {@render legend(signs, width, height - 36)}
  {/snippet}
</DrawBox>
