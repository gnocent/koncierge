<script lang="ts">
  // The right column of the Consumers tab of a topic: the reader chosen, or what a topic nobody reads keeps, and the ways out.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { Closed } from '../../../lib/actions';
  import type { DashboardBlock } from '../../../lib/api';
  import { t, tn } from '../../../lib/i18n';
  import { crossing, enc, href } from '../../../lib/router.svelte';
  import { session } from '../../../lib/session.svelte';
  import type { Open } from '../tabs';
  import { keptDetail, readerDetail } from './detail';
  import type { Facts, Reader } from './facts';

  let { cluster, name, base, keep, facts, reader, apart, kept, shut, open }: {
    cluster: string;
    name: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    facts: Facts;
    reader: Reader | null;
    /** Another reader stands a minute or more away, or one is not dated. */
    apart: boolean;
    kept: Omit<Parameters<typeof keptDetail>[0], 'words'>;
    shut: Closed | null;
    open: Open;
  } = $props();

  const words = { t, tn };
  const past = $derived(facts.unsaid === 'past');
  const said = $derived(reader && readerDetail(reader, { at: facts.at, past, endless: facts.endless, bySize: facts.limit?.by === 'size', words }));
  const alert = (metric: string, scope: 'group' | 'topic', object: string) =>
    !past && session.info?.super ? [{ href: href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric, scope, object }), testid: 'consumers-alert-here' }] : [];
  // As the bar of the page: gone where nothing can be written, shut at a date.
  const gesture = (text: string, onclick: () => void, testid: string, danger = false) =>
    shut === null || shut === 'past' ? [{ text, onclick, testid, danger, shut: shut === 'past' ? t('action.past') : undefined }] : [];
  // What the box of the links says already (the flows and the messages of the topic) is not said again.
  const links = $derived(
    !reader
      ? alert('topic.bytes', 'topic', name)
      : [
          { href: keep(`${base}/g/${enc(reader.group)}`) },
          { href: keep(crossing(cluster, reader.group, name)), testid: 'consumers-crossing' },
          ...alert('group.lag_seconds', 'group', reader.group),
        ],
  );
  const actions = $derived(
    !reader
      ? gesture(t('tread.side.delete'), () => open('delete'), 'consumers-delete', true)
      : apart && reader.from.type !== 'share' && facts.readers.length > 1
        ? gesture(t('tread.side.align'), () => open('align'), 'consumers-align')
        : [],
  );
  const pin = $derived(
    reader && !past
      ? { testid: 'consumers-pin', block: ({ id: '', form: 'indicator', title: '', w: 0, h: 0, clusters: [cluster], object: 'group', selection: { mode: 'names', names: [reader.group] }, measure: 'group_delay', reduce: 'each', window: 'now' } as DashboardBlock) }
      : null,
  );
</script>

<div data-testid="consumers-detail">
  {#key reader?.group}
  <ObjectDetail icon={reader ? 'people' : 'cylinder'} title={reader ? reader.group : t('tread.side.kept')} rows={said ? said.rows : keptDetail({ ...kept, words })} {links} {actions} pin={pin ?? undefined}>
    {#snippet below()}
      {#if said?.lostFrom}<p class="lost" data-testid="consumers-lost-from">{t('tread.side.lostFrom', { time: said.lostFrom })}</p>{/if}
    {/snippet}
  </ObjectDetail>
  {/key}
</div>

<style>
  .lost {
    color: var(--bad-ink);
  }
</style>
