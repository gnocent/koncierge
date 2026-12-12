<script lang="ts">
  // The sheet of a principal, in the column of the right of Security: what the principal may do, or the search that asks which one.
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';
  import Info from '../Info.svelte';
  import ViewSwitch from '../frame/ViewSwitch.svelte';
  import PrincipalPiles from './PrincipalPiles.svelte';
  import Rights from '../Rights.svelte';
  import SecurityState from '../SecurityState.svelte';
  import TeamBadge from '../TeamBadge.svelte';
  import type { PatternAccess, SecurityAccess } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { principalPiles } from '../../lib/principalPiles';
  import { aclText } from '../../lib/security';

  let {
    principal,
    access,
    base,
    teamHref,
    topicOrGroup,
    onchoose,
  }: {
    principal: string;
    access: SecurityAccess | null;
    base: string;
    teamHref: (team: string) => string;
    topicOrGroup: (a: { resource_type: string; pattern: string; name: string }) => string | null;
    onchoose: (e: SubmitEvent) => void;
  } = $props();

  // The shortcuts: the filter stays on the screen (« In this screen »), the others leave it (« Open »).
  const who = $derived(access?.principal?.principal ?? '');
  const ici = $derived<Entree[]>(access?.principal ? [{ key: 'filter', picto: 'filter', label: t('security.principal.filter'), href: href(`${base}/security`, { as: 'table', principal: who }), testid: 'principal-sheet-filter' }] : []);
  const ouvrir = $derived<Entree[]>(
    access?.principal
      ? [
          ...(access?.principal?.team ? [{ key: 'team', picto: 'team' as const, label: t('security.principal.team'), href: href(`${base}/org`, { tab: 'teams' }), testid: 'principal-sheet-team' }] : []),
          { key: 'topics', picto: 'cylinder', label: t('security.resource.topics'), href: href(`${base}/org`, { tab: 'topics' }), testid: 'principal-sheet-topics' },
          { key: 'groups', picto: 'people', label: t('security.resource.groups'), href: href(`${base}/org`, { tab: 'groups' }), testid: 'principal-sheet-groups' },
          { key: 'notes', picto: 'note', label: t('org.notes'), href: href(`${base}/org`, { tab: 'notes', q: who }), testid: 'principal-sheet-notes' },
          { key: 'journal', picto: 'journal', label: t('security.sheet.journal'), href: `${base}/journal`, testid: 'principal-sheet-journal' },
        ]
      : [],
  );

  // Its two views, the table last; the piles are the one of office.
  let view = $state('piles');
  const views = $derived([
    { id: 'piles', titre: t('security.principal.view.piles'), picto: 'copies' as const, testid: 'security-principal-view-piles' },
    { id: 'table', titre: t('security.principal.view.table'), picto: 'configuration' as const, testid: 'security-principal-view-table' },
  ]);

  // What it may do, counted: the ACLs that name it (each once), the denials among them, the split of its patterns by type.
  const can = $derived.by(() => {
    const report = access?.principal;
    if (!report) return null;
    const acls = new Map<string, boolean>();
    for (const p of report.patterns) for (const r of p.rights) for (const a of r.acls) acls.set(aclText(a), a.permission === 'deny');
    return { acls: acls.size, denies: [...acls.values()].filter(Boolean).length, byType: principalPiles(report.patterns).byType };
  });

  const coversWords = (p: PatternAccess) => (p.resource_type === 'group' ? tn('security.covers.group', p.covers?.count ?? 0) : tn('security.covers.topic', p.covers?.count ?? 0));
</script>

