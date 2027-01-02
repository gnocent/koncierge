<script lang="ts">
  // The ACLs of a cluster: what they come to in a line, then who may write and read what. It names what the server says.
  import type { Snippet } from 'svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur, type Verdict as Said } from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import SecurityState from '../../../components/SecurityState.svelte';
  import type { PrincipalReport, SecurityRights, SecurityTeams } from '../../../lib/api/security';
  import { dateTime, num, dayDate } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import { accountName, CROWD_ROWS, resourcesMinHeight } from './model';
  import Accounts from './Accounts.svelte';
  import Crowd from './Crowd.svelte';
  import Resources from './Resources.svelte';
  import Teams from './Teams.svelte';
  import { teamsMinHeight, teamsUsable } from './teams';
  import { aclFigures, type Figure, type Verdict } from './verdict';
  import { aclSentence } from './say';

  let { rights, verdict, base, report, table, onview, oncreate, onwho, find, drawn, filtered = false, onclear, byTeam = false, teamCount = 0, teams = null }: { rights: SecurityRights; verdict: Verdict; base: string; report: PrincipalReport | null; table?: Snippet; onview: (id: string) => void; oncreate?: () => void; onwho: () => void; find?: Snippet; drawn?: SecurityRights; filtered?: boolean; onclear?: () => void; /** The axis by team: the teams read for it (null until they are), and how many the cluster declares. */ byTeam?: boolean; teamCount?: number; teams?: SecurityTeams | null } = $props();

  // The drawing shows what passes the filters; the verdict and its figures are about every ACL.
  const shown = $derived(drawn ?? rights);

  const rows = $derived(shown.rows ?? []);
  const crowd = $derived(rows.length + (shown.rows_more?.rows ?? 0) > CROWD_ROWS);
  const who = (p: string) => (p === 'User:*' ? t('securityAcl.everyone') : accountName(p));
  const names = (list: string[] | undefined) => (list ?? []).map(who).join(', ');

  /** Long names: the first one, then how many more of the sample. */
  const brief = (list: string[]) => (list.join(', ').length <= 48 || list.length < 2 ? list.join(', ') : `${list[0]} ${t('securityAcl.plus', { n: list.length - 1 })}`);
  const cause = $derived(verdict.declared ? t(verdict.onlySupers ? 'securityAcl.sub.supersDeclared' : 'securityAcl.sub.declared', { date: dayDate(verdict.declared) }) : '');
  const sub = $derived.by(() => {
    if (verdict.code.startsWith('writes_') || verdict.code === 'reads_all') return t('securityAcl.sub.star');
    if (verdict.code.startsWith('everyone_')) return brief(rights.summary?.everyone.sample ?? []);
    if (verdict.code.startsWith('uncovered_')) return [brief(rights.beyond?.uncovered?.sample ?? []), cause].filter(Boolean).join(' · ');
    if (verdict.code === 'calm') return [t('securityAcl.sub.calm'), cause].filter(Boolean).join(' · ');
    return verdict.code === 'unread' ? t('securityAcl.sub.at', { date: dateTime(rights.at, true) }) : cause;
  });
  // The drawing narrowed, the figures are still those of the cluster: they say so.
  const said = $derived<Said>({ niveau: verdict.level, nom: aclSentence(verdict), ...(filtered ? { texte: t('again.cluster'), bulle: sub || undefined } : { texte: sub }) });

  const toSettings = $derived(href(`${base}/security`, { ...Object.fromEntries(router.query), open: 'settings' }));
  function figure(f: Figure, narrow: boolean): Indicateur {
    if (f.id === 'accounts') return { id: f.id, valeur: tn('securityAcl.fig.accounts', f.n ?? 0, { n: num(f.n ?? 0) }), libelle: tn('securityAcl.fig.acls', f.acls ?? 0, { n: num(f.acls ?? 0) }), href: href(`${base}/security`, { tab: 'users' }), testid: 'security-ind-accounts' };
    if (f.id === 'uncovered') return { id: f.id, valeur: tn('securityAcl.topics', f.n ?? 0, { n: num(f.n ?? 0) }), libelle: t('securityAcl.fig.uncovered'), niveau: 'warn', bulle: (f.names ?? []).join(', '), testid: 'security-ind-uncovered' };
    if (f.id === 'supers') {
      const list = names(f.names);
      return {
        id: f.id,
        valeur: f.n === undefined ? t('securityAcl.fig.supersUnknown') : tn('securityAcl.fig.supers', f.n, { n: num(f.n) }),
        libelle: f.declared
          ? narrow || !list ? t('securityAcl.fig.supersDeclared', { date: dayDate(f.declared) }) : t('securityAcl.fig.supersNamesDeclared', { names: list, date: dayDate(f.declared) })
          : narrow || !list ? t('securityAcl.fig.supersShort') : t('securityAcl.fig.supersNames', { names: list }),
        bulle: list || undefined,
        href: toSettings,
        testid: f.n === undefined ? 'security-supers-unknown' : 'security-supers',
      };
    }
    if (f.id === 'denies')
      return {
        id: f.id,
        valeur: f.n ? tn('securityAcl.fig.denies', f.n, { n: num(f.n) }) : t('securityAcl.fig.noDeny'),
        libelle: (!narrow && names(f.names)) || t('securityAcl.fig.byAcl'),
        bulle: names(f.names) || undefined,
        href: f.n ? href(`${base}/security`, { as: 'table', permission: 'deny' }) : undefined,
        testid: 'security-ind-acls',
      };
    const by = f.fallback ?? 'unknown';
    return { id: f.id, valeur: t(`securityAcl.fig.${by}` as Key), libelle: f.declared ? t('securityAcl.fig.fallbackDeclared', { date: dayDate(f.declared) }) : t(`securityAcl.fig.${by}Label` as Key), bulle: f.declared ? t(`securityAcl.fig.${by}Label` as Key) : undefined, niveau: f.level, href: toSettings, testid: 'security-authorizer' };
  }

  let width = $state(0);
  const items = $derived.by(() => {
    const of = (narrow: boolean) => aclFigures(rights, crowd).map((f) => figure(f, narrow));
    const long = of(false);
    return lineFits(said, long, width) ? long : of(true);
  });

  // Topics that no ACL covers, where the default of the brokers opens them to all: they are in no ribbon, and are not nobody's.
  const opened = $derived(rights.summary?.fallback === 'allow' ? (rights.beyond?.uncovered?.count ?? 0) : 0);
  const byAccount = $derived(router.query.get('by') === 'account');
  const resources = $derived(rows.length + (shown.rows_more?.rows ?? 0));
  const axes = $derived([
    { value: 'resource', text: t('securityAcl.axis.resource'), tag: shown.rows ? tn('securityAcl.axis.rows', resources, { n: num(resources) }) : undefined },
    { value: 'account', text: t('securityAcl.axis.account'), tag: rights.summary ? num(rights.summary.accounts) : undefined },
    ...(teamCount ? [{ value: 'team', text: t('securityAcl.axis.team'), tag: num(teamCount) }] : []),
  ]);

  // A reading that is late still shows the one before it, under its grey verdict.
  const read = $derived((rights.state === 'ok' || rights.state === 'pending') && rights.summary !== undefined);
  const denies = $derived(rows.some((r) => [...r.writers, ...r.readers].some((p) => p.effect !== 'allow')));
  const everyone = $derived(rows.some((r) => r.everyone?.read || r.everyone?.write));
  const legend = $derived(
    read && byTeam && !table && teamsUsable(teams) && teams?.links?.length
      ? [
          { signe: home, texte: t('securityAcl.team.sign.home') },
          { signe: write, texte: t('securityAcl.sign.write') },
          { signe: reads, texte: t('securityAcl.sign.read') },
          { signe: all, texte: t('securityAcl.team.sign.none') },
        ]
      : read && !byAccount && !byTeam && rows.length
      ? [
          { signe: write, texte: t('securityAcl.sign.write') },
          { signe: reads, texte: t('securityAcl.sign.read') },
          ...(everyone ? [{ signe: all, texte: t('securityAcl.sign.everyone') }] : []),
          ...(denies ? [{ signe: deny, texte: t('securityAcl.sign.deny') }] : []),
          ...(crowd ? [{ signe: square, texte: t('securityAcl.sign.square') }] : []),
        ]
      : undefined,
  );
