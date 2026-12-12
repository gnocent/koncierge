<script lang="ts">
  // The sheet of a topic or of a group, in the column of the right of Teams (EQ-1, S-8): its team, what it writes, and who reads it (for a
  // topic) or what it reads (for a group) as gauges of the rate. A line in amber is read across portfolios: the other side belongs to another team.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import { api, type TeamFlow, type TeamObject } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';

  let {
    kind,
    name,
    cluster,
    at,
    flow,
    links,
    onopen,
    onclose,
  }: {
    kind: 'topic' | 'group';
    name: string;
    cluster: string;
    at: number | undefined;
    flow: TeamFlow[] | null;
    links: { first: string; second: string; third: string };
    /** Opens another sheet: `team:<name>`, `t:<topic>` or `g:<group>`. */
    onopen: (id: string) => void;
    onclose: () => void;
  } = $props();

  // The three ways leave the screen of Teams: all go under « Open ».
  const ouvrir = $derived<Entree[]>([
    { key: 'first', picto: 'streams', label: kind === 'topic' ? t('teams.object.topic') : t('teams.object.group'), href: links.first, testid: 'team-object-link-first' },
    { key: 'second', picto: kind === 'topic' ? 'people' : 'gauge', label: kind === 'topic' ? t('teams.object.consumers') : t('teams.object.lag'), href: links.second, testid: 'team-object-link-second' },
    { key: 'third', picto: kind === 'topic' ? 'shield' : 'flow', label: kind === 'topic' ? t('teams.object.access') : t('teams.object.flow'), href: links.third, testid: 'team-object-link-third' },
  ]);
  type Side = { name: string; rate: number; team: string };
  // What the flow of every team says of this object: the topic's team and rate, the group's team, and the lines on the other side.
  const found = $derived.by(() => {
    let team: string | null = null;
    let rate = 0;
    const lines = new Map<string, Side>();
    for (const f of flow ?? []) {
      if (kind === 'topic') {
        const tp = f.topics.find((x) => x.name === name);
        if (tp) [team, rate] = [f.name, tp.rate];
        for (const g of f.groups) {
          const read = g.reads.find((r) => r.topic === name);
          if (read) lines.set(g.name, { name: g.name, rate: read.rate, team: g.team ?? '' });
        }
      } else {
        for (const g of f.groups) {
          if (g.name !== name) continue;
          team = g.team ?? '';
          for (const r of g.reads) lines.set(r.topic, { name: r.topic, rate: r.rate, team: f.name });
        }
      }
    }
    return team === null ? null : { team, rate, lines: [...lines.values()].sort((a, b) => b.rate - a.rate) };
  });
  // An object that the flow does not hold (only the busiest topics are in it, nothing without a rate): its line of the objects says its team and rate.
  let row = $state.raw<{ name: string; item: TeamObject | null } | null>(null);
  $effect(() => {
    const [c, d, k, n, inFlow] = [cluster, at, kind, name, found !== null];
    if (inFlow) return;
    const ctl = new AbortController();
    api
      .teamObjects(c, { type: k, q: n, limit: 100 }, d, ctl.signal)
      .then((r) => {
        if (!ctl.signal.aborted) row = { name: `${k}:${n}`, item: r.items.find((o) => o.type === k && o.name === n) ?? null };
      })
      .catch(() => {
        if (!ctl.signal.aborted) row = { name: `${k}:${n}`, item: null };
      });
    return () => ctl.abort();
  });
  const alone = $derived(found === null && row?.name === `${kind}:${name}` ? row.item : null);
  const waiting = $derived(found === null && row?.name !== `${kind}:${name}`);
  const max = $derived(Math.max(1, ...(found?.lines.map((l) => l.rate) ?? [])));
  const amber = $derived(found ? found.lines.some((l) => l.team !== found.team) : false);
  const other = (l: Side) => (found ? l.team !== found.team : false);
</script>

<div data-testid="team-object-sheet" data-kind={kind} data-object={name}>
  <div class="line">
    <b class="kind">{kind === 'topic' ? t('teams.object.topic') : t('teams.object.group')}</b>
    <button type="button" class="close" onclick={onclose} data-testid="team-object-close">{t('teams.sheet.close')}</button>
  </div>
  <div class="mono name" data-testid="team-object-name">{name}</div>
  {#if !found && alone}
    <button type="button" class="team" onclick={() => onopen(`team:${alone.team ?? ''}`)} data-testid="team-object-team" data-team={alone.team ?? ''}>
      <b>{alone.team ? alone.team : t('teams.sheet.none')}</b>
    </button>
    {#if alone.rate !== undefined}<span data-testid="team-object-rate">{t(kind === 'topic' ? 'teams.object.written' : 'teams.object.rate', { n: num(alone.rate) })}</span>{/if}
  {:else if waiting}
    <p class="muted loading">{t('common.loading')}</p>
  {:else if !found}
    <p class="muted" data-testid="team-object-gone">{t('teams.sheet.gone')}</p>
  {:else}
    <button type="button" class="team" onclick={() => onopen(`team:${found.team}`)} data-testid="team-object-team" data-team={found.team}>
      <b>{found.team === '' ? t('teams.sheet.none') : found.team}</b>
    </button>
    {#if kind === 'topic'}<span data-testid="team-object-rate">{t('teams.object.written', { n: num(found.rate) })}</span>{/if}
    <div class="lines">
      <b class="muted small">{kind === 'topic' ? t('teams.object.readBy') : t('teams.object.reads')}</b>
      {#each found.lines as l (l.name)}
        <button type="button" class="side" onclick={() => onopen(`${kind === 'topic' ? 'g' : 't'}:${l.name}`)} data-testid="team-object-line" data-other={other(l)}>
          <span class="bar" class:warn={other(l)}><i style:width="{Math.max(3, (l.rate / max) * 100)}%"></i></span>
          <span class="mono cut" title={l.name}>{l.name}</span>
          <span class="muted nowrap">{t('teams.object.rate', { n: num(l.rate) })}</span>
        </button>
      {:else}
        <span class="muted small" data-testid="team-object-none">{kind === 'topic' ? t('teams.object.noGroup') : t('teams.object.noTopic')}</span>
      {/each}
      {#if amber}<span class="muted small" data-testid="team-object-amber">{t('teams.object.amber')}</span>{/if}
    </div>
  {/if}
  <div class="go"><ObjectMenu {ouvrir} cle={`${kind === 'topic' ? 't' : 'g'}:${name}`} titre={`${name} · ${kind === 'topic' ? t('teams.object.topic') : t('teams.object.group')}`} testid="team-object-menu" /></div>
</div>

<style>
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .kind {
    font-size: var(--t3);
  }
  .close {
    margin-left: auto;
  }
  .name {
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
  .team,
  .side {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    padding: var(--s1) 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-family: inherit;
    text-align: left;
    cursor: pointer;
  }
  .team {
    overflow-wrap: anywhere;
  }
  .lines {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-top: var(--s2);
  }
  .bar {
    flex: none;
    width: 40px;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .bar.warn i {
    background: var(--warn);
  }
  .cut {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nowrap {
    white-space: nowrap;
  }
  .small {
    font-size: var(--t1);
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s3);
  }
</style>
