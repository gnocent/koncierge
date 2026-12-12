<script lang="ts">
  // The messages of a topic deleted up to a bound: the last N of each partition
  // kept, a date, or an offset; on the partitions picked, all at first. Nothing
  // is chosen for the user, since nothing comes back: the bound is picked, then
  // the preview says, partition by partition, where each log will start.
  import { untrack } from 'svelte';
  import { keepMarks } from '../lib/actions';
  import { api, type ActionBody, type PartitionInfo, type TopicReader } from '../lib/api';
  import { dateTime, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { carry, clockWord, localMoment } from '../lib/localDate';
  import { onZoneChange } from '../lib/zoneCarry.svelte';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import PartitionPicker from './PartitionPicker.svelte';
  import StepSlider from './StepSlider.svelte';

  let {
    cluster,
    topic,
    partitions,
    initial,
    onclose,
  }: {
    cluster: string;
    topic: string;
    partitions: PartitionInfo[];
    /** A plan of the assistant, or a group chosen from the crossing (`group`): the form opens set on it. */
    initial?: ActionBody;
    onclose: () => void;
  } = $props();

  type By = 'keep' | 'date' | 'offset' | 'group';
  const choices = $derived((['keep', 'date', 'offset', 'group'] as const).map((v): Choice<By> => ({ value: v, text: t(`purge.by.${v}` as Key) })));

  // What a plan or a link asks for: a bound of the forms that exist, or a group.
  const asked = untrack(() => {
    const to = initial?.to ?? '';
    if (initial?.group && (to === 'positions' || to === '')) return { by: 'group' as By, group: initial.group, positions: to === 'positions' ? (initial.positions ?? []) : [] };
    if (/^keep:\d+$/.test(to)) return { by: 'keep' as By, keep: Number(to.slice(5)) };
    if (/^date:\d+$/.test(to)) return { by: 'date' as By, date: Number(to.slice(5)) };
    if (/^\d+$/.test(to)) return { by: 'offset' as By, offset: to };
    return { by: 'keep' as By };
  });
  let by = $state<By>(asked.by);
  let keep = $state<number | null>(asked.keep ?? null);
  // Typed as text: an exact offset, without the arrows of a number field.
  let offset = $state(asked.offset ?? '');
  let date = $state(asked.date ? isoLocal(asked.date) : '');
  // On the clock of the zone chosen (see localDate.ts): an hour the clock skips is refused, not moved to the next one.
  const when = $derived(localMoment(date));
  // The date of a plan, written in the field in the clock of the zone chosen.
  function isoLocal(ms: number): string {
    const d = new Date(ms);
    const p = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
  }
  // A zone chosen again keeps the instant typed: the text is written in it.
  onZoneChange((was) => (date = carry(date, was)));
  let picked = $state<number[] | null>(untrack(() => initial?.only ?? null));

  // The fourth bound: up to where a group has read. The groups are those that read the topic, the most behind first; the positions are read
  // when the group is chosen, and frozen with their date: the preview and the approval hold for them, and the purge reads them again when it starts.
  let readers = $state<TopicReader[] | null>(null);
  // The groups that Koncierge may not describe (the right on the group is missing): they cannot be followed, and it is said. The cluster
  // gives the count of those whose positions it was refused (it does not know which topics they read), and the readers of the topic those whose lag it did not read.
  let unreadableShare = $state(0);
  let refusedGroups = $state(0);
  const unreadable = $derived(unreadableShare + refusedGroups);
  let readersFailed = $state(false);
  let group = $state(asked.group ?? '');
  let frozen = $state<{ positions: { topic: string; partition: number; offset: number }[]; at: number | null; without: number } | null>(null);
  let reading = $state(false);
  $effect(() => {
    if (by !== 'group' || readers) return;
    const c = cluster;
    untrack(() => {
      api
        .topicGroups(c, topic)
        .then((r) => {
          unreadableShare = r.filter((g) => g.lag_unreadable !== undefined).length;
          readers = r.filter((g) => g.lag_unreadable === undefined).sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0) || a.group.localeCompare(b.group));
        })
        .catch(() => (readersFailed = true));
      api
        .groups(c, { limit: 1, offset: 0 })
        .then((p) => (refusedGroups = p.refused ?? 0))
        .catch(() => {});
    });
  });
  async function freeze(name: string, seeded: { topic: string; partition: number; offset: number }[] = []) {
    group = name;
    frozen = null;
    if (!name) return;
    reading = true;
    try {
      if (seeded.length) {
        frozen = { positions: seeded, at: null, without: Math.max(0, partitions.length - seeded.length) };
        return;
      }
      const c = await api.crossing(cluster, name, topic);
      const given = c.positions.filter((p) => p.commit !== undefined).map((p) => ({ topic, partition: p.partition, offset: p.commit as number }));
      frozen = { positions: given, at: c.at ?? Date.now(), without: c.positions.length - given.length };
    } catch {
      frozen = { positions: [], at: Date.now(), without: partitions.length };
    } finally {
      reading = false;
    }
  }
  $effect(() => {
    if (by === 'group' && group && !frozen && !reading) untrack(() => void freeze(group, asked.positions ?? []));
  });
  const lagWords = (g: TopicReader) => (g.lag === undefined ? '' : g.lag === 0 ? t('purge.group.upToDate') : t('purge.group.lag', { n: num(g.lag) }));
  const groupChoices = $derived<Choice<string>[]>((readers ?? []).map((g) => ({ value: g.group, text: g.group, tag: lagWords(g) })));

  const ids = $derived(partitions.map((p) => p.id));
  const chosen = $derived(picked ?? ids);
  // The fullest partition among those chosen sets the end of the scale.
  const fullest = $derived(Math.max(0, ...partitions.filter((p) => chosen.includes(p.id)).map((p) => (p.end ?? 0) - (p.start ?? 0))));

  const request = $derived.by((): ActionBody | null => {
    if (!chosen.length) return null;
    const only = chosen.length < ids.length ? { only: chosen } : {};
    const body = (to: string): ActionBody => ({ kind: 'topic.purge', topic, to, ...only });
    if (by === 'group') {
      if (!group || !frozen) return null;
      const mine = frozen.positions.filter((p) => chosen.includes(p.partition));
      return mine.length ? { ...body('positions'), group, positions: mine } : null;
    }
    if (by === 'keep') return keep === null ? null : body(`keep:${keep}`);
    if (by === 'date') {
      return Number.isFinite(when.ms) ? body(`date:${when.ms}`) : null;
    }
    return /^\d+$/.test(offset.trim()) ? body(offset.trim()) : null;
  });