{#snippet touchLine(a: SecurityAccess)}
  {#if a.touches || a.touches_absent}
    <div class="touch" data-testid="principal-touches" data-absent={a.touches_absent ?? ''}>
      <span class="small"><b>{t('security.touch.title')}</b> <span class="muted">{t('security.touch.period')}</span><Info text={t('security.touch.help')} /></span>
      {#if a.touches}
        {#each [{ id: 'topics', v: a.touches.topics, words: 'security.touch.topics', none: 'security.touch.noTopics' }, { id: 'groups', v: a.touches.groups, words: 'security.touch.groups', none: 'security.touch.noGroups' }] as g (g.id)}
          {@const words = g.v.covered ? t(g.words as 'security.touch.topics', { used: num(g.v.used), covered: num(g.v.covered) }) : t(g.none as 'security.touch.noTopics')}
          <div class="meter" role="meter" aria-valuemin="0" aria-valuemax={g.v.covered} aria-valuenow={g.v.used} aria-label={words} data-testid="principal-touch-{g.id}" data-used={g.v.used} data-covered={g.v.covered}>
            <i style:width="{g.v.covered ? Math.round((g.v.used / g.v.covered) * 100) : 0}%"></i>
          </div>
          <span class="muted small" data-testid="principal-touch-{g.id}-words">{words}</span>
        {/each}
      {:else if a.touches_absent}
        <span class="muted small" data-testid="principal-touches-absent">{t(`security.touch.${a.touches_absent}` as 'security.touch.no_collection')}</span>
      {/if}
    </div>
  {/if}
{/snippet}

  <form class="who" onsubmit={onchoose}>
    {#key principal}
      <input name="who" class="mono" type="search" placeholder={t('security.principal.search')} aria-label={t('security.principal.search')} value={principal} data-testid="security-principal-input" />
    {/key}
    <button type="submit" data-testid="security-principal-show">{t('security.principal.show')}</button>
  </form>
  {#if !principal}
    <p class="muted" data-testid="security-principal-hint">{t('security.principal.hint')}</p>
  {:else if access}
    <SecurityState state={access.state} message={access.message} />
    {#if !access.principal}{@render touchLine(access)}{/if}
    {#if access.principal}
      {@const report = access.principal}
      <h2 class="mono who-name" data-testid="security-principal-name">{report.principal}</h2>
      <h3>{t('security.principal.who')}</h3>
      {#if report.team}<p><TeamBadge team={report.team} href={teamHref(report.team)} testid="principal-team" /></p>{/if}
      <p class="muted small">{t('security.principal.help')}</p>
      {#if report.super_user === true}
        <p class="super" data-testid="security-principal-super">{t('security.principal.superYes')}</p>
      {:else if report.super_user === false}
        <p class="muted small" data-testid="security-principal-notsuper">{t('security.principal.superNo')}</p>
      {:else}
        <p class="muted small" data-testid="security-principal-super-unknown">{t('security.settings.superUnknown')}</p>
      {/if}
      {#if can}
        <h3>{t('security.principal.can')}</h3>
        <p class="small" data-testid="principal-sheet-facts" data-acls={can.acls} data-denies={can.denies}>{tn('security.resource.acls', can.acls)}{#if can.denies} · <span class="denied-n">{t('security.flow.denies', { n: num(can.denies) })}</span>{/if}</p>
        {#if can.byType.length}
          <span class="split" data-testid="principal-sheet-types" role="img" aria-label={can.byType.map((s) => `${s.type} ${s.piles}`).join(', ')}>
            {#each can.byType as s (s.type)}<i style:flex={s.piles} class:cut={s.denied > 0} data-type={s.type} title="{s.type} {s.piles}"></i>{/each}
          </span>
          <p class="muted small">{can.byType.map((s) => `${s.type} ${s.piles}`).join(' · ')}</p>
        {/if}
        {@render touchLine(access)}
        <div class="go"><ObjectMenu {ici} {ouvrir} cle={`p:${report.principal}`} titre={`${report.principal} · ${t('security.menu.principal')}`} testid="principal-sheet-menu" /></div>
      {/if}
      <p class="views"><ViewSwitch items={views} valeur={view} onchange={(id) => (view = id)} /></p>
      {#if view === 'piles'}
        <PrincipalPiles patterns={report.patterns} {topicOrGroup} />
      {:else}
      <table class="data dense" data-testid="security-principal">
        <thead>
          <tr>
            <th>{t('security.col.type')}</th>
            <th>{t('security.col.name')}</th>
            <th>{t('security.col.operation')}</th>
            <th>{t('security.principal.covers')}</th>
          </tr>
        </thead>
        <tbody>
          {#each report.patterns as p, i (i)}
            {@const page = topicOrGroup(p)}
            <tr data-testid="pattern-row" data-resource={p.resource_type} data-pattern={p.pattern} data-name={p.name}>
              <td class="mono">{p.resource_type}</td>
              <td class="name">
                {#if page}<a href={page} data-testid="pattern-resource">{p.name}</a>{:else}<span class="mono">{p.name}</span>{/if}
                {#if p.pattern === 'prefixed'}<span class="badge">{t('security.prefixed')}</span>{/if}
              </td>
              <td>
                <Rights rights={p.rights} />
                {#if p.denied_by?.length}
                  <span class="muted small denied" data-testid="pattern-denied" data-count={p.denied_total ?? p.denied_by.length}>
                    {t('security.principal.deniedBy', { acls: p.denied_by.map(aclText).join(' | ') })}
                    {#if (p.denied_total ?? 0) > p.denied_by.length}{t('security.covers.more', { n: num((p.denied_total ?? 0) - p.denied_by.length) })}{/if}
                  </span>
                {/if}
              </td>
              <td>
                {#if p.covers}
                  <span data-testid="pattern-covers" data-count={p.covers.count}>{p.covers.count ? coversWords(p) : t('security.principal.coversNone')}</span>
                  {#if p.covers.count > 0 && !(p.pattern === 'literal' && p.name !== '*')}
                    <span class="muted small sample">
                      {#each p.covers.sample as s (s)}
                        <a href={`${base}/${p.resource_type === 'group' ? 'g' : 't'}/${enc(s)}`}>{s}</a>
                      {/each}
                      {#if p.covers.count > p.covers.sample.length}{t('security.covers.more', { n: num(p.covers.count - p.covers.sample.length) })}{/if}
                    </span>
                  {/if}
                {/if}
              </td>
            </tr>
          {:else}
            <tr><td colspan="4" class="muted none" data-testid="security-none">{t('security.principal.none')}</td></tr>
          {/each}
        </tbody>
      </table>
      {/if}
      {#if access.truncated}<p class="muted small">{t('security.truncated', { n: report.patterns.length, total: access.total })}</p>{/if}
    {/if}
  {/if}

<style>
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
  }
  .denied-n {
    color: var(--bad-ink);
  }
  .split {
    display: flex;
    gap: var(--s1);
    height: 8px;
  }
  .split i {
    display: block;
    min-width: 4px;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .split i.cut {
    background: var(--bad);
  }
  .touch {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-top: var(--s2);
  }
  .meter {
    height: var(--s2);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .meter i {
    display: block;
    height: 100%;
    background: var(--series-1);
  }
  .go {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    margin-top: var(--s2);
  }
  .views {
    margin: var(--s2) 0;
  }
  .small {
    font-size: var(--t1);
  }
  .dense :global(th),
  .dense :global(td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .dense :global(td.name) {
    white-space: normal;
    word-break: break-all;
  }
  .none {
    padding: var(--s2);
  }
  .who {
    display: flex;
    gap: var(--s2);
    margin: var(--s2) 0;
  }
  .who input {
    min-width: 0;
    flex: 1;
  }
  .who-name {
    overflow-wrap: anywhere;
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t3);
  }
  .super {
    font-weight: 600;
    color: var(--warn-ink);
  }
  .sample {
    margin-left: var(--s2);
  }
  .sample a {
    margin-right: var(--s2);
  }
  .denied {
    display: block;
    margin-top: var(--s1);
    overflow-wrap: anywhere;
  }
</style>
