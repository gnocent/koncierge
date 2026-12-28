<script lang="ts" module>
  export type ScopeKind = 'all' | 'family' | 'team' | 'topics';
</script>

<script lang="ts">
  // The part of the cluster that a rebalance covers: all of it, a family of topics, a team, or some topics; whether the internal
  // topics of Kafka stay out (they do by default); and the brokers that receive nothing. The form owns what is chosen, the preview
  // says what it makes: which part, and how much of the cluster it is.
  import { api, type ClusterMap, type Family } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import Blocks, { type Choice } from './Blocks.svelte';
  import BrokerPicker from './BrokerPicker.svelte';
  import TopicAdder from './TopicAdder.svelte';

  const MOST_TOPICS = 100;

  let {
    cluster,
    kind = $bindable('all'),
    family = $bindable(''),
    team = $bindable(''),
    topics = $bindable([]),
    internal = $bindable(false),
    avoid = $bindable([]),
    map,
  }: {
    cluster: string;
    kind?: ScopeKind;
    family?: string;
    team?: string;
    topics?: string[];
    /** Take in the internal topics of Kafka. */
    internal?: boolean;
    avoid?: number[];
    /** The brokers, for those set aside; null while they are read. */
    map: ClusterMap | null;
  } = $props();

  const kinds = $derived<Choice<ScopeKind>[]>([
    { value: 'all', text: t('placement.scope.all') },
    { value: 'family', text: t('placement.scope.family') },
    { value: 'team', text: t('placement.scope.team') },
    { value: 'topics', text: t('placement.scope.topicsBlock') },
  ]);

  // The families found by the search, and the one chosen (kept with its counts when it leaves the list).
  let q = $state('');
  let found = $state.raw<Family[]>([]);
  let chosen = $state.raw<Family | null>(null);
  $effect(() => {
    if (kind !== 'family') return;
    const ctrl = new AbortController();
    const text = q;
    const timer = setTimeout(() => {
      api.families(cluster, { q: text || undefined, limit: 8, offset: 0 }, ctrl.signal).then(
        (r) => (found = r.items ?? []),
        () => {},
      );
    }, 200);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  });
  function takeFamily(f: Family) {
    chosen = f;
    family = f.name;
  }
  function dropFamily() {
    chosen = null;
    family = '';
  }

  let teams = $state.raw<{ name: string; topics: number }[] | null>(null);
  $effect(() => {
    if (kind !== 'team' || teams) return;
    const ctrl = new AbortController();
    api.teams(cluster, undefined, ctrl.signal).then(
      (r) => (teams = (r.items ?? []).map((x) => ({ name: x.name, topics: x.topics })).filter((x) => x.name)),
      () => {
        if (!ctrl.signal.aborted) teams = [];
      },
    );
    return () => ctrl.abort();
  });
  const teamChoices = $derived<Choice<string>[]>((teams ?? []).map((x) => ({ value: x.name, text: x.name, tag: tn('placement.scope.teamTopics', x.topics) })));

  let adding = $state(false);
  let addQ = $state('');
  const addTopic = (name: string) => {
    if (!topics.includes(name) && topics.length < MOST_TOPICS) topics = [...topics, name];
  };
  const dropTopic = (name: string) => (topics = topics.filter((x) => x !== name));

  const alive = $derived((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost).map((b) => b.id));
  const flip = (id: number) => (avoid = avoid.includes(id) ? avoid.filter((x) => x !== id) : [...avoid, id]);
  const put = (ids: number[], on: boolean) => (avoid = on ? [...avoid, ...ids.filter((x) => !avoid.includes(x))] : avoid.filter((x) => !ids.includes(x)));

  function choose(k: ScopeKind) {
    kind = k;
  }
</script>

<h4 class="step">{t('placement.scope.label')}</h4>
<Blocks bare label={t('placement.scope.label')} choices={kinds} value={kind} onchange={choose} note={t(`placement.scope.help.${kind}` as 'placement.scope.help.all')} name="scope" />

