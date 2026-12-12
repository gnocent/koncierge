<script lang="ts">
  // The security of a cluster as Kafka says it now, read, never written: the ACLs,
  // the SCRAM accounts (name, mechanism, iterations: never a secret), the quotas,
  // and what a principal may do. It has no history and the band of dates does not
  // apply: the page says when it was read. A part that cannot be read says why
  // (no authorizer, a right missing) instead of showing an empty list. Filters,
  // search and page are in the address.
  import { untrack } from 'svelte';
  import AclForm from '../components/AclForm.svelte';
  import ActionPanel from '../components/ActionPanel.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import FilterChips from '../components/FilterChips.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Icon from '../components/Icon.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import ToolsSlot from '../components/frame/ToolsSlot.svelte';
  import type { Snippet } from 'svelte';
  import QuotaForm from '../components/QuotaForm.svelte';
  import AccountCards from '../components/organisation/AccountCards.svelte';
  import PrincipalSheet from '../components/organisation/PrincipalSheet.svelte';
  import SecuritySettingsSheet from '../components/organisation/SecuritySettingsSheet.svelte';
  import RibbonSheet from '../components/organisation/RibbonSheet.svelte';
  import ResourceSheet from '../components/organisation/ResourceSheet.svelte';
  import QuotaSheet from '../components/organisation/QuotaSheet.svelte';
  import Sankey3 from '../components/organisation/Sankey3.svelte';
  import ScramForm from '../components/ScramForm.svelte';
  import SecurityState from '../components/SecurityState.svelte';
  import TeamBadge from '../components/TeamBadge.svelte';
  import { api, type ACL, type ActionBody, type ActionResult, type Quota, type SCRAMUser, type SecurityAccess, type SecurityFlow, type SecurityOverview, type SecurityPage } from '../lib/api';
  import type { Etat } from '../lib/frame.svelte';
  import { copyText } from '../lib/clipboard';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { dateTime, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { keep } from '../lib/links';
  import { accountCards, gauge as iterGauge, type AccountSort } from '../lib/accountCards';
  import { aclKey, appliedQuotaWords, limitFit, quotaScopeWords, TYPES } from '../lib/security';
  import { tip } from '../lib/tip';
  import { flowDraw } from '../lib/securityFlow';
  import { quotaGauges, quotaId } from '../lib/quotaGauges';
  import { quotaDefaults, securityFigures } from '../lib/securityFigures';

  let {
    cluster,
    base,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const LIMIT = 100;
  const TABS = ['acls', 'users', 'quotas'] as const;
  type Tab = (typeof TABS)[number];
  const OPERATIONS = ['All', 'Read', 'Write', 'Create', 'Delete', 'Alter', 'Describe', 'DescribeConfigs', 'AlterConfigs', 'ClusterAction', 'IdempotentWrite'] as const;
  const ENTITIES = ['user', 'client-id', 'ip'] as const;

  const tab = $derived<Tab>(TABS.find((x) => x === router.query.get('tab')) ?? 'acls');
  // The view of the part: `as=table` is the table, `as=draw` the drawing; with none, the view of office.
  const OFFICE: 'table' | 'draw' = 'draw';
  const as = $derived(router.query.get('as'));
  const mode = $derived<'table' | 'draw'>(as === 'table' || as === 'draw' ? as : OFFICE);
  const offset = $derived(Math.max(0, router.num('offset') ?? 0));
  // The filters of each part, from the address.
  const type = $derived(router.query.get('type') ?? '');
  const permission = $derived(router.query.get('permission') ?? '');
  const operation = $derived(router.query.get('operation') ?? '');
  const principal = $derived(router.query.get('principal') ?? '');
  // The sheet of a principal, in the column of the right: `open=p:<principal>` shows what that principal may do, `open=who` the search that asks which one.
  // The address of v33 (`tab=principal`) is redirected by the table of the tree.
  const open = $derived(router.query.get('open'));
  // `p:others` is the node that folds the principals the flow does not name: its sheet is the ribbon sheet's.
  const othersOpen = $derived(open === 'p:others');
  const who = $derived(open?.startsWith('p:') && !othersOpen ? open.slice(2) : '');
  const whoOpen = $derived(open === 'who' || who !== '');
  // The settings of the authorizer, in the same column.
  const settingsOpen = $derived(open === 'settings');
  // The sheet of a quota: `open=q:<entity>`, read from the whole of the quotas (the one the band counts the defaults from).
  const quotaOpen = $derived(open?.startsWith('q:') ? open.slice(2) : null);
  // The sheet of a resource of the flow: `open=r:<type>:<pattern>:<name>`, or `r:<type>:named` for the exact names the flow folds.
  const resourceOpen = $derived(open?.startsWith('r:') ? open.slice(2) : null);
  const resourceParts = $derived.by(() => {
    if (resourceOpen === null) return null;
    const i = resourceOpen.indexOf(':');
    const rest = resourceOpen.slice(i + 1);
    if (rest === 'named') return { type: resourceOpen.slice(0, i), name: '' };
    return { type: resourceOpen.slice(0, i), name: rest.slice(rest.indexOf(':') + 1) };
  });
  const resourceKey = $derived(resourceParts && resourceParts.name !== '' ? `${resourceParts.type}:${resourceParts.name}` : '');
  // The sheet of a ribbon: `open=l:<from>|<to>`; the ACLs that go through it are read with the filters of its two ends.
  const ribbonOpen = $derived(open?.startsWith('l:') ? open.slice(2) : null);
  const ribbonQuery = $derived.by(() => {
    if (ribbonOpen === null) return null;
    const i = ribbonOpen.indexOf('|');
    const from = ribbonOpen.slice(0, i);
    const to = ribbonOpen.slice(i + 1);
    const q: { principal?: string; operation?: string; type?: string; name?: string } = {};
    for (const id of [from, to]) {
      if (id.startsWith('p:') && id !== 'p:others') q.principal = id.slice(2);
      else if (id.startsWith('o:')) q.operation = id.slice(2);
      else if (id.startsWith('r:')) {
        const rest = id.slice(2);
        const j = rest.indexOf(':');
        q.type = rest.slice(0, j);
        const tail = rest.slice(j + 1);
        if (tail !== 'named') q.name = tail.slice(tail.indexOf(':') + 1);
      }
    }
    return q;
  });
  const ribbonKey = $derived(ribbonQuery ? JSON.stringify(ribbonQuery) : '');
  const sheetOpen = $derived(whoOpen || settingsOpen || quotaOpen !== null || resourceOpen !== null || ribbonOpen !== null || othersOpen);
  const name = $derived(router.query.get('name') ?? '');
  const covers = $derived(router.query.get('match') === 'resource');
  const q = $derived(router.query.get('q') ?? '');
  const entity = $derived(router.query.get('entity') ?? '');
  // The team that owns the principal (- for none), the mechanism of an account, and the accounts that no ACL names.
  const team = $derived(router.query.get('team') ?? '');
  const mechanism = $derived(router.query.get('mechanism') ?? '');
  const noAcl = $derived(router.query.get('no_acl') === '1');
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);

  const poll = new Poll();
  let overview = $state.raw<SecurityOverview | null>(null);
  let acls = $state.raw<SecurityPage<ACL> | null>(null);
  let users = $state.raw<(SecurityPage<SCRAMUser> & { wildcard_acls?: number }) | null>(null);
  let quotas = $state.raw<SecurityPage<Quota> | null>(null);
  let access = $state.raw<SecurityAccess | null>(null);
  let resAccess = $state.raw<SecurityAccess | null>(null);
  let ribbonAcls = $state.raw<SecurityPage<ACL> | null>(null);
  let flow = $state.raw<SecurityFlow | null>(null);
  // The two figures of the band that no part read gives: the accounts that no ACL names, and the default quotas (null: not read).
  let withoutAcl = $state<number | null>(null);
  let defaults = $state<number | null>(null);
  let allQuotas = $state.raw<Quota[] | null>(null);
  // An operation has no sheet: picking it only draws what goes through it.
  let flowPick = $state<string | null>(null);
  const draw = $derived(flow ? flowDraw(flow, (k, p) => t(k as Key, Object.fromEntries(Object.entries(p ?? {}).map(([a, b]) => [a, typeof b === 'number' ? num(b) : b])))) : null);
  // A node of a principal or a resource opens its sheet (`open` is the identifier of the node), a ribbon its own (`open=l:<from>|<to>`); the one opened is the one drawn picked.
  const flowPicked = $derived.by(() => {
    if (open?.startsWith('l:')) return draw?.links.find((l) => `l:${l.from}|${l.to}` === open)?.id ?? null;
    if (open?.startsWith('p:') || open?.startsWith('r:')) return open;
    return flowPick;
  });
  function pickFlow(id: string | null) {
    const link = id === null ? undefined : draw?.links.find((l) => l.id === id);
    if (link) router.set({ open: `l:${link.from}|${link.to}` }, false);
    else if (id !== null && (id.startsWith('p:') || id.startsWith('r:'))) router.set({ open: id }, false);
    else {
      flowPick = id;
      if (open?.startsWith('p:') || open?.startsWith('r:') || open?.startsWith('l:')) router.set({ open: null }, false);
    }
  }
  // The cards of the accounts: the page read, in the order asked (by team, or by iterations).
  const accountSort = $derived<AccountSort>(router.query.get('sort') === 'iterations' ? 'iterations' : 'team');
  const cards = $derived(overview && users?.state === 'ok' ? accountCards(users.items, overview.settings, accountSort) : []);
  const sortChoices = $derived<Choice<string>[]>([
    { value: 'team', text: t('security.accounts.sort.team') },
    { value: 'iterations', text: t('security.accounts.sort.iterations') },
  ]);
  // The gauges of the quotas: the page read.
  const gauges = $derived(quotas?.state === 'ok' ? quotaGauges(quotas.items) : null);
  const sheetGauges = $derived(allQuotas ? quotaGauges(allQuotas) : null);
  const hasFilter = $derived(!!(type || permission || operation || principal || name || team));

  // Read again at the pace of the cache of the server (30 s): the page follows the
  // cluster without asking it more often than that.
  $effect(() => {
    const where = { cluster, tab, drawn: mode === 'draw', offset, type, permission, operation, principal, who, resource: resourceKey, ribbon: ribbonKey, name, covers, q, entity, team, mechanism, noAcl };
    untrack(() =>
      poll.start(async (signal) => {
        const c = where.cluster;
        const o = await api.security(c, signal);
        let a: SecurityPage<ACL> | null = null;
        let fl: SecurityFlow | null = null;
        let u: SecurityPage<SCRAMUser> | null = null;
        let qs: SecurityPage<Quota> | null = null;
        let w: SecurityAccess | null = null;
        let rw: SecurityAccess | null = null;
        let rb: SecurityPage<ACL> | null = null;
        if (where.tab === 'acls' && where.drawn) fl = await api.securityFlow(c, { principal: where.principal, type: where.type, name: where.name, match: where.covers ? 'resource' : undefined, operation: where.operation, permission: where.permission, team: where.team }, signal);
        if (where.tab === 'acls')
          a = await api.securityACLs(c, { principal: where.principal, type: where.type, name: where.name, match: where.covers ? 'resource' : undefined, operation: where.operation, permission: where.permission, team: where.team, limit: LIMIT, offset: where.offset }, signal);
        else if (where.tab === 'users') u = await api.securityUsers(c, { q: where.q, mechanism: where.mechanism, team: where.team, no_acl: where.noAcl && o.acls.state === 'ok' ? true : undefined, limit: LIMIT, offset: where.offset }, signal);
        else if (where.tab === 'quotas') qs = await api.securityQuotas(c, { type: where.entity, q: where.q, team: where.team, limit: LIMIT, offset: where.offset }, signal);
        if (where.ribbon) rb = await api.securityACLs(c, { ...JSON.parse(where.ribbon), limit: 100, offset: 0 }, signal);
        if (where.resource) rw = await api.securityAccess(c, { resource: where.resource }, signal);
        if (where.who) w = await api.securityAccess(c, { principal: where.who }, signal);
        // Two short reads for the band, served by the same caches as the lists.
        const [none, all] = await Promise.all([
          o.acls.state === 'ok' && o.users.state === 'ok' ? api.securityUsers(c, { no_acl: true, limit: 1, offset: 0 }, signal) : null,
          o.quotas.state === 'ok' && o.quotas.count > 0 ? api.securityQuotas(c, { limit: 10_000, offset: 0 }, signal) : null,
        ]);
        if (signal.aborted) return;
        withoutAcl = none && none.state === 'ok' ? none.total : null;
        allQuotas = all && all.state === 'ok' ? all.items : null;
        defaults = all && all.state === 'ok' ? quotaDefaults(all.items) : o.quotas.state === 'ok' && !o.quotas.count ? 0 : null;
        overview = o;
        if (a) acls = a;
        if (fl) flow = fl;
        if (u) users = u;
        if (qs) quotas = qs;
        access = w;
        resAccess = rw;
        ribbonAcls = rb;
      }, true, 30_000),
    );
    return () => poll.stop();
  });

  // --- the address -------------------------------------------------------------------------
  /** The address of a part: the table of the ACLs and of the accounts goes with the part, the quotas have one view only. */
  const tabHref = (v: Tab) => keep(`${base}/security`, { tab: v === 'acls' ? undefined : v, as: mode === 'table' && v !== 'quotas' ? 'table' : undefined });
  /** What a team owns in a part: the part, filtered on that team. */
  /** The `as` of the address for a view: none for the one of office. */
  const asOf = (m: 'table' | 'draw') => (m === OFFICE ? undefined : m);
  // The views of each part: the drawing and the table for the ACLs and for the accounts, none for the quotas.
  const viewItems = $derived(
    tab === 'quotas'
      ? []
      : [
          tab === 'users'
            ? { id: 'accounts', titre: t('security.view.accounts'), picto: 'people' as const, testid: 'security-view-accounts' }
            : { id: 'flow', titre: t('security.view.flow'), picto: 'flow' as const, testid: 'security-view-flow' },
          { id: 'table', titre: t('security.view.table'), picto: 'configuration' as const, testid: 'security-view-table' },
        ],
  );
  const viewNow = $derived(mode === 'table' ? 'table' : tab === 'users' ? 'accounts' : 'flow');
  /** The drawing or the table of the part in view: its filters stay. */
  function showView(id: string) {
    router.set({ as: asOf(id === 'table' ? 'table' : 'draw') ?? null }, false);
  }
  const teamHref = (team: string, to: Tab = 'acls') => href(`${base}/security`, { tab: to === 'acls' ? undefined : to, team });
  const principalHref = (p: string) => href(`${base}/security`, { tab: 'principal', principal: p });

  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(param: string) {
    return (e: Event) => {
      const v = (e.target as HTMLInputElement).value.trim();
      clearTimeout(timer);
      timer = setTimeout(() => router.set({ [param]: v || null, offset: null }), 220);
    };
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  function choose(e: SubmitEvent) {
    e.preventDefault();
    const v = new FormData(e.currentTarget as HTMLFormElement).get('who')?.toString().trim() ?? '';
    router.set({ open: v ? `p:${v}` : 'who' }, false);
  }

  /** A click on a row opens its sheet on the right; what is already a link, a button or a field in the row keeps its own click. */
  function pickRow(e: Event, to: string) {
    if ((e.target as HTMLElement).closest('a, button, input, label')) return;
    router.set({ open: to }, false);
  }

  // --- blocks ------------------------------------------------------------------------------
  /** Default or override: the server decides (`applies.default`), the gauges' own guess only when it did not say. */
  const isDef = (q: Quota, g?: { isDefault?: boolean }) => q.applies?.default ?? g?.isDefault ?? false;
  /** Enter or Space on a focused row opens it, as a click does. */
  function pickKey(e: KeyboardEvent, to: string) {
    if (e.target !== e.currentTarget || (e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    pickRow(e, to);
  }
  const any = (n?: number): Choice<string> => ({ value: '', key: 'all', text: t('security.any'), tag: n === undefined ? undefined : num(n) });
  const typeChoices = $derived<Choice<string>[]>([
    any(overview?.acls.count),
    ...TYPES.map((v) => ({ value: v, text: v, tag: overview?.acls.by_type[v] === undefined ? undefined : num(overview.acls.by_type[v]), off: overview ? !overview.acls.by_type[v] : false })),
  ]);
  const permissionChoices = $derived<Choice<string>[]>([any(), { value: 'allow', text: 'allow' }, { value: 'deny', text: 'deny', tag: overview ? num(overview.acls.denies) : undefined }]);
  const operationChoices = $derived<Choice<string>[]>([any(), ...OPERATIONS.map((v) => ({ value: v, text: v }))]);
  const modeChoices = $derived<Choice<string>[]>([
    { value: 'text', text: t('security.filter.contains') },
    { value: 'resource', text: t('security.filter.covers') },
  ]);
  const entityChoices = $derived<Choice<string>[]>([any(), ...ENTITIES.map((v) => ({ value: v, text: v }))]);
  const teamChoices = $derived<Choice<string>[]>([{ value: '', key: 'all', text: t('team.all') }, ...teams.map((v) => ({ value: v, text: v })), { value: '-', key: 'none', text: t('team.none') }]);
  const mechanismChoices = $derived<Choice<string>[]>([any(), ...['SCRAM-SHA-256', 'SCRAM-SHA-512'].map((v) => ({ value: v, text: v }))]);
  // The accounts that no ACL names need the ACLs to be read.
  const rightsChoices = $derived<Choice<string>[]>([any(), { value: '1', text: t('security.filter.noAcl'), off: overview?.acls.state !== 'ok', why: overview?.acls.state !== 'ok' ? t('security.filter.noAclOff') : undefined }]);
  const pick = (param: string) => (v: string) => router.set({ [param]: v || null, offset: null });
  // A team in the address that no block shows (no team is configured, or the name is not one): a chip says it and takes it off,
  // where the list would be empty with nothing to say why.
  const orphans = $derived(
    team && (!teams.length || (team !== '-' && !teams.includes(team))) ? [{ param: 'team', text: team === '-' ? t('team.none') : t('team.badge', { name: team }) }] : [],
  );

  // --- pages -------------------------------------------------------------------------------
  // One unit per limit, down the whole page of quotas.
  const limitFits = $derived.by(() => {
    const byKey: Record<string, number[]> = {};
    for (const quota of quotas?.items ?? []) for (const [key, v] of Object.entries(quota.values)) (byKey[key] ??= []).push(v);
    return Object.fromEntries(Object.entries(byKey).map(([key, values]) => [key, limitFit(key, values)]));
  });
  const shown = $derived(tab === 'acls' ? acls : tab === 'users' ? users : tab === 'quotas' ? quotas : null);
  const total = $derived(shown?.total ?? 0);
  const topicOrGroup = (a: { resource_type: string; pattern: string; name: string }) =>
    a.pattern === 'literal' && a.name !== '*' && (a.resource_type === 'topic' || a.resource_type === 'group')
      ? `${base}/${a.resource_type === 'topic' ? 't' : 'g'}/${enc(a.name)}`
      : null;

  // --- export ------------------------------------------------------------------------------
  // The whole of the part shown at its filters, read page by page. Security has no date: the
  // moment of the reading dates the file.
  const exportView = $derived(tab === 'users' ? 'users' : tab === 'quotas' ? 'quotas' : 'acls');
  const exportFilters = $derived<Record<string, unknown>>(
    tab === 'users' ? { q, mechanism, team, no_acl: noAcl && overview?.acls.state === 'ok' ? '1' : undefined } : tab === 'quotas' ? { type: entity, q, team } : { principal, type, name, match: covers ? 'resource' : undefined, operation, permission, team },
  );
  const readPage = (v: string, f: Record<string, unknown>, limit: number, offset: number, s: AbortSignal): Promise<SecurityPage<unknown>> => {
    const str = (k: string) => (f[k] === undefined || f[k] === '' ? undefined : String(f[k]));
    if (v === 'users') return api.securityUsers(cluster, { q: str('q'), mechanism: str('mechanism'), team: str('team'), no_acl: f.no_acl === '1' ? true : undefined, limit, offset }, s);
    if (v === 'quotas') return api.securityQuotas(cluster, { type: str('type'), q: str('q'), team: str('team'), limit, offset }, s);
    return api.securityACLs(cluster, { principal: str('principal'), type: str('type'), name: str('name'), match: f.match === 'resource' ? 'resource' : undefined, operation: str('operation'), permission: str('permission'), team: str('team'), limit, offset }, s);
  };
  // A part that was not read answers 200 with a total of 0 and its state: an empty file would pass for "no ACL".
  async function exportPage(v: string, f: Record<string, unknown>, limit: number, offset: number, s: AbortSignal) {
    const p = await readPage(v, f, limit, offset, s);
    if (p.state !== 'ok') throw new Error(t('export.unreadable', { why: [t(`security.state.${p.state}` as Key), p.state !== 'no_authorizer' ? p.message : ''].filter(Boolean).join(' ') }));
    return p;
  }
  function exportJob(format: Format, when: number) {
    const [v, f] = [exportView, exportFilters];
    return listJob({ cluster, view: v, at: when, filters: f, format: format === 'json' ? 'json' : 'csv', first: 0, read: offsetPages((offset, _date, s) => exportPage(v, f, EXPORT_PAGE, offset, s)) });
  }
  const exportCount = (s: AbortSignal) => exportPage(exportView, exportFilters, 1, 0, s).then((r) => r.total);

  // --- what is changed ---------------------------------------------------------------------
  // Only the operator of a cluster that opened its security to changes is offered them.
  const act = $derived(clusters.changesSecurity(cluster));
  type Acting =
    | { what: 'acl'; mode: 'acl' | 'producer' | 'consumer'; plan?: ActionBody }
    | { what: 'delete-acls'; acls?: ACL[] }
    | { what: 'account'; user?: string; mechanisms?: string[] }
    | { what: 'delete-account'; user: string; mechanisms: string[] }
    | { what: 'quota'; quota?: Quota }
    | { what: 'delete-quota'; quota: Quota };
  let acting = $state.raw<Acting | null>(null);
  // The ACLs ticked in the list, by all they say.
  let selected = $state.raw<Record<string, ACL>>({});
  const chosen = $derived(Object.values(selected));
  // The password Koncierge made for an account: shown once, kept in this variable and nowhere else.
  let revealed = $state.raw<{ user: string; mechanism: string; password: string } | null>(null);
  let copied = $state(false);

  // Another cluster: what was open, ticked or revealed goes. Another part closes the form only.
  $effect(() => {
    void cluster;
    untrack(() => {
      acting = null;
      selected = {};
      revealed = null;
      // The accounts and quotas read on the cluster left: no gesture aims at them before the next read.
      users = null;
      quotas = null;
      allQuotas = null;
    });
  });
  $effect(() => {
    void tab;
    untrack(() => (acting = null));
  });

  function tick(a: ACL) {
    const k = aclKey(a);
    if (k in selected) selected = Object.fromEntries(Object.entries(selected).filter(([key]) => key !== k));
    else selected = { ...selected, [k]: a };
  }
  const allTicked = $derived(!!acls?.items.length && acls.items.every((a) => aclKey(a) in selected));
  function tickAll() {
    const next = { ...selected };
    for (const a of acls?.items ?? []) {
      if (allTicked) delete next[aclKey(a)];
      else next[aclKey(a)] = a;
    }
    selected = next;
  }
  function done(result?: ActionResult) {
    selected = {};
    if (result?.password) {
      revealed = { user: String(result.user), mechanism: String(result.mechanism), password: String(result.password) };
      copied = false;
    }
  }
  async function copy() {
    if (revealed) copied = await copyText(revealed.password);
  }
  const close = () => (acting = null);

  // A plan of the assistant on the ACLs of this cluster (?plan=): its form, filled; the person confirms.
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (kind === 'acl.create') acting = { what: 'acl', mode: body.recipe?.kind ?? 'acl', plan: body };
      else if (kind === 'acl.delete') acting = { what: 'delete-acls', acls: body.acls ?? [] };
      else return false;
      return true;
    },
  );

  // The account of the sheet open (`open=p:User:<name>`) on the Accounts part, when the accounts read hold it: its password is changed, it is removed.
  const openAccount = $derived(tab === 'users' && who.startsWith('User:') ? (users?.items.find((u) => `User:${u.name}` === who) ?? null) : null);
  // The quota of the sheet open (`open=q:<entity>`), found in the whole of the quotas or in the page read.
  const openQuota = $derived(quotaOpen === null ? null : (allQuotas?.find((x) => quotaId(x) === quotaOpen) ?? quotas?.items.find((x) => quotaId(x) === quotaOpen) ?? null));
  const accountMechanisms = (u: SCRAMUser) => u.mechanisms.map((m) => m.mechanism);
  // The gestures, in the bar: the v33 buttons moved, each with its identifier, its click and its condition (only under `act`).
  const gestures = $derived<ActionItem[]>(
    act
      ? [
          { id: 'acl-new', libelle: t('acl.new'), primaire: true, icone: 'plus', onclick: () => (acting = { what: 'acl', mode: 'acl' }), testid: 'acl-new' },
          { id: 'acls-delete', libelle: t('acl.deleteSelected', { n: chosen.length }), court: t('acl.deleteShort', { n: chosen.length }), danger: true, icone: 'trash', ferme: chosen.length ? undefined : t('acl.deleteNone'), onclick: () => (acting = { what: 'delete-acls' }), testid: 'acls-delete' },
          openAccount
            ? { id: 'user-password', libelle: t('scram.change'), onclick: () => (acting = { what: 'account', user: openAccount.name, mechanisms: accountMechanisms(openAccount) }), testid: 'user-password' }
            : { id: 'user-new', libelle: t('scram.new'), icone: 'plus', onclick: () => (acting = { what: 'account' }), testid: 'user-new' },
          { id: 'user-delete', libelle: t('scram.delete'), danger: true, icone: 'trash', ferme: openAccount ? undefined : t('scram.deleteNone'), onclick: () => openAccount && (acting = { what: 'delete-account', user: openAccount.name, mechanisms: accountMechanisms(openAccount) }), testid: 'user-delete' },
          openQuota
            ? { id: 'quota-change', libelle: t('quota.change'), onclick: () => (acting = { what: 'quota', quota: openQuota }), testid: 'quota-change' }
            : { id: 'quota-new', libelle: t('quota.new'), icone: 'plus', onclick: () => (acting = { what: 'quota' }), testid: 'quota-new' },
          { id: 'quota-delete', libelle: t('quota.remove'), danger: true, icone: 'trash', ferme: openQuota ? undefined : t('quota.removeNone'), onclick: () => openQuota && (acting = { what: 'delete-quota', quota: openQuota }), testid: 'quota-delete' },
        ]
      : [],
  );

  // --- what is said ------------------------------------------------------------------------
  // The title of the block: what the view holds after the filters, in the words of what it draws.
  const titleText = $derived.by(() => {
    if (tab === 'acls' && mode === 'draw' && flow) {
      const m = flow.principals.reduce((n, p) => n + (p.kind === 'others' ? (p.names ?? 0) : 1), 0);
      return `${tn('security.count.acls', flow.total, { n: num(flow.total) })} · ${tn('security.count.principals', m, { n: num(m) })}`;
    }
    if (part?.state !== 'ok') return '';
    const key = tab === 'users' ? 'security.count.users' : tab === 'quotas' ? 'security.count.quotas' : 'security.count.acls';
    return tn(key, total, { n: num(total) });
  });
  // The state and what to do: the worst of a silent source, no authorizer, ACLs that cannot be read, ACLs that are not followed.
  const etat = $derived.by<Etat | undefined>(() => {
    const f = figures;
    if (!f || !overview) return undefined;
    const time = dateTime((part ?? overview.acls).at, true);
    const tracking = overview.acls.tracking.state;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (f.status === 'mute') conseils.push({ texte: t('security.etat.muteAdvice', { time }), texteTestid: 'security-advice-mute' });
    if (f.status === 'no_authorizer') conseils.push({ texte: t('security.etat.noAuthorizerAdvice'), texteTestid: 'security-advice-no-authorizer' });
    if (f.status === 'unreadable') conseils.push({ texte: t('security.etat.unreadableAdvice'), texteTestid: 'security-advice-unreadable' });
    if (tracking === 'denied' || tracking === 'unsupported') {
      conseils.push({ texte: `${t('security.tracking.title')} ${t(`security.tracking.${tracking}` as Key)}`, texteTestid: `security-tracking-${tracking}`, testid: `security-tracking-${tracking}` });
    }
    if (f.accounts.withoutAcl) conseils.push({ texte: tn('security.etat.withoutAcl', f.accounts.withoutAcl), texteTestid: 'security-advice-without-acl', href: href(`${base}/security`, { tab: 'users', no_acl: '1' }), lien: t('security.etat.withoutAclLink'), testid: 'security-advice-without-acl-link' });
    if (!conseils.length) conseils.push({ texte: t('security.etat.calm'), texteTestid: 'security-advice-calm' });
    const untracked = tracking === 'denied' || tracking === 'unsupported';
    if (f.status === 'mute') return { niveau: 'mute', texte: t('security.etat.mute', { time }), conseils };
    if (f.status === 'no_authorizer') return { niveau: 'bad', texte: t('security.etat.noAuthorizer'), conseils };
    if (f.status === 'unreadable') return { niveau: 'warn', texte: t('security.etat.unreadable'), conseils };
    return { niveau: untracked ? 'warn' : 'ok', texte: untracked ? t('security.etat.untracked') : t('security.etat.ok'), conseils };
  });
  const figures = $derived(overview ? securityFigures(overview, { withoutAcl, defaults }, poll.status === 'failed') : null);
  // The band: the five figures of the security, each opens its view.
  const band = $derived.by<Indicateur[]>(() => {
    const f = figures;
    if (!f) return [];
    const to = (params: Record<string, string>) => href(`${base}/security`, params);
    // The sheet of the settings opens where one is: the view, the part and the filters stay.
    const settingsHref = href(`${base}/security`, { ...Object.fromEntries(router.query), open: 'settings' });
    const aclsOff = f.status === 'no_authorizer' || f.status === 'unreadable';
    const allowWords = f.allowEveryone === undefined ? t('security.ind.authorizer') : t(f.allowEveryone ? 'security.ind.authorizerAllow' : 'security.ind.authorizerDeny');
    const items: Indicateur[] = [
      {
        id: 'authorizer',
        valeur: f.authorizer ?? t('security.ind.none'),
        libelle: f.status === 'no_authorizer' ? t('security.ind.authorizerNone') : allowWords,
        niveau: f.status === 'mute' ? 'mute' : f.status === 'no_authorizer' ? 'bad' : f.status === 'unreadable' ? 'warn' : 'ok',
        bulle: t('security.ind.tip.authorizer'),
        href: settingsHref,
        testid: 'security-authorizer',
      },
      {
        id: 'supers',
        valeur: f.supers.known ? num(f.supers.list.length) : t('security.ind.notVisible'),
        libelle: t('security.ind.supers'),
        niveau: f.supers.known ? undefined : 'mute',
        detail: f.supers.known ? (f.supers.list.length ? t('security.settings.superUsers', { list: f.supers.list.join(', ') }) : t('security.settings.superNone')) : overview?.acls.state === 'ok' ? t('security.settings.superUnknown') : undefined,
        bulle: t('security.ind.tip.supers'),
        href: settingsHref,
        testid: 'security-supers',
      },
      {
        id: 'acls',
        valeur: f.acls.readable ? num(f.acls.count) : t('security.ind.unreadable'),
        libelle: f.acls.readable ? tn('security.ind.aclsDenied', f.acls.denies) : t('security.ind.acls'),
        niveau: aclsOff ? 'mute' : undefined,
        bulle: t('security.ind.tip.acls'),
        href: to({}),
        testid: 'security-ind-acls',
      },
      {
        id: 'accounts',
        valeur: num(f.accounts.count),
        libelle: f.accounts.withoutAcl === null ? t('security.ind.accounts') : f.accounts.withoutAcl ? tn('security.ind.accountsWithout', f.accounts.withoutAcl) : t('security.ind.accountsNamed'),
        niveau: f.accounts.withoutAcl ? 'warn' : undefined,
        bulle: t('security.ind.tip.accounts'),
        href: to({ tab: 'users' }),
        testid: 'security-ind-accounts',
      },
      {
        id: 'quotas',
        valeur: num(f.quotas.count),
        libelle: f.quotas.defaults === null ? t('security.ind.quotas') : tn('security.ind.quotasDefaults', f.quotas.defaults),
        bulle: t('security.ind.tip.quotas'),
        href: to({ tab: 'quotas' }),
        testid: 'security-ind-quotas',
      },
    ];
    // A super.users that the brokers do not tell has its own identifier (v33).
    return f.supers.known ? items : items.map((i) => (i.id === 'supers' ? { ...i, testid: 'security-supers-unknown' } : i));
  });
  const part = $derived(tab === 'users' ? overview?.users : tab === 'quotas' ? overview?.quotas : overview?.acls);
</script>

{#snippet sheet()}
  {#if settingsOpen && overview}
    <SecuritySettingsSheet {overview} journal={`${base}/journal`} brokers={base} approvals={`${base}/approvals`} principalHref={(p) => href(`${base}/security`, { open: `p:${p}` })} />
  {:else if ribbonOpen !== null || othersOpen}
    <RibbonSheet link={ribbonOpen} {flow} acls={ribbonAcls} tableHref={href(`${base}/security`, { as: 'table', ...(ribbonQuery ?? {}) })} principalHref={(p) => href(`${base}/security`, { open: `p:${p}` })} />
  {:else if resourceOpen !== null && resourceParts}
    <ResourceSheet id={resourceOpen} flow={flow} access={resAccess} {base} principalHref={(p) => href(`${base}/security`, { open: `p:${p}` })} filteredHref={href(`${base}/security`, { as: 'table', type: resourceParts.type, name: resourceParts.name || undefined })} />
  {:else if quotaOpen !== null}
    {@const sr = sheetGauges?.rows.find((r) => r.id === quotaOpen) ?? null}
    <QuotaSheet gauges={sheetGauges} row={sr} isDefault={openQuota ? isDef(openQuota, sr ?? undefined) : undefined} id={quotaOpen} journal={`${base}/journal`} principalHref={(p) => href(`${base}/security`, { open: `p:${p}` })} />
  {:else}
  <PrincipalSheet principal={who} {access} {base} {teamHref} {topicOrGroup} onchoose={choose} />
  {/if}
{/snippet}

{#snippet panes()}
  <PanelTabs
    items={TABS.map((v) => {
      const part = overview?.[v];
      return { id: v, titre: t(`security.tab.${v}` as Key), href: tabHref(v), n: part && part.state === 'ok' ? part.count : undefined, testid: `security-tab-${v}` };
    })}
    courant={tab}
  />
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('pagehelp.security')} volets={panes} actions={overview ? bar : undefined} droite={overview && sheetOpen ? sheet : undefined}>
{@render banners?.()}
{#if overview}
  <Indicators items={band} testid="security-settings" />
  <div class="viewbar row" data-testid="security-viewbar">
    {#if viewItems.length > 0}<ViewSwitch items={viewItems} valeur={viewNow} onchange={showView} />{/if}
    <button aria-pressed={whoOpen} onclick={() => router.set({ open: 'who' }, false)} data-testid="security-tab-principal">{t('security.principal.open')}</button>
  </div>
{/if}

{#if poll.status === 'failed' && !overview}
  <div class="state panel"><strong>{t('common.error', { msg: poll.message })}</strong></div>
{:else if !overview}
  <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
{:else}
  {#if revealed}
    <section class="panel secret" aria-label={t('secret.aria')} data-testid="secret">
      <h2>{t('secret.title', { user: revealed.user })}</h2>
      <p>{t('secret.once')}</p>
      <div class="value">
        <code class="mono" data-testid="secret-value">{revealed.password}</code>
        <button type="button" onclick={copy} data-testid="secret-copy">{copied ? t('secret.copied') : t('secret.copy')}</button>
      </div>
      <p class="muted small">{t('secret.mechanism', { mechanism: revealed.mechanism })}</p>
      <button type="button" class="act" onclick={() => (revealed = null)} data-testid="secret-close">{t('secret.close')}</button>
    </section>
  {/if}

  {#if act && acting}
    {#key acting}
      {#if acting.what === 'acl'}
        <AclForm {cluster} start={{ mode: acting.mode, plan: acting.plan }} onclose={close} ondone={done} />
      {:else if acting.what === 'delete-acls'}
        <ActionPanel {cluster} title={t('acl.title.delete')} help={t('acl.help.delete')} request={{ kind: 'acl.delete', acls: acting.acls ?? chosen }} label={t('acl.confirm.delete')} onclose={close} ondone={done} />
      {:else if acting.what === 'account'}
        <ScramForm {cluster} user={acting.user} mechanisms={acting.mechanisms} onclose={close} ondone={done} />
      {:else if acting.what === 'delete-account'}
        <ScramForm {cluster} user={acting.user} mechanisms={acting.mechanisms} remove onclose={close} ondone={done} />
      {:else if acting.what === 'quota'}
        <QuotaForm {cluster} quota={acting.quota} onclose={close} />
      {:else}
        <QuotaForm {cluster} quota={acting.quota} remove onclose={close} />
      {/if}
    {/key}
  {/if}


  <div class="blocktitle row" data-testid="security-block-title">
    <h2 class="blockcount" data-testid="security-title">{titleText}</h2>
    {#if part?.state === 'ok'}
      {#key tab}
        {#if tab === 'acls'}
          <input type="search" placeholder={t('security.filter.principal')} aria-label={t('security.filter.principal')} value={principal} oninput={search('principal')} data-testid="security-principal-filter" />
          <input type="search" placeholder={t('security.filter.name')} aria-label={t('security.filter.name')} value={name} oninput={search('name')} data-testid="security-name-filter" />
          <ToolsSlot inline off={mode === 'draw'}>{@render pager()}</ToolsSlot>
        {:else if tab === 'users'}
          <input type="search" placeholder={t('security.users.search')} aria-label={t('security.users.search')} value={q} oninput={search('q')} data-testid="security-user-filter" />
          <ToolsSlot inline>{@render pager()}</ToolsSlot>
        {:else}
          <input type="search" placeholder={t('security.quotas.search')} aria-label={t('security.quotas.search')} value={q} oninput={search('q')} data-testid="security-quota-filter" />
          <ToolsSlot inline>{@render pager()}</ToolsSlot>
        {/if}
      {/key}
    {/if}
    <span class="spacer"></span>
    <span class="pill muted small" data-testid="security-now">{t('security.now', { date: dateTime((part ?? overview.acls).at, true) })}</span>
  </div>
  {#if part}<SecurityState state={part.state} message={part.message} />{/if}

  <!-- ACLs -->
  {#if tab === 'acls'}
    {#if overview.acls.state === 'ok'}
      <FilterLine groupes={[]} actifs={[]} onchange={() => {}}>
        <div class="filters" data-testid="security-filters">
        <Blocks label={t('security.filter.type')} choices={typeChoices} value={type} onchange={pick('type')} name="security-type" />
        <Blocks label={t('security.filter.permission')} choices={permissionChoices} value={permission} onchange={pick('permission')} name="security-permission" />
        <Blocks label={t('security.filter.operation')} choices={operationChoices} value={operation} onchange={pick('operation')} name="security-operation" />
        {#if teams.length}<Blocks label={t('team.label')} choices={teamChoices} value={team} onchange={pick('team')} name="security-team" />{/if}
        <div class="searches">
          <Blocks label={t('security.filter.mode')} choices={modeChoices} value={covers ? 'resource' : 'text'} onchange={(v) => router.set({ match: v === 'resource' ? 'resource' : null, offset: null })} name="security-mode" note={covers ? t('security.filter.coversHelp') : undefined} />
        </div>
        </div>
      </FilterLine>
      <FilterChips items={orphans} prefix="security" count={false} />
      {#if mode === 'draw'}
        {#if !flow}
          <p class="muted loading">{t('common.loading')}</p>
        {:else if draw?.empty}
          <p class="muted none" data-testid="security-flow-empty">{t(flow.total === 0 && !hasFilter ? 'security.flow.mute' : 'security.flow.empty')}</p>
        {:else if draw}
          <Sankey3 cols={draw.cols} links={draw.links} heads={[t('security.flow.principals'), t('security.flow.operations'), t('security.flow.resources')]} mark={t('security.flow.deniedMark')} label={t('security.flow.label')} legend={{ allow: t('security.flow.legend.allow'), broad: t('security.flow.legend.broad'), deny: t('security.flow.legend.deny') }} picked={flowPicked} onpick={pickFlow} />
        {/if}
      {:else}
      <table class="data dense" data-testid="security-acls">
        <thead>
          <tr>
            {#if act}<th class="tick"><input type="checkbox" checked={allTicked} onchange={tickAll} aria-label={t('acl.selectAll')} data-testid="acl-select-all" /></th>{/if}
            <th>{t('security.col.type')}</th>
            <th>{t('security.col.name')}</th>
            <th>{t('security.col.principal')}</th>
            <th>{t('security.col.host')}</th>
            <th>{t('security.col.operation')}</th>
            <th>{t('security.col.permission')}</th>
          </tr>
        </thead>
        <tbody>
          {#each acls?.items ?? [] as a, i (`${offset}:${i}`)}
            {@const page = topicOrGroup(a)}
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
            <tr class="pick" class:on={who === a.principal} onclick={(e) => pickRow(e, `p:${a.principal}`)} data-testid="acl-row" data-permission={a.permission} data-principal={a.principal} data-resource={a.resource_type} data-name={a.name} data-operation={a.operation}>
              {#if act}<td class="tick"><input type="checkbox" checked={aclKey(a) in selected} onchange={() => tick(a)} aria-label={t('acl.select')} data-testid="acl-select" /></td>{/if}
              <td class="mono">{a.resource_type}</td>
              <td class="name">
                {#if page}<a href={page} data-testid="acl-resource">{a.name}</a>{:else}<span class="mono">{a.name}</span>{/if}
                {#if a.pattern === 'prefixed'}<span class="badge">{t('security.prefixed')}</span>{/if}
              </td>
              <td><a href={principalHref(a.principal)} data-testid="acl-principal">{a.principal}</a>{#if a.team}<TeamBadge team={a.team} href={teamHref(a.team)} testid="acl-team" />{/if}</td>
              <td class="mono">{a.host}</td>
              <td class="mono">{a.operation}</td>
              <td><span class="perm {a.permission}">{a.permission === 'deny' ? '✕ ' : ''}{a.permission}</span></td>
            </tr>
          {:else}
            <tr><td colspan={act ? 7 : 6} class="muted none" data-testid="security-none">{t('security.acls.none')}</td></tr>
          {/each}
        </tbody>
      </table>
      {/if}
    {/if}

    <!-- Users -->
  {:else if tab === 'users'}
    {#if overview.users.state === 'ok'}
      <p class="muted small">{t('security.users.help')}</p>
      <FilterLine groupes={[]} actifs={[]} onchange={() => {}}>
        <div class="filters" data-testid="security-filters">
          <Blocks label={t('security.filter.mechanism')} choices={mechanismChoices} value={mechanism} onchange={pick('mechanism')} name="security-mechanism" />
          {#if teams.length}<Blocks label={t('team.label')} choices={teamChoices} value={team} onchange={pick('team')} name="security-team" />{/if}
          <Blocks label={t('security.filter.rights')} choices={rightsChoices} value={noAcl ? '1' : ''} onchange={pick('no_acl')} name="security-rights" note={overview.acls.state === 'ok' && noAcl && users?.wildcard_acls ? t('security.filter.noAclEveryone', { n: users.wildcard_acls }) : undefined} />
        </div>
      </FilterLine>
      <FilterChips items={orphans} prefix="security" count={false} />
      <div class="sortbar row"><ToolsSlot off={mode !== 'draw'}><Blocks label={t('security.accounts.sort')} choices={sortChoices} value={accountSort} onchange={(v) => router.set({ sort: v === 'team' ? null : v })} name="security-account-sort" /></ToolsSlot></div>
      {#if mode === 'draw'}
        {#if cards.length}
          <AccountCards {cards} picked={who || null} onpick={(p) => router.set({ open: `p:${p}` }, false)} />
        {:else if users}
          <p class="muted none" data-testid="security-none">{t('security.users.none')}</p>
        {:else}
          <p class="muted loading">{t('common.loading')}</p>
        {/if}
      {:else}
      <table class="data dense" data-testid="security-users">
        <thead>
          <tr>
            <th>{t('security.users.col.name')}</th>
            <th>{t('security.users.col.mechanisms')}</th>
            <th class="num">{t('security.users.col.acls')}</th>
            <th>{t('security.users.col.team')}</th>
            <th>{t('security.users.col.quotas')}</th>
          </tr>
        </thead>
        <tbody>
          {#each users?.items ?? [] as u (u.name)}
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
            <tr class="pick" class:on={who === `User:${u.name}`} onclick={(e) => pickRow(e, `p:User:${u.name}`)} data-testid="user-row" data-user={u.name}>
              <td class="mono">{u.name}</td>
              <td>
                {#each u.mechanisms as m (m.mechanism)}<span class="badge mech" data-testid="user-mechanism">{m.mechanism}</span><span class="gau mono" data-testid="user-iterations"><span class="bar"><i style:width="{iterGauge(m.iterations)}%"></i></span>{num(m.iterations)}</span>{/each}
              </td>
              <td class="num mono" data-testid="user-acls">{#if u.acl_count === undefined}—{:else}<a href={principalHref(`User:${u.name}`)} use:tip={t('security.users.rights')} data-testid="user-rights">{num(u.acl_count)}</a>{/if}</td>
              <td>{#if u.team}<TeamBadge team={u.team} href={teamHref(u.team, 'users')} testid="user-team" />{:else}<span class="word warn" data-testid="user-team-none">{t('security.users.toAttach')}</span>{/if}</td>
              <td class="quotas" data-testid="user-quotas">{#each appliedQuotaWords(u) as w (w)}<span class="muted">{w}</span>{/each}</td>
            </tr>
          {:else}
            <tr><td colspan="5" class="muted none" data-testid="security-none">{t('security.users.none')}</td></tr>
          {/each}
        </tbody>
      </table>
      {/if}
    {/if}

    <!-- Quotas -->
  {:else if tab === 'quotas'}
    {#if overview.quotas.state === 'ok'}
      <p class="muted small">{t('security.quotas.help')}</p>
      <FilterLine groupes={[]} actifs={[]} onchange={() => {}}>
        <div class="filters" data-testid="security-filters">
          <Blocks label={t('security.quotas.type')} choices={entityChoices} value={entity} onchange={pick('entity')} name="security-entity" />
          {#if teams.length}<Blocks label={t('team.label')} choices={teamChoices} value={team} onchange={pick('team')} name="security-team" />{/if}
        </div>
      </FilterLine>
      <FilterChips items={orphans} prefix="security" count={false} />
      <table class="data dense" data-testid="security-quotas">
        <thead>
          <tr>
            <th>{t('security.quotas.col.entity')}</th>
            <th>{t('security.quotas.col.default')}</th>
            {#each gauges?.keys ?? [] as key (key)}<th class="mono">{key}</th>{/each}
            <th>{t('security.quotas.col.scope')}</th>
          </tr>
        </thead>
        <tbody>
          {#each quotas?.items ?? [] as quota, i (`${offset}:${i}`)}
            {@const g = gauges?.rows[i]}
            <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_no_noninteractive_tabindex -->
            <tr class="pick" class:on={open === `q:${quotaId(quota)}`} tabindex="0" aria-current={open === `q:${quotaId(quota)}` ? 'true' : undefined} onclick={(e) => pickRow(e, `q:${quotaId(quota)}`)} onkeydown={(e) => pickKey(e, `q:${quotaId(quota)}`)} data-testid="quota-row" data-entity={quota.entity.map((e) => `${e.type}=${e.name}`).join("+")}>
              <td class="mono">
                {#each quota.entity as e, k (e.type)}
                  {#if k > 0}<span class="muted"> + </span>{/if}
                  {#if e.type === 'user' && e.name !== ''}<a href={principalHref(`User:${e.name}`)}>{e.name}</a>{:else}{e.name === '' ? t('security.quotas.default') : e.name}{/if}
                  <span class="muted small">{e.type}</span>
                {/each}
              </td>
              <td><span class="kind" class:on={!isDef(quota, g)} data-testid="quota-kind" data-kind={isDef(quota, g) ? 'default' : 'override'}>{isDef(quota, g) ? t('security.quotas.token.default') : t('security.quotas.token.override')}</span></td>
              {#each gauges?.keys ?? [] as key (key)}
                <td>
                  {#if quota.values[key] !== undefined}
                    <span class="limit" data-testid="quota-limit" data-key={key} data-value={quota.values[key]}><span class="bar"><i style:width="{Math.max(3, g?.cells.find((c) => c.key === key)?.share ?? 0)}%"></i></span> <b>{limitFits[key](quota.values[key])}</b></span>
                  {:else}
                    <span class="muted">–</span>
                  {/if}
                </td>
              {/each}
              <td class="muted" data-testid="quota-scope">{quotaScopeWords(quota)}</td>
            </tr>
          {:else}
            {#if quotas === null && poll.status === 'failed'}
              <tr><td colspan={(gauges?.keys.length ?? 0) + 3} data-testid="security-error"><strong>{t('common.error', { msg: poll.message })}</strong></td></tr>
            {:else if quotas === null}
              <tr><td colspan={(gauges?.keys.length ?? 0) + 3} class="muted loading">{t('common.loading')}</td></tr>
            {:else}
              <tr><td colspan={(gauges?.keys.length ?? 0) + 3} class="muted none" data-testid="security-none">{t('security.quotas.none')}</td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
      <div class="legend row muted small" data-testid="quota-legend">
        <span>{t('security.quotas.legend.precedence')}</span>
        <span>{t('security.quotas.legend.bars')}</span>
        <button type="button" class="kind" use:tip={t('security.quotas.usage.tip')} data-testid="quota-usage">{t('security.quotas.usage')}</button>
      </div>
    {/if}

  {/if}
{/if}

</Screen>

{#snippet bar()}
  <ActionBar items={gestures}>
    {#if act}
      {#if tab === 'acls'}<div class="groupe" data-testid="security-acl-actions"></div>{:else if tab === 'users'}<div class="groupe" data-testid="security-user-actions"></div>{:else if tab === 'quotas'}<div class="groupe" data-testid="security-quota-actions"></div>{/if}
    {/if}
    <ExportButton {cluster} view={exportView} title={t('export.title.list')} at={undefined} filters={exportFilters} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} compact />
  </ActionBar>
{/snippet}

{#snippet pager()}
  <div class="tools">
    {#if shown && shown.state === 'ok'}
      <span class="muted range" data-testid="security-range">{total ? t('org.range', { from: num(offset + 1), to: num(Math.min(offset + LIMIT, total)), total: num(total) }) : t('org.none')}</span>
    {/if}
    <span class="spacer"></span>
    <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - LIMIT) || null })} aria-label={t('org.prev')} data-testid="security-prev">‹</button>
    <button disabled={offset + LIMIT >= total} onclick={() => router.set({ offset: offset + LIMIT })} aria-label={t('org.next')} data-testid="security-next">›</button>
  </div>
{/snippet}

<style>
  .viewbar {
    margin-bottom: var(--s1);
  }
  .blocktitle {
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s3);
    margin: var(--s1) 0;
  }
  .blockcount {
    margin: 0;
    font-size: var(--t3);
  }
  .pill {
    padding: 0 var(--s2);
    border-radius: 999px;
    background: var(--layer);
  }
  .small {
    font-size: var(--t1);
  }
  .count {
    margin-left: var(--s1);
    padding: 0 var(--s1);
    border-radius: 999px;
    background: var(--layer);
    color: var(--muted);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s2) var(--s4);
    margin: var(--s2) 0;
  }
  .searches {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s1) var(--s3);
  }
  .tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  .tools button {
    padding: 0 var(--s2);
  }
  .range {
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .dense :global(th),
  .dense :global(td) {
    padding: 0 var(--s2);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .dense :global(td.name) {
    white-space: normal;
    word-break: break-all;
  }
  .perm.deny {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .perm.allow {
    color: var(--ok-ink);
  }
  .mech {
    margin-right: var(--s1);
  }
  .pick {
    cursor: pointer;
  }
  .pick:hover,
  .pick.on {
    background: var(--hover, var(--border));
  }
  .num {
    text-align: right;
  }
  .word.warn {
    color: var(--warn);
    font-size: var(--t1);
  }
  .quotas {
    display: flex;
    flex-direction: column;
    font-size: var(--t1);
  }
  .gau {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    margin-right: var(--s2);
  }
  .bar {
    display: inline-block;
    width: 48px;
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
  .limit {
    white-space: nowrap;
  }
  .kind {
    display: inline-block;
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    font-size: var(--t1);
  }
  .kind.on {
    border-color: var(--accent);
    color: var(--accent);
  }
  .legend {
    margin-top: var(--s3);
    gap: var(--s4);
    flex-wrap: wrap;
  }
  .none {
    padding: var(--s2);
  }
  .sortbar {
    margin: var(--s2) 0;
  }
  .groupe {
    display: contents;
  }
  .tick {
    width: 1.6rem;
  }
  .secret {
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
    border-color: var(--warn);
  }
  .secret h2 {
    margin: 0 0 var(--s1);
    font-size: var(--t3);
  }
  .secret p {
    margin: 0 0 var(--s1);
  }
  .secret .value {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  .secret code {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border);
    background: var(--well);
    font-size: var(--t3);
    letter-spacing: 0.04em;
    user-select: all;
  }
</style>