</script>

{#snippet write()}<Sign kind="chip" tint="produced" />{/snippet}
{#snippet reads()}<Sign kind="chip" tint="read" />{/snippet}
{#snippet all()}<Sign kind="chip" tint="warn" />{/snippet}
{#snippet home()}<Sign kind="chip" tint="plain" />{/snippet}
{#snippet square()}<Sign kind="chip" tint="rackn" />{/snippet}
{#snippet deny()}<Sign kind="stripe-bad" />{/snippet}

<div class="figures" bind:clientWidth={width}><Indicators testid="security-settings" verdict={said} {items} /></div>
<ChoiceLine
  name="security-by"
  question="ACL"
  {axes}
  axe={byTeam ? 'team' : byAccount || table ? 'account' : 'resource'}
  onaxe={(v) => router.set({ by: v === 'resource' ? null : v, open: null, ...(v === 'resource' ? { as: null } : {}) }, false)}
  vues={[
    { forme: 'drawing', id: 'draw', testid: 'security-view-flow' },
    { forme: 'table', id: 'table', testid: 'security-view-table' },
  ]}
  vue={table ? 'table' : 'draw'}
  onvue={onview}
/>
{#if table}
  {@render table()}
{:else if read}
  <Card testid="security-acl-card" plein legende={legend}>
    {#snippet outils()}
      <button type="button" class="who" onclick={onwho} data-testid="security-who">{t('securityAcl.who')}</button>
      {@render find?.()}
    {/snippet}
    <DrawDefs />
    {#if rights.summary!.acls === 0}
      <Empty testid="security-flow-empty" picto="lock" phrase={said.nom} action={oncreate && { texte: t('acl.new'), testid: 'security-acl-empty-new', onclick: oncreate }} />
    {:else if byTeam}
      {#if !teams}
        <Empty testid="security-teams-loading" picto="team" phrase={t('securityAcl.team.loading')} />
      {:else if !teamsUsable(teams)}
        <SecurityState state={teams.state} message={teams.message} />
      {:else if !teams.topology}
        <Empty testid="security-teams-unread" picto="queue" phrase={t('securityAcl.team.unread')} />
      {:else if !teams.links?.length}
        <Empty testid="security-none" picto="lock" phrase={filtered ? t('security.acls.none') : said.nom} action={filtered ? onclear && { texte: t('securityAcl.find.clear'), testid: 'security-find-clear', onclick: onclear } : undefined} />
      {:else}
        <div class="stack">
        <DrawBox label={t('securityAcl.team.label')} minH={teamsMinHeight(teams)}>
          {#snippet children(w, h)}
            <Teams {teams} {w} {h} />
          {/snippet}
        </DrawBox>
        {#if teams.all_topics !== true}<p class="hidden muted" data-testid="security-teams-hidden">{t(teams.all_topics === false ? 'securityAcl.team.hidden' : 'securityAcl.team.seen')}</p>{/if}
        {#if opened > 0}<p class="hidden muted" data-testid="security-teams-open">{tn('securityAcl.team.open', opened, { n: num(opened) })}</p>{/if}
        </div>
      {/if}
    {:else if filtered && (byAccount ? !(shown.accounts ?? []).some((a) => a.acls_kept > 0) : !rows.length)}
      <Empty testid="security-none" picto="lock" phrase={t('security.acls.none')} action={onclear && { texte: t('securityAcl.find.clear'), testid: 'security-find-clear', onclick: onclear }} />
    {:else if byAccount}
      <Accounts rights={shown} {report} {filtered} ontable={() => onview('table')} />
    {:else}
      <DrawBox label={t('securityAcl.label')} minH={crowd ? Math.max(420, rows.length * 18 + 60) : resourcesMinHeight(rows)}>
        {#snippet children(w, h)}
          {#if crowd}
            <Crowd rights={shown} {w} {h} />
          {:else}
            <Resources rights={shown} {w} {h} />
          {/if}
        {/snippet}
      </DrawBox>
    {/if}
  </Card>
{/if}

<style>
  .who {
    margin-left: auto;
    font-size: var(--t1);
  }
  /* The drawing takes what the lines under it leave: they stay in the card. */
  .stack {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
  .hidden {
    flex: none;
    margin: 0 var(--s3) var(--s2);
    font-size: var(--t1);
  }
  .figures {
    flex: none;
    min-width: 0;
  }
</style>
