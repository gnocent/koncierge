<script lang="ts">
  // Jump over the messages a group cannot get past, on one partition: the blocking message alone, the first N from it, or up to a
  // message chosen (that one included). It moves the position of the group forward and nothing else: the messages stay in the topic, the
  // group does not read them. The count is of offsets, which the form says, and the button counts what the preview says it will skip.
  import { untrack } from 'svelte';
  import { totals } from '../lib/actions';
  import { DEFAULT_MAX_POLL, resetFileText, suspectZone, wholeCount, type CommitMode } from '../lib/groupGestures';
  import type { ActionBody, ActionPlan, Position } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import SkipRibbon from './SkipRibbon.svelte';
  import PlanExport from './PlanExport.svelte';
  import StreamsWarning from './StreamsWarning.svelte';
  import { clusters } from '../lib/clusters.svelte';

  let {
    cluster,
    group,
    topic,
    partition,
    position,
    positions = [],
    machine,
    readHref,
    initial,
    onclose,
  }: {
    cluster: string;
    group: string;
    topic: string;
    partition: number;
    /** Where the group stands on the partition: the blocking message is the one at this offset. */
    position: number;
    /** The positions of the group on every partition of the topic: what the file of the command of Streams keeps for those the jump does not touch. */
    positions?: Position[];
    /** The machine that holds the partition, when it is known. */
    machine?: string;
    /** The address of the reading of messages of this partition, around an offset. */
    readHref: (q: { around: number; before: number; after: number }) => string;
    /** A plan the assistant prepared: the form starts from it. */
    initial?: ActionBody;
    onclose: () => void;
  } = $props();

  type Mode = 'one' | 'first' | 'until';
  // What a plan of the assistant asks: one message, the first N from the blocking one, or up to a message.
  const seeded = untrack(() => (initial?.kind === 'offsets.skip' ? initial : undefined));
  const seedShift = /^shift:\+(\d+)$/.exec(seeded?.to ?? '');
  let mode = $state<Mode>(seeded?.to === 'positions' ? 'until' : seedShift && seedShift[1] !== '1' ? 'first' : 'one');
  let n = $state(seedShift ? seedShift[1] : '10');
  // The offset of the message up to which the group jumps, included; typed, until the ribbon of the messages sets it.
  let until = $state(String(seeded?.positions?.[0]?.offset ?? untrack(() => position)));
  const count = $derived(/^\d+$/.test(n.trim()) && Number(n) > 0 && Number.isSafeInteger(Number(n)) ? Number(n) : 0);
  const stop = $derived(/^\d+$/.test(until.trim()) && Number(until) >= position && Number.isSafeInteger(Number(until)) ? Number(until) : -1);
  // The offset of the last message crossed, that one included: where the ribbon marks the arrival.
  const arrival = $derived(mode === 'one' ? position : mode === 'first' ? position + Math.max(count, 1) - 1 : Math.max(stop, position));
  const pick = (offset: number) => {
    mode = 'until';
    until = String(offset);
  };
  // How the group commits and how many messages it reads at once: the zone that a restart reads again, which the ribbon shades.
  let commit = $state<CommitMode>('unknown');
  let maxPoll = $state(String(DEFAULT_MAX_POLL));
  const poll = $derived(wholeCount(maxPoll));
  const zone = $derived(suspectZone(commit, poll));
  const commits = $derived<Choice<CommitMode>[]>([
    { value: 'auto', text: t('action.skip.commit.auto') },
    { value: 'manual', text: t('action.skip.commit.manual') },
    { value: 'unknown', text: t('action.skip.commit.unknown') },
  ]);
  const parts = $derived([{ topic, partitions: [partition] }]);

  // A Kafka Streams application: the plan says so (`streams_app`) with its internal topics, and the box of agreement goes in the request.
  let streamsOk = $state(false);
  let streamsInternal = $state.raw<string[] | null>(null);
  const agreed = $derived(streamsOk ? { streams: true } : {});
  const request = $derived.by((): ActionBody | null => {
    if (mode === 'one') return { kind: 'offsets.skip', group, parts, to: 'shift:+1', ...agreed };
    if (mode === 'first') return count ? { kind: 'offsets.skip', group, parts, to: `shift:+${count}`, ...agreed } : null;
    return stop >= 0 ? { kind: 'offsets.skip', group, parts, to: 'positions', positions: [{ topic, partition, offset: stop }], ...agreed } : null;
  });
  // The jump is on one partition: the command of Streams reads the positions of the plan, the others of the topic staying where they are.
  let streamsFile = $state<string | null>(null);
  let planShown = $state.raw<ActionPlan | null>(null);
  function planArrived(p: ActionPlan | null) {
    planShown = p;
    const said = p ? [...p.blockers, ...p.warnings].find((n) => n.code === 'streams_app') : undefined;
    if (said) streamsInternal = said.names ?? [];
    const whole = !!p && p.kind === 'offsets.skip' && !!p.changes?.length && (p.changes_total ?? p.changes.length) <= p.changes.length && p.blockers.every((b) => b.code === 'streams_app');
    streamsFile = whole && p ? resetFileText([topic], p.changes ?? [], positions) : null;
  }

  const modes = $derived<Choice<Mode>[]>([
    { value: 'one', text: t('action.skip.mode.one') },
    { value: 'first', text: t('action.skip.mode.first') },
    { value: 'until', text: t('action.skip.mode.until') },
  ]);
  const skipped = (p: ActionPlan) => totals(p.changes ?? []).skipped;
  const label = (p: ActionPlan) => (p.changes?.length ? tn('action.skip.confirm', skipped(p)) : t('action.skip.confirm.none'));
  const title = $derived(t('action.skip.title', { group, topic, partition: String(partition) }));
