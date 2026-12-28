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
  import type { PrincipalReport, SecurityRights } from '../../../lib/api/security';
  import { dateTime, num } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { lineFits } from '../../../lib/topFit';
  import { accountName, CROWD_ROWS, resourcesMinHeight } from './model';
  import Accounts from './Accounts.svelte';
  import Crowd from './Crowd.svelte';
  import Resources from './Resources.svelte';
  import { aclFigures, type Figure, type Verdict } from './verdict';
  import { aclSentence } from './say';

  let { rights, verdict, base, report, table, onview, oncreate, onwho, find, drawn, filtered = false, onclear }: { rights: SecurityRights; verdict: Verdict; base: string; report: PrincipalReport | null; table?: Snippet; onview: (id: string) => void; oncreate?: () => void; onwho: () => void; find?: Snippet; drawn?: SecurityRights; filtered?: boolean; onclear?: () => void } = $props();

  // The drawing shows what passes the filters; the verdict and its figures are about every ACL.
  const shown = $derived(drawn ?? rights);

  const rows = $derived(shown.rows ?? []);
  const crowd = $derived(rows.length + (shown.rows_more?.rows ?? 0) > CROWD_ROWS);
  const who = (p: string) => (p === 'User:*' ? t('securityAcl.everyone') : accountName(p));
  const names = (list: string[] | undefined) => (list ?? []).map(who).join(', ');

  /** Long names: the first one, then how many more of the sample. */
  const brief = (list: string[]) => (list.join(', ').length <= 48 || list.length < 2 ? list.join(', ') : `${list[0]} ${t('securityAcl.plus', { n: list.length - 1 })}`);
  const sub = $derived.by(() => {
    if (verdict.code.startsWith('writes_') || verdict.code === 'reads_all') return t('securityAcl.sub.star');
    if (verdict.code.startsWith('everyone_')) return brief(rights.summary?.everyone.sample ?? []);
    if (verdict.code.startsWith('uncovered_')) return brief(rights.beyond?.uncovered?.sample ?? []);
    if (verdict.code === 'calm') return t('securityAcl.sub.calm');
    return verdict.code === 'unread' ? t('securityAcl.sub.at', { date: dateTime(rights.at, true) }) : '';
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
        libelle: narrow || !list ? t('securityAcl.fig.supersShort') : t('securityAcl.fig.supersNames', { names: list }),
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
    return { id: f.id, valeur: t(`securityAcl.fig.${by}` as Key), libelle: t(`securityAcl.fig.${by}Label` as Key), niveau: f.level, href: toSettings, testid: 'security-authorizer' };
  }

  let width = $state(0);
  const items = $derived.by(() => {
    const of = (narrow: boolean) => aclFigures(rights, crowd).map((f) => figure(f, narrow));
    const long = of(false);
    return lineFits(said, long, width) ? long : of(true);
  });

  const byAccount = $derived(router.query.get('by') === 'account');
  const resources = $derived(rows.length + (shown.rows_more?.rows ?? 0));
  const axes = $derived([
    { value: 'resource', text: t('securityAcl.axis.resource'), tag: shown.rows ? tn('securityAcl.axis.rows', resources, { n: num(resources) }) : undefined },
    { value: 'account', text: t('securityAcl.axis.account'), tag: rights.summary ? num(rights.summary.accounts) : undefined },
  ]);

  // A reading that is late still shows the one before it, under its grey verdict.
  const read = $derived((rights.state === 'ok' || rights.state === 'pending') && rights.summary !== undefined);
  const denies = $derived(rows.some((r) => [...r.writers, ...r.readers].some((p) => p.effect !== 'allow')));
  const everyone = $derived(rows.some((r) => r.everyone?.read || r.everyone?.write));
  const legend = $derived(
    read && !byAccount && rows.length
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
{#snippet square()}<Sign kind="chip" tint="rackn" />{/snippet}
{#snippet deny()}<Sign kind="stripe-bad" />{/snippet}

<div class="figures" bind:clientWidth={width}><Indicators testid="security-settings" verdict={said} {items} /></div>
<ChoiceLine
  name="security-by"
  question="ACL"
  {axes}
  axe={byAccount || table ? 'account' : 'resource'}
  onaxe={(v) => router.set({ by: v === 'account' ? 'account' : null, open: null, ...(v === 'account' ? {} : { as: null }) }, false)}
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
  .figures {
    flex: none;
    min-width: 0;
  }
</style>
