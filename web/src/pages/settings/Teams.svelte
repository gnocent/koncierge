<script lang="ts">
  import Ways from '../../components/frame/Ways.svelte';
  import { newTab } from './newTab';
  // The teams drawn: a line each in the order that decides, a disc per cluster where it owns something; what is nobody's has the last
  // line. A cluster that was not read is hatched, never empty.
  import CurveIcon from '../../components/CurveIcon.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import { get } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { dateTime, num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { enc, href, router } from '../../lib/router.svelte';
  import { settingsState } from '../../lib/settingsState.svelte';
  import { tip } from '../../lib/tip';
  import { addressOf, clusterFacts } from './facts';
  import { panel } from './panel.svelte';
  import { owned, radius, type Cell, type Reach } from './teamsFacts';

  interface Team {
    name?: string;
    topics?: string[];
    groups?: string[];
    principals?: string[];
    webhook?: { url?: string };
    mail?: { to?: string[] };
  }

  let { teams, readOnly, onedit, onadd }: { teams: unknown[]; readOnly: boolean; onedit: () => void; onadd: () => void } = $props();

  let got = $state.raw<Reach>();
  let failure = $state('');
  $effect(() => {
    // Read again after a save.
    void settingsState.overview?.saved;
    get<Reach>('/teams/reach').then(
      (r) => ((got = r), (failure = '')),
      (e) => (failure = (e as Error).message),
    );
  });

  const ENVS = ['production', 'preproduction', 'development', ''] as const;
  // The clusters as they run, which are those the server counted; their environment is theirs.
  const followed = $derived(
    Array.isArray(panel.running)
      ? panel.running.map(clusterFacts).map((c) => ({ id: c.id, name: c.name, env: c.env }))
      : clusters.list.map((c) => ({ id: c.id, name: c.name, env: '' })),
  );
  const columns = $derived(ENVS.flatMap((env) => {
    const list = followed.filter((c) => (ENVS.includes(c.env as 'production') ? c.env : '') === env);
    return list.length ? [{ env, list }] : [];
  }));
  const ids = $derived(columns.flatMap((c) => c.list.map((x) => x.id)));
  const nameOf = (id: string) => followed.find((c) => c.id === id)?.name ?? id;

  const held = $derived(teams as Team[]);
  // A team being written has no name yet: its place says it, never the key of what is nobody's.
  const rows = $derived([
    ...held.map((team, i) => ({ key: `team:${team.name || `#${i}`}`, team, own: owned(got, team.name ?? '', ids) })),
    { key: 'team:', team: undefined as Team | undefined, own: owned(got, null, ids) },
  ]);
  const lu = $derived(addressOf(router.query).lu);
  const chosen = $derived(rows.find((r) => r.key === lu) ?? rows[rows.length - 1]);

  const figure = (n: number | undefined) => (n === undefined ? '—' : num(n));
  const says = (c: Cell) => {
    const name = nameOf(c.id);
    if (c.why === 'unread') return t('settingsLimits.teams.cell.unread', { cluster: name });
    const counts = `${tn('settingsLimits.limits.unit.topic', c.topics ?? 0)}, ${tn('settingsLimits.limits.unit.group', c.groups ?? 0)}`;
    if (c.why === 'stale') return t('settingsLimits.teams.cell.stale', { cluster: name, counts, time: dateTime(c.at!) });
    return c.why === 'groups' ? t('settingsLimits.teams.cell.groups', { cluster: name, counts }) : `${name} : ${counts}`;
  };

  // The names no team owns are listed on a cluster: the one with most of them.
  const orphans = $derived(
    [...(got?.none.clusters ?? [])].sort((a, b) => b.topics + b.groups - (a.topics + a.groups)).find((c) => c.topics + c.groups > 0),
  );
  const orgHref = (id: string) => href(`/c/${enc(id)}/org`, { tab: 'teams' });

  const patterns = (team: Team) => [
    { label: t('settings.form.teams.topics'), value: team.topics?.join(', ') },
    { label: t('settings.form.teams.groupsLabel'), value: team.groups?.join(', ') },
    { label: t('settings.form.teams.principals'), value: team.principals?.join(', ') },
  ];
  const sideRows = $derived.by(() => {
    const { team, own } = chosen;
    const counts = [
      { label: 'Topics', value: figure(own?.topics) },
      { label: 'Consumer groups', value: figure(own?.groups) },
    ];
    if (!team) return counts;
    return [
      { label: t('settings.form.teams.mail'), value: team.mail?.to?.join(', ') || t('settingsLimits.teams.noMail') },
      { label: t('settings.form.teams.webhook'), value: team.webhook?.url || t('settingsLimits.limits.box.channels.none') },
      ...patterns(team).flatMap((p) => (p.value ? [{ label: p.label, value: p.value, whole: true }] : [])),
      ...counts,
    ];
  });

  // A team that neither a mail nor a webhook reaches.
  const mute = $derived(held.filter((x) => x.name && !x.mail?.to?.length && !x.webhook?.url).map((x) => x.name!));
  $effect(() => {
    panel.seen = { section: 'teams', mute };
  });
  $effect(() => {
    panel.side = side;
    panel.tool = tool;
    panel.signs = [
      { signe: small, texte: t('settingsLimits.teams.sign.few') },
      { signe: middle, texte: t('settingsLimits.teams.sign.some') },
      { signe: large, texte: t('settingsLimits.teams.sign.many') },
      { signe: hatch, texte: t('settingsLimits.teams.sign.unread') },
    ];
    return () => ((panel.side = undefined), (panel.tool = undefined), (panel.signs = []), (panel.seen = undefined));
  });
</script>

{#snippet small()}<span class="disc" style:--r="5"></span>{/snippet}
{#snippet middle()}<span class="disc" style:--r="8"></span>{/snippet}
{#snippet large()}<span class="disc" style:--r="11"></span>{/snippet}
{#snippet hatch()}<span class="disc unread" style:--r="7"></span>{/snippet}

{#snippet tool()}
  {#if !readOnly}<button type="button" onclick={onadd} data-testid="settings-team-add">{t('settings.form.teams.add')}</button>{/if}
{/snippet}

{#snippet side()}
  <ObjectDetail
    icon={chosen.team ? 'team' : 'magnifier'}
    title={chosen.team ? (chosen.team.name ?? '') : t('settingsLimits.teams.nobody')}
    rows={sideRows}
    links={[]}
    actions={readOnly ? [] : [{ text: t(chosen.team ? 'settingsLimits.teams.edit' : 'settingsLimits.teams.patterns'), onclick: onedit, testid: 'settings-team-edit' }]}
  >
    {#snippet below()}
      {#if !chosen.team && got?.none.spread.length}
        <p class="muted">{t('settingsLimits.teams.spread')}</p>
        <dl class="spread">
          {#each got.none.spread as s (s.kind + s.name)}
            <dt use:tip={s.name}>{s.name}</dt>
            <dd>{tn('settingsLimits.teams.on', s.clusters)}</dd>
          {/each}
        </dl>
        <p class="muted">{t('settingsLimits.teams.attach')}</p>
      {/if}
      {#if got?.unread.length}<p class="muted">{t('settingsLimits.teams.unread', { list: got.unread.map(nameOf).join(', ') })}</p>{/if}
      {#if got?.stale?.length}<p class="muted">{t('settingsLimits.teams.stale', { list: got.stale.map((x) => `${nameOf(x.id)} (${dateTime(x.at)})`).join(', ') })}</p>{/if}
    {/snippet}
    {#snippet after()}
      <div class="ways">
        <Ways
          ways={!chosen.team && orphans
            ? [{ ...newTab(orgHref(orphans.id)), name: t('settingsLimits.teams.see', { n: num(orphans.topics + orphans.groups), cluster: nameOf(orphans.id) }) }]
            : followed.length
              ? [newTab(orgHref(orphans?.id ?? followed[0].id))]
              : []}
        />
      </div>
    {/snippet}
  </ObjectDetail>
{/snippet}

<div class="teams" data-testid="settings-teams-drawn">
  <p class="muted said">{t('settingsLimits.teams.order')}</p>
  {#if failure}<p class="bad" role="alert">{t('common.error', { msg: failure })}</p>{/if}
  <div class="scroll">
    <div class="row head">
      <span></span><span></span><span class="n">topics</span><span class="n">consumer groups</span>
      <span class="spots">
        {#each columns as col (col.env)}
          <span class="env" style:flex={col.list.length}>{t(`settingsFrame.env.${(col.env || 'none') as 'none'}`)}</span>
        {/each}
      </span>
    </div>
    <div class="lanes">
    <!-- The band of an environment runs from the first team to the last, behind the lines. -->
    <div class="row bands" aria-hidden="true">
      <span class="spots">
        {#each columns as col (col.env)}<span class="env" style:flex={col.list.length}></span>{/each}
      </span>
    </div>
    {#each rows as r, i (r.key)}
      <button type="button" class="row lane" class:nobody={!r.team} aria-pressed={chosen.key === r.key} onclick={() => router.set({ lu: r.key })} data-testid="settings-team:{r.team?.name ?? ''}">
        {#if r.team}<span class="order">{i + 1}</span>{:else}<CurveIcon name="magnifier" size={22} testid="settings-team-picto" />{/if}
        <span class="who">
          <b>{r.team ? r.team.name || t('settings.form.teams.new', { n: i + 1 }) : t('settingsLimits.teams.nobody')}</b>
          {#if r.team}
            <span class="mail" class:muted={!r.team.mail?.to?.length}>{#if r.team.mail?.to?.[0]}<CurveIcon name="mail" size={14} testid="settings-team-mail" />{:else}<svg class="nomail" viewBox="0 0 16 12" width="14" height="11" aria-hidden="true" data-testid="settings-team-nomail"><path d="M1 1h14v10H1zM1 2l7 5 7-5" /></svg>{/if}{r.team.mail?.to?.[0] ?? t('settingsLimits.teams.noMail')}</span>
          {:else}
            <span class="muted">{t('settingsLimits.teams.noPattern')}</span>
          {/if}
        </span>
        {#if r.own}
          <b class="n">{figure(r.own.topics)}</b><b class="n">{figure(r.own.groups)}</b>
          <span class="spots">
            {#each columns as col (col.env)}
              <span class="env" style:flex={col.list.length}>
                {#each col.list as c (c.id)}
                  {@const cell = r.own.cells.find((x) => x.id === c.id)!}
                  <span class="spot" use:tip={says(cell)} data-cluster={c.id} data-n={cell.n}>
                    {#if cell.why}<span class="disc unread" style:--r={cell.n ? radius(cell.n) : 6}></span>
                    {:else if cell.n}<span class="disc" class:hollow={!r.team} style:--r={radius(cell.n)}></span>
                    {:else}<span class="nil"></span>{/if}
                  </span>
                {/each}
              </span>
            {/each}
          </span>
        {:else}
          <span class="wait muted" data-testid="settings-team-unknown">{got ? t('settingsLimits.teams.notYet') : t('common.loading')}</span>
        {/if}
      </button>
    {/each}
    </div>
  </div>
</div>

<style>
  .teams {
    display: grid;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t1);
  }
  .said {
    margin: 0;
  }
  .muted {
    color: var(--muted);
  }
  .bad {
    color: var(--bad-ink);
  }
  .scroll {
    display: grid;
    gap: var(--s2);
    overflow-x: auto;
  }
  .row {
    display: grid;
    grid-template-columns: 1.6rem minmax(9rem, 12rem) 3rem 8.5rem minmax(14rem, 1fr);
    gap: var(--s2);
    align-items: center;
    min-width: 36rem;
  }
  .head {
    color: var(--muted);
    padding: 0 var(--s2);
  }
  .lane {
    padding: var(--s2);
    text-align: left;
    position: relative;
    background: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    min-height: 4.2rem;
  }
  .lane.nobody {
    border: 2px dashed var(--accent);
  }
  .lane[aria-pressed='true'] {
    border-width: 2px;
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 7%, transparent);
    color: inherit;
  }
  .order {
    display: grid;
    place-items: center;
    width: 1.6rem;
    height: 1.6rem;
    border-radius: 999px;
    border: 1px solid var(--mute);
    background: var(--layer);
    font-weight: 600;
  }
  .who {
    display: grid;
    min-width: 0;
  }
  .who b {
    font-size: var(--t2);
  }
  .mail {
    display: flex;
    gap: var(--s1);
    align-items: center;
    overflow-wrap: anywhere;
    min-width: 0;
  }
  .n {
    text-align: right;
    font-size: var(--t2);
  }
  .head .n {
    white-space: nowrap;
    font-size: var(--t1);
  }
  .spots {
    display: flex;
    gap: var(--s2);
    min-width: 0;
  }
  .env {
    display: flex;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
  /* A name of environment longer than its clusters says itself smaller rather than cut. */
  .head .env {
    display: block;
    overflow: visible;
  }
  .head .env:last-child {
    direction: rtl;
    text-align: left;
  }
  .lanes {
    position: relative;
    display: grid;
    gap: var(--s2);
  }
  .bands {
    position: absolute;
    inset: 0;
    padding: 0 var(--s2);
    border: 1px solid transparent;
    align-items: stretch;
    pointer-events: none;
  }
  .bands .spots {
    grid-column: 5;
  }
  .bands .env {
    background: var(--layer);
    border-radius: var(--r1);
  }
  .nomail {
    flex: none;
    fill: none;
    stroke: var(--mute);
    stroke-width: 1.2;
    stroke-dasharray: 2 2;
  }
  .spot {
    flex: 1;
    display: grid;
    place-items: center;
    min-width: 0;
    min-height: 1.6rem;
  }
  .disc {
    display: inline-block;
    width: calc(var(--r) * 2px);
    height: calc(var(--r) * 2px);
    max-width: 100%;
    border-radius: 999px;
    border: 1px solid var(--accent);
    background: color-mix(in srgb, var(--accent) 35%, var(--surface));
  }
  .disc.hollow {
    border-style: dashed;
    border-color: var(--mute);
    background: var(--surface);
  }
  .disc.unread {
    border-color: var(--mute);
    background: repeating-linear-gradient(45deg, var(--mute) 0 1px, var(--surface) 1px 4px);
  }
  .nil {
    width: var(--s1);
    height: var(--s1);
    border-radius: 999px;
    background: var(--border-strong);
  }
  .wait {
    grid-column: 3 / -1;
  }
  .spread {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s2);
    margin: var(--s2) 0;
  }
  .spread dt {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .spread dd {
    margin: 0;
  }
  .ways {
    display: grid;
    gap: var(--s1);
  }
  p {
    margin: 0;
  }
</style>
