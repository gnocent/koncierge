<script lang="ts">
  // One broker of the job, clicked: when it ends, what is left, its disk, what is on its way to it and from where. A broker may receive,
  // give, or both. A figure that is not read is a dash.
  import WayLines from '../../components/moves/WayLines.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { bytes, num, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import type { MoveGiver } from '../../lib/api/actions';
  import { busyOf, listedShort, NEW_COPY, type Model, type Receiver } from './model';

  let {
    id,
    model,
    perBroker,
    stopped,
    back,
    topicHref,
    machine,
    alone = false,
  }: { /** A broker that receives, in a crowd: the page of its machine. */ machine?: string; /** Shown alone: the drawing lists its copies. */ alone?: boolean; topicHref: (name: string) => string; id: number; model: Model; perBroker: number; /** Paused or not read: no end is said. */ stopped: boolean; back: string } = $props();

  const r = $derived<Receiver | undefined>(model.receivers.find((b) => b.broker === id));
  const g = $derived<MoveGiver | undefined>(model.givers.find((b) => b.broker === id));
  const known = $derived(model.total !== null);
  const size = (v: number | null | undefined) => (v === null || v === undefined ? '—' : bytes(v));

  const gives = $derived.by(() => {
    const mine = model.pairs.filter((p) => p.from === id);
    return known && model.drawn === model.partitions && mine.every((p) => p.copied !== null) ? mine.reduce((n, p) => n + p.total - p.copied!, 0) : null;
  });
  const rows = $derived.by(() => {
    const disk = (r ?? g)?.disk;
    const capped = r?.pace === 'capped' && r.broker === model.last?.broker;
    return [
      { label: t('movesp.broker.rack'), value: (r ?? g)!.rack },
      ...(machine ? [{ label: t('movesp.broker.machine'), value: (r ?? g)!.host }] : []),
      ...(r && busyOf(r) && !stopped ? [{ label: t('movesp.broker.end'), value: r.end_ms ? timeOfDay(r.end_ms) : '—', tone: capped ? ('warn' as const) : undefined }] : []),
      ...(r
        ? [
            { label: t('movesp.broker.left'), value: size(known && !r.blind ? r.left : null) },
            { label: t('movesp.broker.slots'), value: t('movesp.broker.slotsOf', { n: num(r.moving), max: num(perBroker) }) },
          ]
        : []),
      ...(g
        ? [
            { label: t('movesp.broker.gives'), value: size(gives) },
            { label: t('movesp.broker.serves'), value: size(known ? g.serve_bytes : null) },
          ]
        : []),
      { label: t('movesp.broker.disk'), value: size(disk?.used) },
      { label: t('movesp.broker.after'), value: size(disk?.after) },
    ];
  });
</script>

{#if r || g}
  <div data-testid="move-broker">
    <ObjectDetail icon="broker" title={t('movesp.draw.broker', { id })} {rows} links={machine ? [{ href: machine, testid: 'move-broker-machine' }] : []} actions={[{ text: t('movesp.broker.back'), onclick: () => router.go(back), testid: 'move-back' }]}>
      {#snippet below()}
        {#if !alone && r && (r.queue.moving.length || listedShort(r))}
          <h5>{t('movesp.broker.moving')}</h5>
          {#if listedShort(r)}<p class="short" data-testid="move-broker-short">{t('movesp.broker.listed', { n: num(r.queue.moving.length), total: num(r.moving) })}</p>{/if}
          <WayLines
            ways={r.queue.moving.map((p) => ({
              href: topicHref(p.topic),
              name: `${p.topic} p${p.partition}`,
              count: p.copied === null || !p.bytes ? '—' : `${Math.round((100 * p.copied) / p.bytes)} %`,
              under: p.from === NEW_COPY ? undefined : [{ text: t('movesp.broker.from', { id: p.from }) }],
            }))}
          />
        {/if}
        {#each (!alone && r?.queue.failed) || [] as p (`${p.topic}/${p.partition}`)}
          <p class="failed">✗ {t('movesp.queue.underFailed', { part: `${p.topic} p${p.partition}` })}</p>
        {/each}
      {/snippet}
    </ObjectDetail>
  </div>
{/if}

<style>
  h5 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t2);
  }
  .short {
    margin: 0 0 var(--s1);
    color: var(--muted);
    font-size: var(--t2);
  }
  .failed {
    margin: 0 0 var(--s1);
    color: var(--bad-ink);
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
</style>
