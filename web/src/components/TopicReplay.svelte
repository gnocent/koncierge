<script lang="ts">
  // The messages of a topic produced again on a topic of the cluster, itself or
  // another: the cluster of the target first, in blocks, then the target among its topics, the range as a whole log, two
  // offsets or two dates, the partitions among the topic's, and the filters of the
  // reading of messages narrow it. Nothing is chosen for the user, since what is
  // produced does not come back: the target is picked, then the preview counts the
  // messages and the bytes of each partition and names the groups that will read
  // them, and the name of the target is typed again.
  import { needsApproval } from '../lib/actions';
  import { api, type ActionBody, type PartitionInfo, type TopicMasking } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { carry, clockWord, localMoment } from '../lib/localDate';
  import { onZoneChange } from '../lib/zoneCarry.svelte';
  import { hiding } from '../lib/masking';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';
  import PartitionPicker from './PartitionPicker.svelte';

  let { cluster, topic, partitions, masking = null, onclose }: { cluster: string; topic: string; partitions: PartitionInfo[]; masking?: TopicMasking | null; onclose: () => void } = $props();

  // The topics a target is picked among; past that many, a name is typed.
  const TARGETS = 10_000;

  type By = 'all' | 'offsets' | 'dates';
  const choices = $derived((['all', 'offsets', 'dates'] as const).map((v): Choice<By> => ({ value: v, text: t(`replay.by.${v}` as Key) })));

  // The rates offered, in messages per second: 0 is no brake, the default (what a replay was before the rate).
  const RATES = [0, 100, 1000, 10_000];
  const rateChoices = $derived(RATES.map((r): Choice<number> => ({ value: r, text: r ? num(r) : t('replay.rate.none') })));

  let by = $state<By>('all');
  let rate = $state(0);
  // Typed as text: an exact offset, without the arrows of a number field.
  let from = $state('');
  let until = $state('');
  let fromDate = $state('');
  let untilDate = $state('');
  // On the clock of the zone chosen (see localDate.ts): an hour the clock skips is refused, not moved to the next one.
  const fromWhen = $derived(localMoment(fromDate));
  const untilWhen = $derived(localMoment(untilDate));
  // A zone chosen again keeps the instants typed: the texts are written in it.
  onZoneChange((was) => {
    fromDate = carry(fromDate, was);
    untilDate = carry(untilDate, was);
  });
  let key = $state('');
  let value = $state('');
  let target = $state('');
  // The other cluster the messages go to, empty for this one.
  let targetCluster = $state('');
  let picked = $state<number[] | null>(null);
  let names = $state.raw<string[]>([]);
  let more = $state(false);

  // The clusters a replay may go to besides this one: operator of both, both open to actions (the server decides in the end).
  const others = $derived(clusters.list.filter((c) => c.id !== cluster && c.role === 'operator' && c.actions && !c.failed));
  const clusterChoices = $derived([
    { value: cluster, text: t('replay.cluster.here'), tag: clusters.byId(cluster)?.name ?? cluster } as Choice<string>,
    ...others.map((c): Choice<string> => ({ value: c.id, text: c.name, tag: needsApproval(c.approval, 'topic.replay', false) ? t('replay.cluster.approval') : c.id })),
  ]);
  // A target cluster that is no longer offered (the list was read again) goes back to this one.
  const into = $derived(others.some((c) => c.id === targetCluster) ? targetCluster : cluster);

  function pickCluster(id: string) {
    if (id === into) return;
    targetCluster = id === cluster ? '' : id;
    target = '';
    names = [];
    more = false;
  }

  $effect(() => {
    const ctrl = new AbortController();
    api
      .topics(into, { limit: TARGETS, offset: 0 }, ctrl.signal)
      .then((r) => {
        names = (r.items ?? []).filter((x) => !x.internal).map((x) => x.name);
        more = r.total > names.length;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });

  const ids = $derived(partitions.map((p) => p.id));
  const chosen = $derived(picked ?? ids);

  const offset = (s: string) => !s.trim() || /^\d+$/.test(s.trim());
  const wrong = (s: string) => !!s.trim() && !/^\d+$/.test(s.trim());

  const request = $derived.by((): ActionBody | null => {
    if (!target || !chosen.length) return null;
    const body: ActionBody = { kind: 'topic.replay', topic, target };
    if (into !== cluster) body.target_cluster = into;
    if (chosen.length < ids.length) body.only = chosen;
    if (by === 'offsets') {
      if (!offset(from) || !offset(until)) return null;
      if (from.trim()) body.start = from.trim();
      if (until.trim()) body.end = until.trim();
    } else if (by === 'dates') {
      for (const [text, when, side] of [[fromDate, fromWhen, 'start'], [untilDate, untilWhen, 'end']] as const) {
        if (!text) continue;
        const ms = when.ms;
        if (!Number.isFinite(ms)) return null;
        body[side] = `date:${ms}`;
      }
    }
    if (key) body.key = key;
    if (value) body.value = value;
    if (rate) body.rate = rate;
    return body;
  });
</script>

<ActionPanel {cluster} title={t('action.title.replay', { topic })} help={t('action.help.replay')} {request} label={t('action.confirm.replay')} long {onclose}>
  {#if others.length}
    <Blocks label={t('replay.cluster')} choices={clusterChoices} value={into} onchange={pickCluster} name="replay-cluster" />
  {/if}
  <NamePicker title={into === cluster ? t('replay.target') : t('replay.target.on', { cluster: clusters.byId(into)?.name ?? into })} {names} picked={target ? [target] : []} onchange={(v) => (target = v[0] ?? '')} single free={more} name="replay-target" />
  <Blocks label={t('replay.by')} {choices} value={by} onchange={(v: By) => (by = v)} name="replay-by" />
  {#if by === 'all'}
    <p class="note" data-testid="replay-all-note">{t('replay.allHelp')}</p>
  {:else if by === 'offsets'}
    <label>
      {t('replay.from.offset')}
      <input type="text" inputmode="numeric" autocomplete="off" aria-invalid={wrong(from)} bind:value={from} data-testid="replay-from" />
    </label>
    <label>
      {t('replay.to.offset')}
      <input type="text" inputmode="numeric" autocomplete="off" aria-invalid={wrong(until)} bind:value={until} data-testid="replay-until" />
    </label>
    <p class="note">{t('replay.offsetsHelp')}</p>
  {:else}
    <label>{t('replay.from.date', { clock: clockWord() })}<input type="datetime-local" step="1" bind:value={fromDate} aria-invalid={fromWhen.gap} title={fromWhen.gap ? t('action.reset.gap') : undefined} data-testid="replay-from-date" /></label>
    <label>{t('replay.to.date', { clock: clockWord() })}<input type="datetime-local" step="1" bind:value={untilDate} aria-invalid={untilWhen.gap} title={untilWhen.gap ? t('action.reset.gap') : undefined} data-testid="replay-until-date" /></label>
    {#if fromWhen.gap || untilWhen.gap}<p class="note warn" role="alert" data-testid="replay-gap">{t('action.reset.gap')}</p>{/if}
  {/if}
  {#if ids.length > 1}
    <PartitionPicker {ids} picked={chosen} onchange={(v) => (picked = v)} title={t('action.offsets.parts', { topic })} name="replay-parts" />
  {/if}
  <label>{t('replay.key')}<input type="text" autocomplete="off" spellcheck="false" bind:value={key} data-testid="replay-key" /></label>
  <label>{t('replay.value')}<input type="text" autocomplete="off" spellcheck="false" bind:value data-testid="replay-value" /></label>
  <p class="note">{t('replay.filters')}</p>
  <Blocks label={t('replay.rate')} choices={rateChoices} value={rate} onchange={(v: number) => (rate = v)} name="replay-rate" />
  <p class="note">{t('replay.rate.help')}</p>
  {#if hiding(masking).length}
    <p class="banner warn note-mask" data-testid="replay-masking-note">{t('masking.replayNote')}{masking?.unmasked ? '' : ` ${t('masking.replayFilter')}`}</p>
  {/if}
</ActionPanel>

<style>
  .note-mask {
    flex: 1 1 100%;
    margin: 0;
  }
  .note {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .note.warn {
    color: var(--warn-ink);
  }
</style>
