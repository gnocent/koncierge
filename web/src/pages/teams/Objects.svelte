<script lang="ts">
  // The objects of the teams: every topic and consumer group, a hundred at a time. The sort, the filters and the page are served, and in the address.
  import Broken from '../../components/frame/Broken.svelte';
  import { untrack } from 'svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import SparkPair from '../../components/SparkPair.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { api } from '../../lib/api';
  import type { TeamObject, TeamObjects, Teams } from '../../lib/api/flow';
  import { rateWords } from '../../lib/flow';
  import { num } from '../../lib/format';
  import { count } from '../../lib/groupSay';
  import { periodColumns } from '../../lib/period';
  import { packets } from '../../lib/topics/series';
  import { t, type Key } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { router } from '../../lib/router.svelte';
  import { NOBODY } from './address';
  import { commitRate, curveKeys, objectCells, readQuery, teamParam, type ObjectSort, type ObjectType } from './objects';
  import type { Words } from './top';

  const PAGE = 100, MOST = 5;
  let {
    cluster,
    at,
    register,
    teams,
    words,
    picked,
    onpick,
    stale = false,
  }: {
    cluster: string;
    at: number | undefined;
    register: (p: Poll) => void;
    /** The reading of the screen: the teams and what they own. */
    teams: Teams | null;
    words: Words;
    /** `topic:<name>` or `group:<name>`. */
    picked: string | undefined;
    onpick: (kind: ObjectType, name: string) => void;
    /** The cluster no longer answers: the rows are those of its last reading. */
    stale?: boolean;
  } = $props();

  const names = $derived((teams?.items ?? []).map((o) => o.name));
  const ask = $derived(readQuery(router.query, names));
  const key = $derived(JSON.stringify(ask));

  const poll = new Poll();
  let data = $state.raw<TeamObjects | null>(null);
  $effect(() => {
    const [c, d, k] = [cluster, at, key];
    const a = JSON.parse(k) as typeof ask;
    const q = { type: a.types.join(',') || 'topic,group', team: a.teams, q: a.text || undefined, sort: a.sort, desc: a.desc, limit: PAGE, offset: a.offset };
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await api.teamObjects(c, q, d, signal);
        if (!signal.aborted) data = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });
  const items = $derived(data?.items ?? []);

  // The curves of the page: one `grid` call per kind (cut by 200 keys), never one per row. A topic: what is written; a consumer group: its commits.
  type Curve = { from: number; step: number; cells: (number | null)[] };
  let curves = $state.raw(new Map<string, Curve>());
  const win = $derived(router.query.get('win'));
  // The column of the curves is folded away until asked for: nothing is read for it then.
  let drawn = $state(false);
  $effect(() => {
    const [c, d, w, keys] = [cluster, at, win, JSON.stringify(drawn ? curveKeys(items) : { topic: [], group: [] })];
    // Live, the curves are read again with each reading of the table.
    void data;
    const ks = JSON.parse(keys) as ReturnType<typeof curveKeys>;
    if (!ks.topic.length && !ks.group.length) {
      untrack(() => (curves = new Map()));
      return;
    }
    const ctl = new AbortController();
    untrack(() => {
      const { cols, step } = periodColumns(w);
      const to = d ?? Date.now();
      const ask = (kind: 'topic_end' | 'group_commits', names: string[], type: string) =>
        Promise.all(packets(names).map((k) => api.grid(c, kind, { keys: k }, to - cols * step * 1000, to, cols, d, ctl.signal).catch(() => null))).then((gs) =>
          gs.flatMap((g) => (g?.rows ?? []).map((r) => [`${type}:${r.key}`, { from: g!.from, step: g!.step, cells: kind === 'group_commits' ? commitRate(r.cells) : r.cells }] as const)),
        );
      Promise.all([ask('topic_end', ks.topic, 'topic'), ask('group_commits', ks.group, 'group')]).then((all) => {
        if (!ctl.signal.aborted) curves = new Map(all.flat());
      });
    });
    return () => ctl.abort();
  });

  // A filter or a sort goes back to the first page. A team per parameter: a name may hold a comma.
  function go(change: (q: URLSearchParams) => void) {
    const q = new URLSearchParams(router.query);
    q.delete('offset');
    change(q);
    router.go(`${router.path}?${q}`, true);
  }
  const put = (q: URLSearchParams, k: string, values: string[]) => (q.delete(k), values.forEach((v) => q.append(k, v)));
  const flip = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
  const toggleTeam = (name: string) => go((q) => put(q, 'team', flip(ask.teams, name)));
  const toggleType = (type: ObjectType) => go((q) => (ask.types.includes(type) && ask.types.length === 1 ? q.delete('type') : q.set('type', flip(ask.types, type).join(','))));

  // What is ticked, then the teams with the most: the others are in the list.
  const boxes = $derived.by(() => {
    if (!data) return [];
    const all = [{ name: NOBODY, n: data.none }, ...data.teams.map((x) => ({ name: teamParam(x.name), n: x.n }))];
    return all.sort((a, b) => Number(ask.teams.includes(b.name)) - Number(ask.teams.includes(a.name)) || Number(b.name === NOBODY) - Number(a.name === NOBODY) || b.n - a.n);
  });
  const shown = $derived(boxes.slice(0, Math.max(ask.teams.length, boxes.length > MOST + 1 ? MOST : boxes.length)));
  const others = $derived(boxes.slice(shown.length));

  const cells = $derived(new Map(items.map((o) => [`${o.type}:${o.name}`, objectCells(o, teams, words)])));
  // The square root keeps the small topics visible beside a big one.
  const fat = $derived(Math.max(1, ...items.map((o) => o.bytes ?? 0)));
  type Id = keyof ReturnType<typeof objectCells>;
  const HEAD: [Id | 'name', Key, ObjectSort | undefined, boolean?][] = [
    ['name', 'eq.obj.name', 'name'], ['team', 'eq.d.team', 'team'], ['rule', 'eq.obj.rule', undefined], ['size', 'eq.table.size', undefined],
    ['rate', 'eq.obj.rate', 'rate', true], ['links', 'eq.obj.links', undefined], ['state', 'eq.obj.state', 'todo'],
  ];
  const columns = $derived<Column<TeamObject>[]>(
    HEAD.filter(([id]) => at === undefined || id !== 'size').map(([id, label, sort, num]) => ({
      id, label: t(label), sort, num, help: id === 'size' ? t('col.barHelp') : undefined,
      text: (o: TeamObject) => (id === 'name' ? o.name : cells.get(`${o.type}:${o.name}`)![id].text),
      cell: id === 'name' ? undefined : id === 'team' ? teamCell : id === 'rule' ? ruleCell : id === 'state' ? stateCell : id === 'links' ? linksCell : id === 'size' ? sizeCell : undefined,
    })).flatMap((c) => (c.id === 'rate' ? [c, { id: 'trend', fold: 'always' as const, label: t('eq.obj.trend'), text: () => '', cell: trendCell }] : [c])),
  );
