<script lang="ts">
  // Who writes: the schema it writes under, then the producers.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { ConnectorItem, TopicSchema } from '../../../lib/api';
  import { fitMiddle } from '../../../lib/fitText';
  import { windowHelp } from '../../../lib/flow';
  import { bytes, duration, rate, shortDate } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';

  let { x, w, foot, registry, schemas, failed, producers, written, byteRate, age, ageOpen, declared, sources, connectorHref, past, lastWrite, lastHere, schemaHref, declaredHref }: {
    x: number;
    w: number;
    /** The bottom of the box. */
    foot: number;
    /** The cluster declares a Schema Registry. */
    registry: boolean;
    schemas: TopicSchema[] | null;
    failed: boolean;
    producers: number | null;
    /** msg/s and bytes/s; absent: not measured. */
    written?: number;
    byteRate?: number;
    /** Ms since the last message; absent: not known. */
    age?: number;
    ageOpen: boolean;
    declared?: string;
    /** The source connectors that write into the topic. */
    sources: ConnectorItem[];
    connectorHref: (c: ConnectorItem) => string;
    /** A date is looked at: the schemas are those of now. */
    past: boolean;
    /** ms; absent: not known. */
    lastWrite?: number;
    /** The age drawn here is all there is to say of the last write: the column does not say it. */
    lastHere: boolean;
    schemaHref: string;
    declaredHref: string;
  } = $props();

  const value = $derived(schemas?.find((s) => s.role === 'value'));
  const key = $derived(schemas?.find((s) => s.role === 'key'));
  const KIND: Record<string, string> = { AVRO: 'Avro', PROTOBUF: 'Protobuf', JSON: 'JSON' };
  const lines = $derived(
    !schemas
      ? [t(failed ? 'tabout.draw.schema.failed' : 'common.loading')]
      : [
          value ? t('tabout.draw.schema.version', { kind: KIND[value.type ?? ''] ?? value.type ?? '', v: value.version ?? 0 }) : t('tabout.draw.schema.none'),
          value ? (value.level ?? '') : t('tabout.draw.schema.free'),
          t(key ? 'tabout.draw.schema.keyed' : 'tabout.draw.schema.freeKey'),
        ],
  );
  const facts = $derived([
    written === undefined ? t('tabout.draw.rateUnknown') : t('tabout.draw.msgs', { n: rate(written) }),
    ...(byteRate ? [`${bytes(byteRate)}/s`] : []),
    ...(byteRate && written ? [t('tabout.draw.mean', { size: bytes(byteRate / written) })] : []),
    ...(age === undefined ? [] : [t(ageOpen ? 'tabout.draw.lastBefore' : 'tabout.draw.last', { d: duration(age) })]),
  ]);
  const boxed = $derived(past ? [...lines, t('tabout.draw.schema.live')] : lines);
  const y0 = $derived(registry ? (past ? 133 : 116) : 36);
  // Past three, the others are on the page of Connect.
  const drawn = $derived(sources.slice(0, 3));
  const mid = $derived(x + w / 2);
  const top = $derived((y0 + foot) / 2 - (92 + facts.length * 20) / 2);
</script>

<g data-testid="topic-about-source" data-anchor="ecrit">
  {#if registry}
    <path d="M{mid} {y0 - 14}V{y0}" style:stroke="var(--text)" stroke-width="1.8" />
    <a data-go href={schemaHref} data-testid="topic-desc-schema" data-state={failed ? 'error' : schemas ? 'ready' : 'loading'}>
      <rect {x} y="36" width={w} height={y0 - 50} rx="10" style:fill="var(--surface)" style:stroke="var(--border-strong)" />
      <DrawPicto name="schema" x={x + 10} y={57} size={24} />
      {#each boxed as line, i (i)}<text data-testid={past && i === boxed.length - 1 ? 'topic-desc-schema-live' : failed ? 'topic-desc-schema-error' : undefined} class={i ? 'm' : 'b'} x={x + 40} y={57 + i * 17}>{fitMiddle(line, w - 46, `${i ? 400 : 600} 13px sans-serif`)}</text>{/each}
      <title>{[value?.subject, key?.subject, t('topic.tab.schemas')].filter(Boolean).join(' · ')}</title>
    </a>
  {/if}
  <rect {x} y={y0} width={w} height={foot - y0} rx="14" fill="url(#gd-paper)" style:stroke="var(--border-strong)" stroke-width="1.5" />
  <DrawPicto name="net-out" x={mid - 22} y={top} size={44} />
  <text class="b" x={mid} y={top + 68} font-size={producers === null ? 12 : 15} text-anchor="middle">{producers === null ? t('tabout.draw.uncounted') : tn('tabout.top.producers', producers)}</text>
  {#each facts as fact, i (i)}
    <text class="m" x={mid} y={top + 90 + i * 20} text-anchor="middle" data-testid={lastHere && i === facts.length - 1 ? 'topic-last-message' : undefined}>{fact}{#if i === 0 && written !== undefined}<title>{windowHelp(past ? 'slice' : 'flux')}</title>{:else if age !== undefined && lastWrite !== undefined && i === facts.length - 1}<title>{shortDate(lastWrite)}</title>{/if}</text>
  {/each}
  {#each drawn as c, i (`${c.connect}/${c.name}`)}
    <a data-go href={connectorHref(c)} data-testid="connector-mention" data-connector={c.name} data-health={c.health}>
      <text x={mid} y={foot - 14 - (drawn.length - i - 1 + (declared ? 1 : 0)) * 18} text-anchor="middle" style="fill: {c.health === 'FAILED' ? 'var(--bad-ink)' : 'var(--accent)'}">{fitMiddle(past ? `${c.name} · ${t('tabout.live.now')}` : c.name, w - 24, '400 13px sans-serif')} ↗<title>{c.name} · {t(`connect.type.${c.type}`)}{past ? ` · ${t('tabout.live.now')}` : ''}</title></text>
    </a>
  {/each}
  {#if declared}
    <a data-go href={declaredHref} data-testid="topic-declared-by-drawn"><text x={mid} y={foot - 14} text-anchor="middle" style="fill: var(--accent)">{fitMiddle(t('tabout.draw.declared', { connect: declared }), w - 12, '400 13px sans-serif')} ↗</text></a>
  {/if}
</g>