{#if kind === 'family'}
  <div class="pick" data-testid="scope-pick-family">
    {#if chosen || family}
      <span class="chip on" data-testid="scope-family-chosen">
        <span class="ct" title={family}>{family}</span>
        {#if chosen}<span class="muted">{t('placement.scope.famCount', { topics: num(chosen.topics), partitions: num(chosen.partitions) })}</span>{/if}
        <button type="button" class="x" aria-label={t('placement.parts.remove', { topic: family })} onclick={dropFamily} data-testid="scope-family-drop">×</button>
      </span>
    {:else}
      <input type="search" bind:value={q} placeholder={t('placement.scope.searchFamily')} aria-label={t('placement.scope.searchFamily')} autocomplete="off" data-testid="scope-family-search" />
      <div class="names" role="group" aria-label={t('placement.scope.family')}>
        {#each found as f (f.name)}
          <button type="button" onclick={() => takeFamily(f)} data-testid={`scope-family-${f.name}`}>{f.name} <span class="muted">{t('placement.scope.famCount', { topics: num(f.topics), partitions: num(f.partitions) })}</span></button>
        {:else}
          <span class="muted small">{t('placement.scope.noFamily')}</span>
        {/each}
      </div>
    {/if}
  </div>
{:else if kind === 'team'}
  <div class="pick" data-testid="scope-pick-team">
    {#if teams === null}
      <p class="muted small loading">{t('common.loading')}</p>
    {:else if !teamChoices.length}
      <p class="muted small" data-testid="scope-team-none">{t('placement.scope.noTeam')}</p>
    {:else}
      <Blocks label={t('placement.scope.team')} choices={teamChoices} value={team || null} onchange={(v) => (team = v)} name="scope-team" bare />
    {/if}
  </div>
{:else if kind === 'topics'}
  <div class="pick" data-testid="scope-pick-topics">
    <div class="chips">
      {#each topics as name (name)}
        <span class="chip on" data-testid={`scope-topic-${name}`}>
          <span class="ct" title={name}>{name}</span>
          <button type="button" class="x" aria-label={t('placement.parts.remove', { topic: name })} onclick={() => dropTopic(name)} data-testid={`scope-topic-drop-${name}`}>×</button>
        </span>
      {/each}
      {#if topics.length < MOST_TOPICS}<TopicAdder {cluster} taken={topics} onadd={addTopic} bind:open={adding} bind:q={addQ} />{/if}
    </div>
    <p class="muted small" data-testid="scope-topics-count">{t('placement.scope.topicsMax', { n: num(topics.length) })}</p>
  </div>
{/if}

{#if kind !== 'all'}
  <label class="switch" data-testid="scope-internal-label">
    <input type="checkbox" checked={!internal} onchange={(e) => (internal = !e.currentTarget.checked)} data-testid="scope-internal" />
    <span>{t('placement.scope.internal')}</span>
  </label>
  <p class="help muted small">{t('placement.scope.internalHelp')}</p>
{/if}

<h4 class="step">{t('placement.avoid.title')}</h4>
{#if map}
  <BrokerPicker
    {map}
    picked={avoid}
    ontoggle={flip}
    onset={(ids, on) => put(ids, on)}
    title={t('placement.avoid.help')}
    name="avoid"
    off={(b) => b.lost}
    none={() => (avoid = [])}
    all={() => (avoid = [...alive])}
  />
{:else}
  <p class="help muted loading">{t('common.loading')}</p>
{/if}

<style>
  .step {
    flex: 1 1 100%;
    margin: var(--s1) 0 0;
    font-size: var(--t2);
    font-weight: 600;
  }
  .pick {
    flex: 1 1 100%;
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .names,
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .names button {
    padding: 0 var(--s2);
    font-size: var(--t1);
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    max-width: 100%;
    min-width: 0;
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: var(--t1);
    background: var(--layer);
  }
  .chip.on {
    border-color: var(--pick-border);
    background: var(--pick-bg);
    color: var(--pick-ink);
    font-weight: 600;
  }
  .ct {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .x {
    border: none;
    background: none;
    box-shadow: none;
    padding: 0 var(--s1);
    color: var(--muted);
    cursor: pointer;
  }
  .switch {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    flex: 1 1 100%;
    font-size: var(--t1);
    cursor: pointer;
  }
  .help {
    flex: 1 1 100%;
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  input[type='search'] {
    max-width: 22rem;
  }
</style>