</script>

<ActionPanel {cluster} title={t('action.title.purge', { topic })} help={t('action.help.purge')} {request} label={t('action.confirm.purge')} {onclose}>
  <Blocks label={t('purge.by')} {choices} value={by} onchange={(v: By) => (by = v)} name="purge-by" />
  {#if by === 'keep'}
    <StepSlider
      label={t('purge.keep')}
      marks={keepMarks(fullest)}
      value={keep}
      onchange={(v) => (keep = v)}
      words={(v) => (v === 0 ? t('purge.keep.none') : tn('purge.keep.words', v))}
      exact={{}}
      name="purge-keep"
    />
  {:else if by === 'date'}
    <label>{t('purge.date', { clock: clockWord() })}<input type="datetime-local" step="1" bind:value={date} aria-invalid={when.gap} title={when.gap ? t('action.reset.gap') : undefined} data-testid="purge-date" /></label>
    {#if when.gap}<p class="note warn" role="alert" data-testid="purge-gap">{t('action.reset.gap')}</p>{/if}
  {:else if by === 'group'}
    {#if unreadable > 0}
      <p class="note warn" role="alert" data-testid="purge-group-unreadable">{tn('purge.group.unreadable', unreadable)}</p>
    {/if}
    {#if readersFailed}
      <p class="note warn" role="alert" data-testid="purge-group-error">{t('purge.group.failed')}</p>
    {:else if readers && !readers.length}
      <p class="note" data-testid="purge-group-none">{t('purge.group.none')}</p>
    {:else if readers}
      <Blocks label={t('purge.group')} choices={groupChoices} value={group || null} onchange={(v: string) => void freeze(v)} name="purge-group" note={t('purge.group.note')} />
    {/if}
    {#if frozen}
      <p class="note" data-testid="purge-group-frozen">
        {frozen.at === null ? t('purge.group.frozenPlan', { group }) : t('purge.group.frozen', { group, at: dateTime(frozen.at) })}
        {tn('purge.group.positions', frozen.positions.length)}{#if frozen.without} · {tn('purge.group.without', frozen.without)}{/if}
        <button type="button" class="act sm" onclick={() => void freeze(group)} data-testid="purge-group-reread">{t('purge.group.reread')}</button>
      </p>
      {#if !frozen.positions.length}<p class="note warn" role="alert" data-testid="purge-group-noposition">{t('purge.group.noPosition', { group })}</p>{/if}
    {/if}
  {:else}
    <label>
      {t('purge.offset')}
      <input type="text" inputmode="numeric" autocomplete="off" aria-invalid={!!offset.trim() && !/^\d+$/.test(offset.trim())} bind:value={offset} data-testid="purge-offset" />
    </label>
    <p class="note" data-testid="purge-offset-note">{t('purge.offsetHelp')}</p>
  {/if}
  {#if ids.length > 1}
    <PartitionPicker {ids} picked={chosen} onchange={(v) => (picked = v)} title={t('action.offsets.parts', { topic })} name="purge-parts" />
  {/if}
</ActionPanel>

<style>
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
