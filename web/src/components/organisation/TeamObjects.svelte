<script lang="ts">
  // The objects of the teams (A12): a flat inventory, a row for each topic, consumer group and principal, with its team and its rate. Two rows
  // of tokens narrow it (the type, the team); each counts with every filter but its own, so a count never moves when its own row is changed.
  // The filters, the sort and the page are in the address; the team is the same `team` as the line "Filtrer" of the page.
  import { untrack } from 'svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import { api, type TeamObjects, type TeamObject } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { periodColumns } from '../../lib/period';
  import { packets } from '../../lib/topics/series';
  import Spark from '../Spark.svelte';
  import { Poll } from '../../lib/poll.svelte';
  import { router } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';

  const PAGE = 100;
  let {
    cluster,
    base,
    at,
    keep,
    register,
    onopen,
    picked = null,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** A topic or a group opens its sheet in the column (`t:<name>`, `g:<name>`); a principal is a link to the Security. */
    onopen: (id: string) => void;
    /** The `open` of the address, to mark the row. */
    picked?: string | null;
  } = $props();

  const TYPES = ['topic', 'group', 'principal'] as const;
  const type = $derived.by(() => {
    const v = router.query.get('type');
    return TYPES.find((x) => x === v) ?? '';
  });
  const team = $derived(router.query.get('team') ?? '');
  const sortKey = $derived.by(() => {
    const v = router.query.get('sort');
    return v === 'name' || v === 'team' ? v : 'rate';
  });
  const desc = $derived(router.query.has('desc') ? router.query.get('desc') !== 'false' : sortKey === 'rate');
  const offset = $derived(Math.max(0, Number(router.query.get('offset')) || 0));

  const poll = new Poll();
  let data = $state.raw<TeamObjects | null>(null);
  $effect(() => {
    const q = { type: type || undefined, team: team || undefined, sort: sortKey, desc, limit: PAGE, offset };
    const [c, d] = [cluster, at];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await api.teamObjects(c, q, d, signal);
        if (!signal.aborted) data = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  const typeChoices = $derived<Choice<string>[]>([
    { value: '', key: 'all', text: `${t('teams.objects.type.all')} · ${num(data ? TYPES.reduce((s, k) => s + data!.counts[k], 0) : 0)}` },
    ...TYPES.map((k) => ({ value: k, text: `${t(`teams.objects.type.${k}`)} · ${num(data?.counts[k] ?? 0)}` })),
  ]);
  const teamChoices = $derived<Choice<string>[]>([
    { value: '', key: 'all', text: t('teams.objects.team.all') },
    ...(data?.teams ?? []).map((x) => ({ value: x.name, text: `${x.name} · ${num(x.n)}` })),
    { value: '-', key: 'none', text: t('teams.objects.team.none', { n: num(data?.none ?? 0) }) },
  ]);
  // A filter or a sort goes back to the first page.
  const set = (p: Record<string, string | null>) => router.set({ offset: null, ...p }, false);
  const order = (k: 'name' | 'team' | 'rate') => {
    if (k === sortKey) set({ sort: k, desc: String(!desc) });
    else set({ sort: k === 'rate' ? null : k, desc: null });
  };
  const arrow = (k: string) => (sortKey === k ? (desc ? ' ↓' : ' ↑') : '');
  const ariaSort = (k: string) => (sortKey === k ? (desc ? 'descending' : 'ascending') : undefined);
  const idOf = (o: TeamObject) => (o.type === 'topic' ? `t:${o.name}` : o.type === 'group' ? `g:${o.name}` : null);
  const items = $derived(data?.items ?? []);

  // The trend of the visible rows (A12): one reading of each kind for each page of rows, over the period of the strip. The written rate of a
  // topic (`topic_end`), the commits of a group (`group_commits`, the only series keyed by the group); a principal has no curve and a missing
  // series draws nothing. The reading follows the key of the page (filters, sort, offset, period, date), not the ticks of the poll: the rows
  // are read without tracking, so a new answer with the same rows does not read again. Each family has its own scale.
  const win = $derived(router.query.get('win'));
  // The rows of the page, as a string: it changes with the page (filters, sort, offset, date) and not with a tick that brings the same rows.
  const pageRows = $derived(items.map((o) => `${o.type}:${o.name}`).join('\n'));
  let trend = $state.raw<{ from: number; step: number; cells: Map<string, (number | null)[]>; max: Record<'topic' | 'group', number> } | null>(null);
  $effect(() => {
    const [c, d, w, rows] = [cluster, at, win, pageRows];
    const names = { topic: [] as string[], group: [] as string[] };
    for (const r of rows ? rows.split('\n') : []) {
      const i = r.indexOf(':');
      if (r.slice(0, i) === 'topic') names.topic.push(r.slice(i + 1));
      else if (r.slice(0, i) === 'group') names.group.push(r.slice(i + 1));
    }
    if (!names.topic.length && !names.group.length) {
      untrack(() => (trend = null));
      return;
    }
    const ctl = new AbortController();
    const { cols, step } = periodColumns(w);
    const to = d ?? untrack(() => Date.now());
    const read = (kind: 'topic_end' | 'group_commits', keys: string[]) =>
      Promise.all(packets(keys).map((ks) => api.grid(c, kind, { keys: ks }, to - cols * step * 1000, to, cols, d, ctl.signal).catch(() => null)));
    Promise.all([read('topic_end', names.topic), read('group_commits', names.group)]).then(([a, b]) => {
      if (ctl.signal.aborted) return;
      const cells = new Map<string, (number | null)[]>();
      const max = { topic: 0, group: 0 };
      const all = [...a, ...b].filter((g) => g !== null);
      for (const [fam, gs] of [['topic', a], ['group', b]] as const)
        for (const g of gs) for (const r of g?.rows ?? []) {
          cells.set(`${fam}:${r.key}`, r.cells);
          for (const v of r.cells) if (v !== null && v > max[fam]) max[fam] = v;
        }
      trend = all.length ? { from: all[0].from, step: all[0].step, cells, max } : null;
    });
    return () => ctl.abort();
  });
  const maxRate = $derived(Math.max(1, ...items.map((o) => o.rate ?? 0)));
</script>

<div class="objects" data-testid="teams-objects">
  {#if data?.principals && data.principals !== 'ok'}
    <p class="banner warn" data-testid="teams-objects-principals-state">{t('org.teams.principalsState', { state: data.principals })}</p>
  {/if}
  <div class="tokens" data-testid="teams-objects-tokens">
    <Blocks label={t('teams.objects.head.type')} choices={typeChoices} value={type} onchange={(v) => set({ type: v || null })} name="teams-objects-type" bare />
    <Blocks label={t('teams.objects.team.label')} choices={teamChoices} value={team} onchange={(v) => set({ team: v || null })} name="teams-objects-team" bare />
  </div>
  {#if data && items.length === 0}
    <p class="muted none" data-testid="teams-objects-empty">{t('teams.objects.empty')}</p>
  {:else if data}
    <div class="scroll">
      <table class="data dense" aria-label={t('teams.objects.label')} data-testid="teams-objects-table">
        <thead>
          <tr>
            <th>{t('teams.objects.head.type')}</th>
            <th aria-sort={ariaSort('name')}><button class="sort" onclick={() => order('name')} data-testid="teams-objects-sort-name">{t('teams.objects.head.name')}{arrow('name')}</button></th>
            <th aria-sort={ariaSort('team')}><button class="sort" onclick={() => order('team')} data-testid="teams-objects-sort-team">{t('teams.objects.head.team')}{arrow('team')}</button></th>
            <th aria-sort={ariaSort('rate')}><button class="sort" onclick={() => order('rate')} data-testid="teams-objects-sort-rate">{t('teams.objects.head.rate')}{arrow('rate')}</button></th>
            <th>{t('teams.objects.head.trend')}</th>
          </tr>
        </thead>
        <tbody>
          {#each items as o (o.type + o.name)}
            {@const id = idOf(o)}
            <tr class:on={id !== null && picked === id} data-testid="teams-objects-row" data-type={o.type} data-name={o.name} data-team={o.team ?? ''}>
              <td class="kind">{t(`teams.objects.kind.${o.type}`)}</td>
              <td class="name">
                {#if id !== null}
                  <button type="button" class="open mono" aria-pressed={picked === id} onclick={() => onopen(id)} use:tip={o.name} data-testid="teams-objects-open">{o.name}</button>
                {:else}
                  <a class="open mono" href={keep(`${base}/security`, { open: `p:${o.name}` })} use:tip={o.name} data-testid="teams-objects-open">{o.name}</a>
                {/if}
              </td>
              <td data-testid="teams-objects-team-cell">
                {#if o.team}{o.team}{:else}<span class="word warn">{t('teams.objects.toAttach')}</span>{/if}
              </td>
              <td class="rate" data-testid="teams-objects-rate">
                {#if o.type === 'principal'}
                  <span class="muted">{t('teams.objects.noOwnRate')}</span>
                {:else if o.rate === undefined}
                  <span class="muted">—</span>
                {:else}
                  <span class="bar"><i style:width="{o.rate > 0 ? Math.max(3, (o.rate / maxRate) * 100) : 0}%"></i></span>
                  <b>{t('teams.objects.rate', { n: num(o.rate) })}</b>
                {/if}
              </td>
              <td class="trend" data-testid="teams-objects-trend">
                {#if o.type !== 'principal' && trend?.cells.get(`${o.type}:${o.name}`)}
                  <Spark cells={trend.cells.get(`${o.type}:${o.name}`)!} from={trend.from} step={trend.step} max={trend.max[o.type as 'topic' | 'group']} w={96} h={18} testid="teams-objects-spark" />
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if data.total > PAGE}
      <div class="pager" data-testid="teams-objects-pager">
        <button type="button" disabled={offset === 0} onclick={() => router.set({ offset: offset - PAGE > 0 ? offset - PAGE : null }, false)} data-testid="teams-objects-prev">{t('teams.objects.prev')}</button>
        <span class="muted" data-testid="teams-objects-range">{t('teams.objects.range', { from: num(offset + 1), to: num(Math.min(data.total, offset + PAGE)), total: num(data.total) })}</span>
        <button type="button" disabled={offset + PAGE >= data.total} onclick={() => router.set({ offset: offset + PAGE }, false)} data-testid="teams-objects-next">{t('teams.objects.next')}</button>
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
    gap: var(--s2);
    min-width: 0;
  }
  .tokens {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .scroll {
    overflow-x: auto;
  }
  .sort {
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-family: inherit;
    cursor: pointer;
  }
  .name {
    max-width: 360px;
  }
  .open {
    display: block;
    max-width: 100%;
    overflow: hidden;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    text-align: left;
    text-overflow: ellipsis;
    white-space: nowrap;
    cursor: pointer;
  }
  .open:hover {
    text-decoration: underline;
  }
  .open:focus-visible {
    outline: 2px solid var(--accent);
  }
  tr.on {
    background: var(--accent-soft);
  }
  .word {
    font-size: var(--t1);
  }
  .word.warn {
    color: var(--warn);
  }
  .rate {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 160px;
  }
  .bar {
    display: block;
    flex: none;
    width: 60px;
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
  .pager {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
</style>