</script>

{#snippet box(on: boolean, text: string, n: number, testid: string, flipIt: () => void)}
  <button type="button" class="tick" aria-pressed={on} onclick={flipIt} data-testid={testid}><i aria-hidden="true">{on ? '✓' : ''}</i><span title={text}>{text}</span><b>{count(n)}</b></button>
{/snippet}
{#snippet teamBox(x: { name: string; n: number })}
  {@render box(ask.teams.includes(x.name), x.name === NOBODY ? t('eq.draw.nobody') : x.name, x.n, x.name === NOBODY ? 'org-team-none' : `org-team-${x.name}`, () => toggleTeam(x.name))}
{/snippet}
{#snippet said(o: TeamObject, id: Id)}
  {@const c = cells.get(`${o.type}:${o.name}`)![id]}
  <span class={c.tone}>{c.text}</span>
{/snippet}
{#snippet sizeCell(o: TeamObject)}
  <span class="size">{#if o.bytes !== undefined}<span class="track"><span style:width="{Math.sqrt(o.bytes / fat) * 100}%"></span></span>{/if}{cells.get(`${o.type}:${o.name}`)!.size.text}</span>
{/snippet}
{#snippet trendCell(o: TeamObject)}
  {@const s = curves.get(`${o.type}:${o.name}`)}
  {#if s}
    {#if o.type === 'topic'}
      <SparkPair read={[]} intake={s.cells} from={s.from} step={s.step} w={64} h={16} testid="teams-objects-spark" fmt={rateWords} name={o.name} />
    {:else}
      <SparkPair read={s.cells} intake={[]} from={s.from} step={s.step} w={64} h={16} testid="teams-objects-spark" fmt={(n) => t('eq.obj.commits', { rate: num(n) })} name={o.name} />
    {/if}
  {/if}
{/snippet}
{#snippet teamCell(o: TeamObject)}{@render said(o, 'team')}{/snippet}
{#snippet ruleCell(o: TeamObject)}{@render said(o, 'rule')}{/snippet}
{#snippet linksCell(o: TeamObject)}{@render said(o, 'links')}{/snippet}
{#snippet stateCell(o: TeamObject)}{@render said(o, 'state')}{/snippet}

<div class="objects" data-testid="teams-objects">
  <div class="bar" data-testid="org-team-filter">
    <div>
      {#each ['topic', 'group'] as const as type (type)}
        {@render box(ask.types.includes(type), t(type === 'topic' ? 'eq.d.topics' : 'eq.d.groups'), data?.counts[type] ?? 0, `teams-objects-type-${type}`, () => toggleType(type))}
      {/each}
      <input type="search" value={ask.text} placeholder={t('eq.obj.search')} aria-label={t('eq.obj.search')} onchange={(e) => go((q) => (e.currentTarget.value.trim() ? q.set('q', e.currentTarget.value.trim()) : q.delete('q')))} data-testid="teams-objects-search" />
    </div>
    <div>
      {#each shown as x (x.name)}{@render teamBox(x)}{/each}
      {#if others.length}
        <button type="button" class="tick" popovertarget="teams-objects-others" data-testid="teams-objects-more">{words.tn('eq.obj.others', others.length, { n: count(others.length) })} ▾</button>
        <div id="teams-objects-others" class="others" popover="auto">
          {#each others as x (x.name)}{@render teamBox(x)}{/each}
        </div>
      {/if}
    </div>
  </div>
  {#if data && items.length === 0}
    <p class="muted" data-testid="teams-objects-empty">{t('teams.objects.empty')}</p>
  {:else if data}
    <div class="rows">
      <DataTable
        {columns}
        onshown={(ids) => (drawn = ids.includes('trend'))}
        rows={items}
        cle={(o) => `${o.type}:${o.name}`}
        sort={ask.sort}
        down={ask.desc}
        onsort={(k, down) => go((q) => (q.set('sort', k), q.set('desc', String(down))))}
        testid="teams-objects-table"
        rowAttrs={(o) => ({ 'data-testid': 'teams-objects-row', 'data-type': o.type, 'data-name': o.name, 'data-team': o.team ?? '' })}
        choisi={picked}
        onchoisi={(k) => onpick(k.startsWith('topic:') ? 'topic' : 'group', k.slice(k.indexOf(':') + 1))}
        stale={stale || poll.status === 'failed'}
      >
        {#snippet name(o)}
          <span class="who"><svg width="16" height="16" aria-hidden="true"><DrawPicto name={o.type === 'topic' ? 'queue' : 'people'} x={0} y={0} size={16} /></svg><b><Broken text={o.name} /></b></span>
        {/snippet}
      </DataTable>
    </div>
    {#if data.total > PAGE}
      <div class="pager" data-testid="teams-objects-pager">
        <button type="button" disabled={ask.offset === 0} onclick={() => router.set({ offset: ask.offset - PAGE > 0 ? ask.offset - PAGE : null }, false)} data-testid="teams-objects-prev">{t('teams.objects.prev')}</button>
        <span class="muted" data-testid="teams-objects-range">{t('teams.objects.range', { from: count(ask.offset + 1), to: count(Math.min(data.total, ask.offset + PAGE)), total: count(data.total) })}</span>
        <button type="button" disabled={ask.offset + PAGE >= data.total} onclick={() => router.set({ offset: ask.offset + PAGE }, false)} data-testid="teams-objects-next">{t('teams.objects.next')}</button>
      </div>
    {/if}
  {:else if poll.status === 'nodata'}
    <p class="muted" data-testid="no-data">{t('panel.noData')}</p>
  {:else if poll.status === 'failed'}
    <p>{t('common.error', { msg: poll.message })}</p>
  {:else}
    <p class="muted loading">{t(poll.status === 'waiting' ? 'panel.firstReading' : 'common.loading')}</p>
  {/if}
</div>

<style>
  .objects {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 320px;
    min-width: 0;
  }
  .bar,
  .bar > div {
    display: flex;
    gap: var(--s2);
  }
  .bar {
    flex-direction: column;
    padding: var(--s2) var(--s3);
  }
  .bar > div {
    flex-wrap: wrap;
    align-items: center;
  }
  input {
    margin-left: auto;
    width: 180px;
    max-width: 100%;
  }
  .tick {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-height: 26px;
    padding: 0 var(--s2);
    font-size: var(--t2);
  }
  .tick[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .tick i {
    width: 13px;
    height: 13px;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    font-style: normal;
    font-size: var(--t1);
    line-height: 13px;
  }
  .tick span {
    max-width: 12rem;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .others:popover-open {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    max-height: 60vh;
    overflow: auto;
    padding: var(--s2);
  }
  .rows {
    flex: 1 1 0;
    min-height: 0;
  }
  .size {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .track {
    display: inline-block;
    width: clamp(28px, 3.5vw, 64px);
    height: 10px;
    background: color-mix(in srgb, var(--muted) 14%, transparent);
  }
  .track span {
    display: block;
    height: 100%;
    background: linear-gradient(color-mix(in srgb, var(--kept) 25%, transparent), color-mix(in srgb, var(--kept) 60%, transparent));
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  p {
    padding: 0 var(--s3);
  }
  .pager {
    display: flex;
    align-items: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .muted {
    color: var(--muted);
  }
</style>