</script>

<ActionPanel {cluster} {title} {request} {label} live help={t('action.skip.help')} onplan={planArrived} {onclose}>
  <p class="where" data-testid="skip-where">{group} · {topic} · {t('messages.partition')} {partition}{#if machine}{' · ' + machine}{/if}</p>
  <Blocks label={t('action.skip.how')} choices={modes} value={mode} onchange={(v: Mode) => (mode = v)} name="skip-mode" />
  {#if mode === 'first'}
    <label>{t('action.skip.n')}<input type="text" inputmode="numeric" autocomplete="off" aria-invalid={!!n.trim() && !count} bind:value={n} data-testid="skip-n" /></label>
  {/if}
  {#if mode === 'until'}
    <label>{t('action.skip.until')}<input type="text" inputmode="numeric" autocomplete="off" aria-invalid={!!until.trim() && stop < 0} bind:value={until} data-testid="skip-until" /></label>
    <p class="note" data-testid="skip-until-say">{t('action.skip.until.say', { from: num(position) })}</p>
  {/if}
  {#if streamsInternal}
    <StreamsWarning application={group} internal={streamsInternal} inputs={[topic]} to={request?.to ?? 'positions'} partial file={streamsFile} brokers={`<brokers ${clusters.byId(cluster)?.name ?? cluster}>`} agreed={streamsOk} onagree={(v) => (streamsOk = v)} />
  {/if}
  <p class="note" data-testid="skip-offsets-note">{t('action.skip.offsets')}</p>
  {#if planShown?.kind === 'offsets.skip' && planShown.changes?.length}
    <p class="note" data-testid="skip-export"><PlanExport {cluster} {group} changes={planShown.changes} total={planShown.changes_total} /></p>
  {/if}
  <SkipRibbon {cluster} {topic} {partition} {position} {arrival} {zone} onselect={pick} {readHref} />
  <div class="commit" data-testid="skip-commit">
    <p class="note">{t('action.skip.commit.help')}</p>
    <Blocks label={t('action.skip.commit.label')} choices={commits} value={commit} onchange={(v: CommitMode) => (commit = v)} name="skip-commit" />
    {#if commit !== 'manual'}
      <label>{t('action.skip.poll')}<input type="text" inputmode="numeric" autocomplete="off" aria-invalid={!!maxPoll.trim() && !poll} bind:value={maxPoll} data-testid="skip-poll" /></label>
    {/if}
  </div>
  {#if zone}
    <div class="zone" data-testid="skip-zone">
      <p class="note">{t('action.skip.zone.say', { n: num(zone), to: num(position + zone - 1) })}</p>
      <a href={readHref({ around: position, before: 0, after: zone - 1 })} data-testid="skip-zone-read">{t('action.skip.zone.read', { n: num(zone) })} ↗</a>
    </div>
  {/if}
</ActionPanel>

<style>
  .where {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .commit,
  .zone {
    flex: 1 1 100%;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    align-items: flex-end;
  }
  .note {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
