<script lang="ts">
  // What a reset takes of the group, in three blocks: the whole group, topics (and their partitions, picked below), or the partitions that one
  // machine holds. Each block shows the partitions it covers as squares, one colour for each machine, a ring on the partition that stands
  // still. The machine is the address of the client (Kafka says nothing else); the assignment is the last one known and its date is written:
  // the one in force, or that of the last capture in which the group had members. Without any, the block "by machine" is off, with its reason.
  import { api, type AssignmentPart, type GroupAssignment } from '../lib/api';
  import { dateTime, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import Blocks, { type Choice } from './Blocks.svelte';

  export type ScopeMode = 'all' | 'topics' | 'machine';

  let {
    cluster,
    group,
    mode,
    host,
    topics,
    stuck = new Set<string>(),
    onmode,
    onhost,
  }: {
    cluster: string;
    group: string;
    mode: ScopeMode;
    /** The machine taken, by its address, when the scope is a machine. */
    host: string;
    /** The topics taken in the block "topics": the squares show them. */
    topics: string[];
    /** `topic/partition` of the partitions the group does not move on: ringed. */
    stuck?: Set<string>;
    onmode: (m: ScopeMode) => void;
    /** A machine chosen: its partitions, and how many partitions the group has outside them. */
    onhost: (host: string, parts: AssignmentPart[], others: number) => void;
  } = $props();

  let assignment = $state.raw<GroupAssignment | null>(null);
  let failed = $state('');
  $effect(() => {
    const ctrl = new AbortController();
    assignment = null;
    failed = '';
    api
      .groupAssignment(cluster, group, ctrl.signal)
      .then((a) => (assignment = a))
      .catch((e) => {
        if (!ctrl.signal.aborted) failed = (e as Error).message;
      });
    return () => ctrl.abort();
  });

  /** One square for each partition the assignment gives, in the order of the topics. */
  const cells = $derived.by(() => {
    const out: { topic: string; partition: number; host: string }[] = [];
    for (const h of assignment?.hosts ?? []) for (const p of h.parts) for (const id of p.partitions) out.push({ topic: p.topic, partition: id, host: h.host });
    return out.sort((a, b) => a.topic.localeCompare(b.topic) || a.partition - b.partition);
  });
  const hosts = $derived((assignment?.hosts ?? []).map((h) => h.host));
  const colour = (h: string) => `var(--series-${(hosts.indexOf(h) % 8) + 1})`;
  const countOf = (h: { parts: AssignmentPart[] }) => h.parts.reduce((n, p) => n + p.partitions.length, 0);
  const topicsOfGroup = $derived([...new Set(cells.map((c) => c.topic))]);

  function chooseHost(h: string) {
    const x = assignment?.hosts.find((y) => y.host === h);
    if (!x) return;
    onhost(h, x.parts, cells.length - countOf(x));
  }

  const known = $derived(!!assignment?.known);
  const reasonText = $derived(assignment && !assignment.known ? t(`action.scope.unknown.${assignment.reason ?? 'never_seen_with_members'}` as Key) : '');
  const modes = $derived<Choice<ScopeMode>[]>([
    { value: 'all', text: t('action.scope.all'), tag: known ? `${tn('unit.partitions', cells.length)} · ${tn('unit.topics', topicsOfGroup.length)}` : undefined },
    { value: 'topics', text: t('action.scope.topics') },
    { value: 'machine', text: t('action.scope.machine'), off: !known, why: known ? undefined : reasonText || (failed ? t('common.error', { msg: failed }) : t('common.loading')) },
  ]);
  /** The squares of a block: those it covers. */
  const covered = (m: ScopeMode) =>
    cells.filter((c) => (m === 'all' ? true : m === 'topics' ? topics.includes(c.topic) : host !== '' && c.host === host));
</script>

<section class="scope" data-testid="scope-picker" data-mode={mode}>
  <Blocks label={t('action.scope.label')} choices={modes} value={mode} onchange={onmode} name="scope" />
  {#if known && assignment}
    <p class="note" data-testid="scope-assignment" data-live={assignment.live}>
      {assignment.live ? t('action.scope.dated.live', { at: dateTime(assignment.at ?? 0, true) }) : t('action.scope.dated.past', { at: dateTime(assignment.at ?? 0, true) })}
      {t('action.scope.host.help')}
    </p>
    <div class="squares" data-testid="scope-squares" data-mode={mode}>
      {#each covered(mode) as c (`${c.topic}/${c.partition}`)}
        <i class="sq" class:ring={stuck.has(`${c.topic}/${c.partition}`)} style:background={colour(c.host)} title={`${c.topic} ${c.partition} · ${c.host}`} data-testid="scope-square" data-topic={c.topic} data-partition={c.partition} data-host={c.host}></i>
      {/each}
    </div>
    {#if mode === 'machine'}
      <div class="hosts" role="group" aria-label={t('action.scope.machine.pick')} data-testid="scope-hosts">
        {#each assignment.hosts as h (h.host)}
          <button type="button" class="host" aria-pressed={host === h.host} onclick={() => chooseHost(h.host)} data-testid="scope-host" data-host={h.host}>
            <i class="sw" style:background={colour(h.host)}></i><span class="mono">{h.host}</span>
            <span class="muted small">{tn('action.scope.members', h.members)} · {tn('unit.partitions', countOf(h))}</span>
          </button>
        {/each}
      </div>
      {#if host}
        {@const x = assignment.hosts.find((y) => y.host === host)}
        {#if x}
          <p class="note" data-testid="scope-machine-say">{t('action.scope.machine.say', { n: num(countOf(x)), parts: x.parts.map((p) => `${p.topic} ${p.partitions.length}`).join(', '), host, others: num(cells.length - countOf(x)) })}</p>
        {/if}
      {:else}
        <p class="note">{t('action.scope.machine.none')}</p>
      {/if}
    {/if}
  {:else if reasonText}
    <p class="note" data-testid="scope-unknown" data-reason={assignment?.reason}>{reasonText}</p>
  {/if}
</section>

<style>
  .scope {
    flex: 1 1 100%;
    min-width: 0;
    display: grid;
    gap: 0.35rem;
  }
  .note {
    margin: 0;
    font-size: 0.78rem;
    color: var(--muted);
  }
  .squares {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    max-height: 7.5rem;
    overflow: auto;
  }
  .sq {
    display: inline-block;
    width: 10px;
    height: 10px;
    border-radius: 2px;
  }
  .sq.ring {
    outline: 2px solid var(--bad);
    outline-offset: 1px;
  }
  .hosts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }
  .host {
    display: inline-flex;
    gap: 0.45rem;
    align-items: center;
    padding: 0.25rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
    color: var(--text);
    cursor: pointer;
    font: inherit;
  }
  .host[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .sw {
    width: 9px;
    height: 9px;
    border-radius: 2px;
    display: inline-block;
  }
  .small {
    font-size: 0.76rem;
  }
</style>
