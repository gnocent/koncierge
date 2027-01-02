<script lang="ts">
  // The security of a cluster as Kafka says it now, read, never written: the ACLs,
  // the SCRAM accounts (name, mechanism, iterations: never a secret), the quotas,
  // and what a principal may do. It has no history and the band of dates does not
  // apply: the page says when it was read. A part that cannot be read says why
  // (no authorizer, a right missing) instead of showing an empty list. Filters,
  // search and page are in the address.
  import { untrack } from 'svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import FilterChips from '../components/FilterChips.svelte';
  import { securityCriteres } from '../lib/criteres';
  import ExportButton from '../components/ExportButton.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import { viewPhoto } from '../lib/photoView';
  import Icon from '../components/Icon.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar from '../components/frame/ActionBar.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import type { Snippet } from 'svelte';
  import PrincipalSheet from '../components/organisation/PrincipalSheet.svelte';
  import SecurityState from '../components/SecurityState.svelte';
  import Gestures from './security/Gestures.svelte';
  import { secPick } from './security/pick';
  import Accounts from './security/accounts/Accounts.svelte';
  import AccountDetail from './security/accounts/Detail.svelte';
  import { accountAdvice, accountCards as drawnCards, accountVerdict, certLabels, chosenCard, chosenOrigin, givenInstead, reviewed, sharedRights } from './security/accounts/model';
  import { accountsSentence, neverAdvice } from './security/accounts/say';
  import Ladder from './security/quotas/Ladder.svelte';
  import QuotaDetail from './security/quotas/Detail.svelte';
  import QuotaTable from './security/quotas/Table.svelte';
  import { keyOf, quotaAdvice, quotaRows, quotaStand, type Verdict as QuotaVerdict } from './security/quotas/model';
  import { quotasSentence, whoSaid } from './security/quotas/say';
  import Acl from './security/acl/Acl.svelte';
  import Detail from './security/acl/Detail.svelte';
  import Table from './security/acl/Table.svelte';
  import AclAccount from './security/acl/AccountDetail.svelte';
  import TeamDetail from './security/acl/TeamDetail.svelte';
  import { chosenTeam, teamAdvice, teamsUsable } from './security/acl/teams';
  import { session } from '../lib/session.svelte';
  import { aclSentence } from './security/acl/say';
  import { aclAdvice, aclVerdict, type Verdict } from './security/acl/verdict';
  import { accountName, aclRead, chosenAccount, defaultRow, listedAccounts, rowName, tableAccounts, unservedKey } from './security/acl/model';
  import { api, type ACL, type Quota, type SCRAMUser, type SecurityAccess, type SecurityFlow, type SecurityOverview, type SecurityPage, type SecurityRights } from '../lib/api';
  import type { AccountOrigin, SecurityTeams, SecurityUsers } from '../lib/api/security';
  import type { Etat } from '../lib/frame.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { dateTime, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { Poll } from '../lib/poll.svelte';
  import { securityAddress } from './security/address';
  import { heldRights, readRights } from './security/reread';
  import { enc, href, router } from '../lib/router.svelte';
  import { keep } from '../lib/links';
  import { limitFit, quotaScopeWords, TYPES } from '../lib/security';
  import { tip } from '../lib/tip';
  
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

  // What an older address says is rewritten once, before anything is read from it.
  const older = untrack(() => securityAddress(router.query));
  if (older) router.set(older);

  const TABS = ['acls', 'users', 'quotas'] as const;
  type Tab = (typeof TABS)[number];
  const OPERATIONS = ['All', 'Read', 'Write', 'Create', 'Delete', 'Alter', 'Describe', 'DescribeConfigs', 'AlterConfigs', 'ClusterAction', 'IdempotentWrite'] as const;
  const ENTITIES = ['user', 'client-id', 'ip'] as const;

  const tab = $derived<Tab>(TABS.find((x) => x === router.query.get('tab')) ?? 'acls');
  // The view of the part: `as=table` is the table, `as=draw` the drawing; with none, the view of office.
  const OFFICE: 'table' | 'draw' = 'draw';
  const as = $derived(router.query.get('as'));
  const mode = $derived<'table' | 'draw'>(as === 'table' || as === 'draw' ? as : OFFICE);
  // The filters of each part, from the address.
  const type = $derived(router.query.get('type') ?? '');
  const permission = $derived(router.query.get('permission') ?? '');
  const operation = $derived(router.query.get('operation') ?? '');
  const host = $derived(router.query.get('host') ?? '');
  const hostText = $derived(router.query.get('host_text') ?? '');
  const principal = $derived(router.query.get('principal') ?? '');
  // The sheet of a principal, in the column of the right: `open=p:<principal>` shows what that principal may do, `open=who` the search that asks which one.
  // The address of v33 (`tab=principal`) is redirected by the table of the tree.
  const open = $derived(router.query.get('open'));
  const who = $derived(open?.startsWith('p:') ? open.slice(2) : '');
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
  const name = $derived(router.query.get('name') ?? '');
  const covers = $derived(router.query.get('match') === 'resource');
  const q = $derived(router.query.get('q') ?? '');
  const entity = $derived(router.query.get('entity') ?? '');
  // The team that owns the principal (- for none), the mechanism of an account, and the accounts that no ACL names.
  const team = $derived(router.query.get('team') ?? '');
  const mechanism = $derived(router.query.get('mechanism') ?? '');
  // The block of the accounts asked by the address (`origin=`); the one shown is `usersOrigin`, once its accounts are read.
  const originAsked = $derived(router.query.get('origin') ?? '');
  const noAcl = $derived(router.query.get('no_acl') === '1');
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);
  // The third axis of the ACLs, only on a cluster that declares teams: what each team's accounts may touch of each team's topics.
  const byTeam = $derived(tab === 'acls' && router.query.get('by') === 'team' && teams.length > 0);

  const poll = new Poll();
  let overview = $state.raw<SecurityOverview | null>(null);
  let users = $state.raw<(SecurityPage<SCRAMUser> & { wildcard_acls?: number }) | null>(null);
  let quotas = $state.raw<SecurityPage<Quota> | null>(null);
  let access = $state.raw<SecurityAccess | null>(null);
  let accessStale = $state(false);
  let resAccess = $state.raw<SecurityAccess | null>(null);
  // The accounts that no ACL names: no part read gives it (null: not read).
  let withoutAcl = $state<number | null>(null);
  let allQuotas = $state.raw<Quota[] | null>(null);
  let rights = $state.raw<SecurityRights | null>(null);
  // What passes the filters of the ACLs, for the drawing alone: the verdict stays on the whole.
  let seen = $state.raw<SecurityRights | null>(null);
  // The rights by team, read only for that axis drawn.
  let teamsRead = $state.raw<SecurityTeams | null>(null);
  // Every account, whatever the filters: the sentence and the figures of the part are about all of them.
  let everyUser = $state.raw<SecurityUsers | null>(null);
  // The block that `users` and `everyUser` hold: set with them, so that a switch never draws accounts of one block under the words of another.
  let usersOrigin = $state<AccountOrigin>('password');
  const drawnUsers = $derived(tab === 'users');

  // The filters of the address, as the table and the rights take them.
  const aclQuery = $derived({ principal: principal || undefined, account: router.query.get('account') || undefined, exact: router.query.get('exact') || undefined, type: type || undefined, name: name || undefined, match: covers ? ('resource' as const) : undefined, operation: operation || undefined, host: host || undefined, host_text: hostText || undefined, permission: permission || undefined, team: team || undefined, q: q || undefined, everyone: router.query.get('everyone') === '1' ? (1 as const) : undefined });
  const drawnFilters = $derived(JSON.stringify(aclQuery));
  /** A resource filtered to the letter, as its chip names it. */
  const exactName = (v: string) => v.slice(v.indexOf(':') + 1) + (v.startsWith('prefixed:') ? '*' : '');
  // The resource that a link asks to the letter stands in the title, not among the chips.
  const resourceCritere = $derived(securityCriteres(router.query, tab).some((c) => c.params[0] === 'name'));
  const clearFilters = () => router.set({ account: null, exact: null, principal: null, type: null, name: null, match: null, operation: null, permission: null, host: null, host_text: null, team: null, q: null, everyone: null }, false);

  // Read again at the pace of the cache of the server (30 s): the page follows the
  // cluster without asking it more often than that.
  $effect(() => {
    const where = { by: byTeam && mode === 'draw', cluster, tab, type, permission, operation, host, principal, who, resource: resourceKey || defaultKey, name, covers, q, entity, team, mechanism, noAcl, origin: originAsked, draw: mode === 'draw', drawn: drawnFilters };
    untrack(() =>
      poll.start(async (signal) => {
        const c = where.cluster;
        const o = await api.security(c, { host: where.host || undefined }, signal);
        // All the quotas (`limit: 10_000`) are read on their own part, and once elsewhere: the sheet of a quota is found in them.
        const wantAll = o.quotas.state === 'ok' && o.quotas.count > 0 && (where.tab === 'quotas' || !allQuotas?.length);
        // The block is guessed from the counts of the overview, and read again at the right one when the accounts say another: only for
        // a cluster whose certificates and unknown names are the only accounts, or an address that asks for an empty block.
        const usersAt = (origin: AccountOrigin) => {
          const whole = { origin: origin === 'password' ? undefined : origin, quotas: 0, limit: 1000, offset: 0 } as const;
          const every = api.securityUsers(c, whole, signal);
          // Without a filter the list is the whole: one reading, so that the drawing and the sentence above it never say two things.
          const noAcl = where.noAcl && o.acls.state === 'ok';
          // Only an account with a password has a mechanism: an address that keeps one would empty the other blocks, which do not show that filter.
          const scram = origin === 'password' ? where.mechanism : '';
          const kept = where.q || scram || where.team || noAcl;
          return Promise.all([kept ? api.securityUsers(c, { q: where.q, mechanism: scram, team: where.team, no_acl: noAcl || undefined, ...whole }, signal) : every, every]);
        };
        let guess = chosenOrigin({ password: o.users.count, certificate: o.users.certificate, unknown: where.origin === 'unknown' ? 1 : 0 }, where.origin);
        const [mine, qs, rw, none, all, ri, sn, tm] = await Promise.all([
          where.tab === 'users' ? usersAt(guess) : null,
          where.tab === 'quotas' ? api.securityQuotas(c, { type: where.entity, q: where.q, team: where.team, limit: 1000, offset: 0 }, signal) : null,
          where.resource ? api.securityAccess(c, { resource: where.resource }, signal) : null,
          // Short reads served by the same caches as the lists.
          o.acls.state === 'ok' && o.users.state === 'ok' ? api.securityUsers(c, { no_acl: true, limit: 1, offset: 0 }, signal) : null,
          wantAll ? api.securityQuotas(c, { limit: 10_000, offset: 0 }, signal) : null,
          // Without any filter: the sentence of the ACLs is about all of them.
          where.tab !== 'quotas' ? api.securityRights(c, {}, signal) : null,
          where.tab === 'acls' && where.drawn !== '{}' ? api.securityRights(c, JSON.parse(where.drawn), signal) : null,
          where.by ? api.securityTeams(c, JSON.parse(where.drawn), signal) : null,
        ]);
        if (signal.aborted) return;
        let [u, every] = mine ?? [null, null];
        const right = every ? chosenOrigin(every.origins, where.origin) : guess;
        if (right !== guess) {
          guess = right;
          [u, every] = await usersAt(right);
          if (signal.aborted) return;
        }
        withoutAcl = none && none.state === 'ok' ? none.total : null;
        if (wantAll) {
          allQuotas = all && all.state === 'ok' ? all.items : null;
        } else if (o.quotas.state === 'ok' && !o.quotas.count) {
          allQuotas = [];
        }
        overview = o;
        if (ri) rights = ri;
        seen = sn;
        if (tm) teamsRead = tm;
        if (u && every) {
          users = u;
          everyUser = every;
          usersOrigin = guess;
        }
        if (qs) quotas = qs;
        // The activity of 24 h is slow: it is not waited for here, and only the part that shows it does.
        readWho(c, where.who, signal);
        resAccess = rw;
      }, true, 30_000),
    );
    return () => poll.stop();
  });

  // The cluster the rights of the sheet and of the chosen account were read on.
  let accessOn = '';
  let oneOn = '';
  function readWho(c: string, p: string, signal: AbortSignal) {
    const held = heldRights(access, accessOn, c, p);
    if (!held) {
      access = null;
      accessStale = false;
    }
    accessOn = c;
    if (!p) return;
    void readRights((touches) => api.securityAccess(c, { principal: p, touches }, signal), held, (a, stale) => ([access, accessStale] = [a, stale]), () => signal.aborted);
  }

  // --- the address -------------------------------------------------------------------------
  /** The address of a part: the table of the ACLs and of the accounts goes with the part, as for the quotas. */
  const tabHref = (v: Tab) => keep(`${base}/security`, { tab: v === 'acls' ? undefined : v, as: mode === 'table' ? 'table' : undefined });
  /** What a team owns in a part: the part, filtered on that team. */
  /** The `as` of the address for a view: none for the one of office. */
  const asOf = (m: 'table' | 'draw') => (m === OFFICE ? undefined : m);
  /** The drawing or the table of the part in view: its filters stay. */
  function showView(id: string) {
    // An account chosen in the table, or « Who can? », is no part of the drawing by team.
    router.set({ as: asOf(id === 'table' ? 'table' : 'draw') ?? null, ...(byTeam && id !== 'table' && whoOpen && { open: null }) }, false);
  }
  const teamHref = (team: string, to: Tab = 'acls') => href(`${base}/security`, { tab: to === 'acls' ? undefined : to, team });

  let timer: ReturnType<typeof setTimeout> | undefined;
  function typed(param: string, value: string) {
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ [param]: value.trim() || null, offset: null }), 220);
  }
  const search = (param: string) => (e: Event) => typed(param, (e.target as HTMLInputElement).value);
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  function choose(e: SubmitEvent) {
    e.preventDefault();
    const v = new FormData(e.currentTarget as HTMLFormElement).get('who')?.toString().trim() ?? '';
    router.set({ open: v ? `p:${v}` : 'who' }, false);
  }


  // Links of the flow that was drawn here before (the folded nodes, a ribbon) choose nothing.
  $effect(() => {
    if (open === 'p:others' || open?.startsWith('l:') || (open?.startsWith('r:') && open.endsWith(':named'))) router.set({ open: null });
  });

  // --- blocks ------------------------------------------------------------------------------
  const any = (n?: number): Choice<string> => ({ value: '', key: 'all', text: t('security.any'), tag: n === undefined ? undefined : num(n) });
  const typeChoices = $derived<Choice<string>[]>([
    any(overview?.acls.count),
    ...TYPES.map((v) => ({ value: v, text: v, tag: overview?.acls.by_type[v] === undefined ? undefined : num(overview.acls.by_type[v]), off: overview ? !overview.acls.by_type[v] : false })),
  ]);
  const permissionChoices = $derived<Choice<string>[]>([any(), { value: 'allow', text: t('securityAcl.acl.allow') }, { value: 'deny', text: t('securityAcl.acl.deny'), tag: overview ? num(overview.acls.denies) : undefined }]);
  const operationChoices = $derived<Choice<string>[]>([any(), ...OPERATIONS.map((v) => ({ value: v, text: v, tag: overview?.acls.by_operation?.[v] === undefined ? undefined : num(overview.acls.by_operation[v]), off: overview?.acls.by_operation ? !overview.acls.by_operation[v] : false }))]);
  const modeChoices = $derived<Choice<string>[]>([
    { value: 'text', text: t('security.filter.contains') },
    { value: 'resource', text: t('security.filter.covers') },
  ]);
  const entityChoices = $derived<Choice<string>[]>([any(), ...ENTITIES.map((v) => ({ value: v, text: v }))]);
  const teamChoices = $derived<Choice<string>[]>([{ value: '', key: 'all', text: t('team.all') }, ...teams.map((v) => ({ value: v, text: v })), { value: '-', key: 'none', text: t('team.none') }]);
  const mechanismChoices = $derived<Choice<string>[]>([any(), ...['SCRAM-SHA-256', 'SCRAM-SHA-512'].map((v) => ({ value: v, text: v }))]);
  // The accounts that no ACL names need the ACLs to be read.
  const rightsChoices = $derived<Choice<string>[]>([any(), { value: '1', text: t('security.filter.noAcl'), off: overview?.acls.state !== 'ok', why: overview?.acls.state !== 'ok' ? t('security.filter.noAclOff') : undefined }]);
  // The machines an ACL is limited to: all of them up to eight; past that the first six, the one chosen, and a field for the others.
  const hostsAll = $derived(overview?.acls.hosts ?? []);
  const hostsTotal = $derived(overview?.acls.hosts_total ?? 0);
  const hostsMany = $derived(hostsTotal > 8);
  const hostChoices = $derived.by<Choice<string>[]>(() => {
    const named = hostsAll.filter((h) => h.host !== '*');
    const shown = hostsMany ? named.filter((h, i) => i < 6 || h.host === host) : named;
    return [
      { value: '', key: 'all', text: t('security.hostAny') },
      ...hostsAll.filter((h) => h.host === '*').map((h) => ({ value: '*', key: 'none', text: t('security.hostNone'), tag: num(h.count) })),
      ...shown.map((h) => ({ value: h.host, text: h.host, title: h.host, tag: num(h.count) })),
    ];
  });
  // A block and the field do not cumulate: one names the machine, the other a piece of its address.
  let hostTimer: ReturnType<typeof setTimeout> | undefined;
  function pickHost(v: string) {
    clearTimeout(hostTimer); // what was being typed would undo the click
    router.set({ host: v || null, host_text: null, offset: null });
  }
  function typeHost(e: Event) {
    clearTimeout(hostTimer);
    const v = (e.target as HTMLInputElement).value.trim();
    hostTimer = setTimeout(() => router.set({ host_text: v || null, host: null, offset: null }), 220);
  }
  $effect(() => () => clearTimeout(hostTimer));
  const pick = (param: string) => (v: string) => router.set({ [param]: v || null, offset: null });
  // The filters that no block of the panel shows, but the team, which stands in the title.
  const orphans = $derived([
    ...(tab === 'acls' && aclQuery.account ? [{ param: 'account', text: aclQuery.account }] : []),
    ...(tab === 'acls' && aclQuery.exact ? [{ param: 'exact', text: exactName(aclQuery.exact) }] : []),
    // A machine that no block shows, since no ACL is limited to it (any more), or to any: the address may still name one.
    ...(tab === 'acls' && host && (hostsTotal === 0 || !hostsAll.some((h) => h.host === host)) ? [{ param: 'host', text: host === '*' ? t('security.chip.hostNone') : t('security.chip.host', { host }) }] : []),
    ...(tab === 'acls' && hostsTotal === 0 && hostText ? [{ param: 'host_text', text: t('security.chip.host', { host: hostText }) }] : []),
  ]);

  const topicOrGroup = (a: { resource_type: string; pattern: string; name: string }) =>
    a.pattern === 'literal' && a.name !== '*' && (a.resource_type === 'topic' || a.resource_type === 'group')
      ? `${base}/${a.resource_type === 'topic' ? 't' : 'g'}/${enc(a.name)}`
      : null;

  // --- export ------------------------------------------------------------------------------
  // The whole of the part shown at its filters, read page by page. Security has no date: the
  // moment of the reading dates the file.
  const exportView = $derived(tab === 'users' ? 'users' : tab === 'quotas' ? 'quotas' : 'acls');
  const exportFilters = $derived<Record<string, unknown>>(
    tab === 'users' ? { q, mechanism: usersOrigin === 'password' ? mechanism : '', team, origin: usersOrigin === 'password' ? '' : usersOrigin, no_acl: noAcl && overview?.acls.state === 'ok' ? '1' : undefined } : tab === 'quotas' ? { type: entity, q, team } : { ...aclQuery },
  );
  const readPage = (v: string, f: Record<string, unknown>, limit: number, offset: number, s: AbortSignal): Promise<SecurityPage<unknown>> => {
    const str = (k: string) => (f[k] === undefined || f[k] === '' ? undefined : String(f[k]));
    if (v === 'users') return api.securityUsers(cluster, { q: str('q'), mechanism: str('mechanism'), team: str('team'), origin: str('origin') as AccountOrigin | undefined, no_acl: f.no_acl === '1' ? true : undefined, limit, offset }, s);
    if (v === 'quotas') return api.securityQuotas(cluster, { type: str('type'), q: str('q'), team: str('team'), limit, offset }, s);
    return api.securityACLs(cluster, { ...aclRead(f), limit, offset }, s);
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

  // The photo is dated by the reading, never by the moment of the click; none when no reading is known.
  const photo = () => {
    const r = router.route;
    const when = part?.at ?? 0;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };

  // --- what is changed ---------------------------------------------------------------------
  // Only the operator of a cluster that opened its security to changes is offered them.
  const act = $derived(clusters.changesSecurity(cluster));
  // The forms, the selection and the secret; the actions of the bar are read from it.
  let gestures = $state<Gestures>();
  const actions = $derived(gestures?.items() ?? []);

  // The account of the sheet open (`open=p:User:<name>`) on the Accounts part, when the accounts read hold it: its password is changed, it is removed.
  const listed = $derived(drawnUsers && users?.state === 'ok' ? reviewed(drawnCards(users), router.query.get('review') ?? '') : []);
  const allCards = $derived(tab === 'users' && everyUser?.state === 'ok' ? drawnCards(everyUser) : []);
  const asked = $derived(who.startsWith('User:') ? who.slice(5) : '');
  // While nothing is chosen, the drawing shows the detail of the first account to look at.
  const shownCard = $derived(tab !== 'users' ? undefined : asked ? (allCards.find((c) => c.name === asked) ?? listed.find((c) => c.name === asked)) : drawnUsers && open === null ? chosenCard(listed, '') : undefined);
  const openAccount = $derived(shownCard?.user ?? (tab === 'users' && asked ? (users?.items.find((u) => u.name === asked) ?? null) : null));
  // While nothing is chosen, the column shows the first quota of the page that has a limit without effect.
  const worstQuota = $derived(tab === 'quotas' && open === null ? quotaRows(quotas?.items ?? []).find((r) => r.idle) : undefined);
  const shownQuota = $derived(quotaOpen ?? (worstQuota ? keyOf(worstQuota.entity) : null));
  // The quota of the sheet open (`open=q:<entity>`), found in the whole of the quotas or in the page read.
  const openQuota = $derived(shownQuota === null ? null : ([...(allQuotas ?? []), ...(quotas?.items ?? [])].find((x) => keyOf(x.entity) === shownQuota) ?? null));
  const chooseQuota = (key: string) => router.set({ open: `q:${key}` }, false);
  const drawnQuotas = $derived(tab === 'quotas' && quotas?.state === 'ok');
  // The advice is about every quota, as the sentence is: the filters do not reach it.
  function quotaTodo(v: QuotaVerdict): NonNullable<Etat['conseils']> {
    const a = quotaAdvice(v, allQuotas);
    if (!a) return [];
    return [a.code === 'masked' ? { texte: '', suite: quotaAdvised } : { texte: t(`securityQuotas.todo.${a.code}` as Key), texteTestid: `security-advice-${a.code}` }];
  }

  // How the screen stands, the worst first: a silent source, no authorizer, ACLs that cannot be read.
  const standing = $derived(!overview ? null : poll.status === 'failed' ? 'mute' : overview.acls.state === 'no_authorizer' ? 'no_authorizer' : overview.acls.state === 'ok' ? 'ok' : 'unreadable');
  // The state and what to do: the worst of a silent source, no authorizer, ACLs that cannot be read, ACLs that are not followed.
  const etat = $derived.by<Etat | undefined>(() => {
    if (!overview) return undefined;
    const status = standing!;
    const noAcl = overview.acls.state === 'ok' && overview.users.state === 'ok' ? withoutAcl : null;
    const time = dateTime((part ?? overview.acls).at, true);
    const tracking = overview.acls.tracking.state;
    const conseils: NonNullable<Etat['conseils']> = [];
    if (status === 'mute') conseils.push({ texte: t('security.etat.muteAdvice', { time }), texteTestid: 'security-advice-mute' });
    if (status === 'no_authorizer') conseils.push({ texte: t('security.etat.noAuthorizerAdvice'), texteTestid: 'security-advice-no-authorizer' });
    if (status === 'unreadable') conseils.push({ texte: t('security.etat.unreadableAdvice'), texteTestid: 'security-advice-unreadable' });
    if (tracking === 'denied' || tracking === 'unsupported') {
      conseils.push({ texte: `${t('security.tracking.title')} ${t(`security.tracking.${tracking}` as Key)}`, texteTestid: `security-tracking-${tracking}`, testid: `security-tracking-${tracking}` });
    }
    if (noAcl) conseils.push({ texte: tn('security.etat.withoutAcl', noAcl), texteTestid: 'security-advice-without-acl', href: href(`${base}/security`, { tab: 'users', no_acl: '1' }), lien: t('security.etat.withoutAclLink'), testid: 'security-advice-without-acl-link' });
    if (!conseils.length) conseils.push({ texte: t('security.etat.calm'), texteTestid: 'security-advice-calm' });
    const untracked = tracking === 'denied' || tracking === 'unsupported';
    if (status === 'mute') return { niveau: 'mute', texte: t('security.etat.mute', { time }), conseils };
    if (status === 'no_authorizer') return { niveau: 'bad', texte: t('security.etat.noAuthorizer'), conseils };
    if (status === 'unreadable') return { niveau: 'warn', texte: t('security.etat.unreadable'), conseils };
    return { niveau: untracked ? 'warn' : 'ok', texte: untracked ? t('security.etat.untracked') : t('security.etat.ok'), conseils };
  });
  // The ACLs have their own line of figures when drawn; the pill of the header says their sentence in every view.
  const verdict = $derived(tab === 'acls' && rights ? aclVerdict(rights, poll.status === 'failed' || standing === 'mute') : null);
  const drawnAcls = $derived(tab === 'acls');
  // While nothing is chosen, the drawing by resource shows the detail of one of its rows.
  const fallbackRow = $derived(drawnAcls && mode === 'draw' && open === null && router.query.get('by') !== 'account' && !byTeam && rights?.state === 'ok' && rights.rows ? defaultRow((drawnFilters === '{}' ? rights : seen)?.rows) : undefined);
  // A filtered drawing may choose a row that the rights of the whole cut: it is read by name, as a click does.
  const defaultKey = $derived(unservedKey(fallbackRow, rights?.rows));
  const shownResource = $derived(resourceOpen ?? (fallbackRow ? `topic:${fallbackRow.pattern}:${fallbackRow.name}` : null));
  // The team of the column: the one asked, else the first that a ribbon touches.
  const shownTeam = $derived(byTeam && mode === 'draw' && teamsRead && teamsUsable(teamsRead) && teamsRead.topology ? chosenTeam(teamsRead, open) : '');
  const sheetOpen = $derived(whoOpen || settingsOpen || shownQuota !== null || shownResource !== null || !!shownCard || shownTeam !== '');
  // The account chosen on the ACLs: the one asked, else, drawn or listed by account, the one that reaches the most.
  const account = $derived.by(() => {
    if (tab !== 'acls' || rights?.state !== 'ok' || open === 'who' || settingsOpen || resourceOpen !== null ) return '';
    if (!who && router.query.get('by') !== 'account' && mode !== 'table') return '';
    // The same accounts as the drawing and the table list, so that the column tells the one drawn.
    const narrowed = drawnFilters !== '{}' && seen !== null;
    const from = narrowed ? seen! : rights;
    // The table does not list an account without an ACL: the column tells one that it does.
    return chosenAccount(mode === 'table' ? tableAccounts(from, narrowed).filter((a) => a.principal !== 'User:*') : listedAccounts(from, narrowed), who);
  });
  let one = $state.raw<SecurityAccess | null>(null);
  let oneStale = $state(false);
  let ownAcls = $state.raw<SecurityPage<ACL> | null>(null);
  // What it may do and its ACLs first; how much of it was used takes longer and comes after.
  $effect(() => {
    const [c, p] = [cluster, account];
    void rights?.at;
    const held = untrack(() => heldRights(one, oneOn, c, p));
    if (!held) {
      one = null;
      oneStale = false;
      ownAcls = null;
    }
    oneOn = c;
    if (!p) return;
    const stop = new AbortController();
    // The list of the ACLs comes with the first reading: one without the other is a failed reading.
    const ask = (touches?: 0) => {
      const read = api.securityAccess(c, { principal: p, touches }, stop.signal);
      if (touches !== 0) return read;
      return Promise.all([read, api.securityACLs(c, { account: p, limit: 500, offset: 0 }, stop.signal)]).then(([a, l]) => {
        ownAcls = l;
        return a;
      });
    };
    void readRights(ask, held, (a, stale) => ([one, oneStale] = [a, stale]), () => stop.signal.aborted);
    return () => stop.abort();
  });
  /** What to do about the sentence, in the words of the column; nothing is left unsaid as « nothing to do ». */
  function todoOf(v: Verdict): NonNullable<Etat['conseils']>[number] {
    const a = rights && aclAdvice(rights, v);
    if (!a) return { texte: t('securityAcl.todo.none'), texteTestid: 'security-advice-none' };
    const key = a.code === 'narrow' ? (v.code === 'reads_all' ? 'narrow_read' : 'narrow_write') : a.code === 'close' ? `close_${a.side}` : a.code;
    const texteTestid = a.code === 'nothing' ? 'security-advice-calm' : `security-advice-${a.code}`;
    // The object of the advice stands in bold: the sentence is then drawn by its own snippet.
    if (a.code === 'narrow' || a.code === 'close') return { texte: '', texteTestid, suite: aclAdvised };
    return { texte: t(`securityAcl.todo.${key}` as Key), texteTestid };
  }
  /** What to do about the drawing by team, from the figures it is drawn with. */
  function teamTodo(read: SecurityTeams): NonNullable<Etat['conseils']>[number] | null {
    const a = teamAdvice(read);
    const texteTestid = `security-advice-team-${a.kind}`;
    if (a.kind === 'declare') {
      const said = [tn('securityAcl.team.todo.declare', a.named, { n: num(a.named) }), a.hint ? t('securityAcl.team.todo.hint', { prefix: a.hint.prefix, n: num(a.hint.accounts), team: a.hint.team }) : ''].filter(Boolean).join(' ');
      return { texte: said, texteTestid, ...(session.info?.super && { href: href('/settings', { section: 'teams' }), voir: { name: t('securityAcl.team.todo.declareLink') }, testid: 'security-advice-team-settings' }) };
    }
    if (a.kind === 'no_team') {
      const name = a.principal ? accountName(a.principal) : '';
      return { texte: t('securityAcl.team.todo.noTeam', { name, team: a.team }), gras: [name], texteTestid };
    }
    if (a.kind === 'everyone') return { texte: t('securityAcl.team.todo.everyone', { team: a.team }), gras: [a.team], texteTestid };
    // Nothing by team to say: what the verdict says still stands (an account that writes everywhere, the topics left open).
    return null;
  }
  const advised = $derived.by(() => {
    const a = rights && verdict && aclAdvice(rights, verdict);
    if (!a || (a.code !== 'narrow' && a.code !== 'close')) return null;
    const strong = a.code === 'close' ? rowName(a.row) : a.principal === 'User:*' ? t('securityAcl.everyone') : accountName(a.principal);
    const key = a.code === 'close' ? `close_${a.side}` : verdict.code === 'reads_all' ? 'narrow_read' : 'narrow_write';
    return { testid: `security-advice-${a.code}`, parts: t(`securityAcl.todo.${key}` as Key, { name: '\u0000', row: '\u0000' }).split('\u0000'), strong };
  });
  const shared = $derived(sharedRights(rights ?? undefined));
  const accountsSaid = $derived(tab === 'users' && everyUser ? accountVerdict(everyUser, rights ?? undefined, poll.status === 'failed' || standing === 'mute', usersOrigin) : null);
  function accountTodo() {
    const a = accountAdvice(allCards, accountsSaid!, shared, everyUser?.summary?.never_elsewhere);
    if (a.code === 'never') {
      const card = allCards.find((c) => c.name === a.name);
      const name = card ? certLabels(allCards)(card).main : a.name;
      return { texte: neverAdvice(name, a.why), gras: [name], texteTestid: 'security-advice-never' };
    }
    const texte = a.code === 'weak' || a.code === 'never_elsewhere' ? tn(`securityAccounts.todo.${a.code}`, a.n, { n: num(a.n) }) : t(`securityAccounts.todo.${a.code}` as Key, { name: 'name' in a ? a.name : '', topic: ('topic' in a && a.topic) || '' });
    return { texte, texteTestid: a.code === 'calm' ? 'security-advice-calm' : `security-advice-${a.code}` };
  }
  const pill = $derived.by<Etat | undefined>(() => {
    if (accountsSaid && etat) {
      const kept = etat.conseils?.filter((c) => c.texteTestid !== 'security-advice-calm' && !(drawnUsers && c.texteTestid === 'security-advice-without-acl')) ?? [];
      const conseils = accountsSaid.code === 'unread' || accountsSaid.code.startsWith('none') ? kept : [accountTodo(), ...kept];
      return { niveau: accountsSaid.level === 'ok' && etat.niveau === 'warn' ? 'warn' : accountsSaid.level, texte: accountsSentence(accountsSaid), conseils };
    }
    // Accounts not there yet: nothing green borrowed from the ACLs.
    if (tab === 'users' && etat) return { niveau: 'mute', texte: accountsSentence({ level: 'mute', code: 'unread' }), conseils: [] };
    if (tab === 'quotas' && etat) {
      const v = quotaStand(quotas, poll.status === 'failed' || standing === 'mute');
      const kept = etat.conseils?.filter((c) => c.texteTestid !== 'security-advice-calm' && c.texteTestid !== 'security-advice-without-acl') ?? [];
      return { niveau: v.level, texte: quotasSentence(v), conseils: [...quotaTodo(v), ...kept] };
    }
    if (!verdict || !etat) return etat;
    // The drawing has one thing to do, what keeps it from being read and the tracking; the accounts without ACL are the Accounts part's.
    const kept = etat.conseils?.filter((c) => c.texteTestid !== 'security-advice-calm' && !(drawnAcls && c.texteTestid === 'security-advice-without-acl')) ?? [];
    const first = (byTeam && mode === 'draw' && teamsRead && teamsUsable(teamsRead) && teamsRead.topology ? teamTodo(teamsRead) : null) ?? todoOf(verdict);
    const conseils = verdict.code === 'unread' || (verdict.code === 'no_authorizer' && kept.length) ? kept : [first, ...kept.filter((c) => c.texteTestid !== 'security-advice-no-authorizer')];
    const niveau = verdict.level === 'ok' && etat.niveau === 'warn' ? 'warn' : verdict.level;
    // The pill of the header says the level; the sentence is the line of figures'.
    return { niveau, texte: aclSentence(verdict), ...(niveau === 'warn' && { court: t('frame.state.warn'), bulle: aclSentence(verdict) }), conseils };
  });
  /** Where the form of an annotation opens. */
  let noteHost = $state<HTMLElement>();
  const part = $derived(tab === 'users' ? overview?.users : tab === 'quotas' ? overview?.quotas : overview?.acls);
  // The help of the header, with when the part in view was read.
  const said = $derived([t('pagehelp.security'), tab === 'users' ? t('security.users.help') : '', overview ? t('security.now', { date: dateTime((drawnAcls && rights ? rights : (part ?? overview.acls)).at, true) }) : ''].filter(Boolean).join(' '));
</script>

<!-- Escape lets go of what was chosen, then of what the drawing was narrowed to. -->
<svelte:window onkeydown={secPick.escape} />

{#snippet stale(old: boolean)}
  {#if old}<p class="muted">{t('security.access.stale')}</p>{/if}
{/snippet}

{#snippet sheet()}
  {#if shownTeam !== '' && teamsRead && !account && !settingsOpen && resourceOpen === null}
    <TeamDetail teams={teamsRead} chosen={shownTeam} {base} filtered={drawnFilters !== '{}'} />
  {:else if account}
    {@render stale(oneStale)}
    <AclAccount principal={account} {rights} access={one} acls={ownAcls?.items ?? []} total={ownAcls?.total ?? 0} ticked={gestures?.selection() ?? []} {base} {act} {teamHref} onremove={(list) => gestures?.remove(list)} oncreate={() => gestures?.create(account)} oncopy={() => gestures?.copyRights(account)} />
  {:else if settingsOpen && overview}
    <Detail {cluster} id="settings" {rights} access={null} {overview} {base} {act} onchange={() => poll.reload()} />
  {:else if shownResource !== null && overview}
    <Detail {cluster} id={shownResource} {rights} access={resAccess} {overview} {base} {act} />
  {:else if shownQuota !== null}
    <QuotaDetail quota={openQuota} id={shownQuota} {base} {act} onchange={() => gestures?.changeQuota()} onremove={() => gestures?.removeQuota()} />
  {:else if shownCard}
    <AccountDetail card={shownCard} {shared} {cluster} {base} {act} origin={usersOrigin} listeners={(everyUser?.listeners ?? []).filter((l) => l.auth === 'certificate')} onremoveacls={(list) => gestures?.remove(list)} onchange={(m) => gestures?.changeSecret(m)} onremove={() => gestures?.removeAccount()} oncopy={() => { const to = givenInstead(shownCard.user); gestures?.copyRights(`User:${shownCard.name}`, to && `User:${to}`); }} ontry={usersOrigin === 'certificate' ? () => gestures?.tryCertificate(shownCard.name) : undefined} declared={!!everyUser?.declared?.super_users} />
  {:else}
  {@render stale(accessStale)}
  <PrincipalSheet principal={who} {access} {base} {teamHref} {topicOrGroup} onchoose={choose} />
  {/if}
{/snippet}

{#snippet aclFilters()}
    <FilterLine compact groupes={[]} actifs={[]} onchange={() => {}}>
    <div class="filters" data-testid="security-filters">
    <input type="search" placeholder={t('security.filter.principal')} aria-label={t('security.filter.principal')} value={principal} oninput={search('principal')} data-testid="security-principal-filter" />
    <input type="search" placeholder={t('security.filter.name')} aria-label={t('security.filter.name')} value={name} oninput={search('name')} data-testid="security-name-filter" />
    <Blocks label={t('security.filter.type')} choices={typeChoices} value={type} onchange={pick('type')} name="security-type" />
    <Blocks label={t('security.filter.permission')} choices={permissionChoices} value={permission} onchange={pick('permission')} name="security-permission" />
    <Blocks label={t('security.filter.operation')} choices={operationChoices} value={operation} onchange={pick('operation')} name="security-operation" />
    {#if hostsTotal > 0}
      <div class="hosts" data-testid="security-host-box">
        <Blocks label={t('security.filter.host')} choices={hostChoices} value={hostText && !host ? null : host} onchange={pickHost} name="security-host" />
        {#if hostsMany || hostText}<input type="search" placeholder={tn('security.filter.hostMore', hostsTotal, { n: num(hostsTotal) })} aria-label={tn('security.filter.hostMore', hostsTotal, { n: num(hostsTotal) })} value={hostText} oninput={typeHost} data-testid="security-host-filter" />{/if}
      </div>
    {/if}
    {#if teams.length}<Blocks label={t('team.label')} choices={teamChoices} value={team} onchange={pick('team')} name="security-team" />{/if}
    <div class="searches">
      <Blocks label={t('security.filter.mode')} choices={modeChoices} value={covers ? 'resource' : 'text'} onchange={(v) => router.set({ match: v === 'resource' ? 'resource' : null, offset: null })} name="security-mode" note={covers ? t('security.filter.coversHelp') : undefined} />
    </div>
    </div>
  </FilterLine>
  <FilterChips items={orphans} prefix="security" count={false} />
{/snippet}

<!-- The one field of the drawing, at the head of its card, beside what else filters it. -->
{#snippet aclFind()}
  <div class="find">
    {#each Object.entries(aclQuery).filter(([k, v]) => v !== undefined && k !== 'q' && k !== 'match' && k !== 'team' && !(resourceCritere && (k === 'name' || k === 'type'))) as [k, v] (k)}
      <button type="button" class="chip" onclick={() => router.set({ [k]: null, ...(k === 'name' && { match: null }), ...(k === 'exact' && { type: null }) }, false)} data-testid="security-find-chip">{k === 'operation' ? t(`securityAcl.op.${v}` as Key) : k === 'everyone' ? t('securityAcl.everyone') : k === 'permission' ? t(`securityAcl.acl.${v}` as Key) : k === 'host' ? (v === '*' ? t('security.chip.hostNone') : t('security.chip.host', { host: String(v) })) : k === 'host_text' ? t('security.chip.host', { host: String(v) }) : k === 'exact' ? exactName(String(v)) : v} ✕</button>
    {/each}
    <input type="search" placeholder={t('securityAcl.find.label')} aria-label={t('securityAcl.find.label')} value={q} oninput={search('q')} data-testid="security-find" />
  </div>
{/snippet}

{#snippet aclTable()}
  <Table {cluster} {base} query={aclQuery} at={rights?.at} total={overview?.acls.count ?? 0} {rights} chosen={account} {act} selection={gestures?.selection() ?? []} {teamHref} {topicOrGroup} ontick={(a) => gestures?.tick(a)} ontickAll={(list) => gestures?.tickAll(list)} onremove={() => gestures?.remove()}>
    {#snippet filters()}
      {@render aclFilters()}
    {/snippet}
  </Table>
{/snippet}

{#snippet quotaTable()}
  <QuotaTable quotas={quotas?.items ?? []} chosen={shownQuota ?? ''} onchoose={chooseQuota} />
{/snippet}

{#snippet accountFilters()}
  <div class="filters" data-testid="security-filters">
          {#if usersOrigin === 'password'}<Blocks label={t('security.filter.mechanism')} choices={mechanismChoices} value={mechanism} onchange={pick('mechanism')} name="security-mechanism" />{/if}
          {#if teams.length}<Blocks label={t('team.label')} choices={teamChoices} value={team} onchange={pick('team')} name="security-team" />{/if}
          <Blocks label={t('security.filter.rights')} choices={rightsChoices} value={noAcl ? '1' : ''} onchange={pick('no_acl')} name="security-rights" note={overview?.acls.state === 'ok' && noAcl && users?.wildcard_acls ? t('security.filter.noAclEveryone', { n: users.wildcard_acls }) : undefined} />
        </div>
{/snippet}

{#snippet panes()}
  <PanelTabs
    items={TABS.map((v) => {
      const part = overview?.[v];
      // The accounts by certificate count with the others; those of an unknown origin do not.
      const more = v === 'users' ? (overview?.users.certificate ?? 0) : 0;
      return { id: v, titre: t(`security.tab.${v}` as Key), href: tabHref(v), n: part && part.state === 'ok' ? part.count + more : undefined, testid: `security-tab-${v}` };
    })}
    courant={tab}
  />
{/snippet}

<Screen id={screenId} criteres={securityCriteres(router.query, tab)} {fil} etat={pill} tient={drawnAcls || drawnUsers || (drawnQuotas && mode === 'draw')} aide={said} volets={panes} actions={overview ? bar : undefined} pied={overview ? foot : undefined} droite={overview && (sheetOpen || account) ? sheet : undefined} conseilsEnTete={drawnAcls || drawnUsers || drawnQuotas}>
{@render banners?.()}
<div bind:this={noteHost} class="notes"></div>
<Gestures bind:this={gestures} {cluster} {tab} origin={usersOrigin} tryable={!everyUser?.listeners?.length || everyUser.listeners.some((l) => l.auth === 'certificate' || l.state === 'unknown')} ready={overview !== null} {openAccount} {openQuota} quotas={allQuotas} {rights} />

<!-- With the form of a gesture open the screen no longer holds: the form stands above the part, and the page scrolls. -->
{#if poll.status === 'failed' && overview}
  <div class="banner warn stale" role="status" data-testid="security-stale">
    <span>{t('security.stale', { time: dateTime((part ?? overview.acls).at, true) })}</span>
    <button type="button" onclick={() => poll.reload()} data-testid="security-retry">{t('security.retry')}</button>
  </div>
{/if}
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="part" onclick={(e) => (e.target as Element).closest('svg.draw') && secPick.outside(e)}>
{#if poll.status === 'failed' && !overview}
  <div class="state panel"><strong>{t('common.error', { msg: poll.message })}</strong> <button type="button" onclick={() => poll.reload()} data-testid="security-retry">{t('security.retry')}</button></div>
{:else if !overview}
  <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
{:else if tab === 'acls'}
  {#if part}<SecurityState state={part.state} message={part.message} />{/if}
  {#if rights && verdict}
    <Acl {byTeam} teamCount={teams.length} teams={teamsRead} {rights} {verdict} {base} report={one?.principal ?? null} table={mode === 'table' ? aclTable : undefined} onview={showView} oncreate={act ? () => gestures?.create() : undefined} onwho={() => router.set({ open: 'who', by: 'account' }, false)} find={aclFind} drawn={drawnFilters === '{}' ? undefined : (seen ?? undefined)} filtered={drawnFilters !== '{}' && seen !== null} onclear={clearFilters} />
  {:else}
    <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
  {/if}
{:else if drawnUsers}
  {#if part}<SecurityState state={part.state} message={part.message} />{/if}
  {#if everyUser && users && accountsSaid}
    {#if everyUser.state === 'ok' && (part?.state === 'ok' || usersOrigin !== 'password')}
      <Accounts users={everyUser} origin={usersOrigin} onorigin={(o) => router.set({ origin: o === 'password' ? null : o, review: null, mechanism: null, offset: null }, false)} cards={listed} total={users.total} verdict={accountsSaid} {shared} chosen={shownCard?.name ?? ''} {base} table={mode === 'table'} scramRead={overview?.users.state === 'ok'} onview={showView}>
        {#snippet filters()}
          <div class="narrow">
            <FilterLine compact groupes={[]} actifs={[]} onchange={() => {}} libre={{ titre: t('security.users.search'), valeur: q, onchange: (v) => typed('q', v), testid: 'security-user-filter' }}>{@render accountFilters()}</FilterLine>
          </div>
          <FilterChips items={orphans} prefix="security" count={false} />
        {/snippet}
      </Accounts>
    {/if}
  {:else}
    <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
  {/if}
{:else if tab === 'quotas'}
  {#if part}<SecurityState state={part.state} message={part.message} />{/if}
  {#if quotas?.state === 'ok' && part?.state === 'ok'}
    <Ladder page={quotas} narrowed={!!team} mute={poll.status === 'failed' || standing === 'mute'} chosen={shownQuota ?? ''} onchoose={chooseQuota} table={mode === 'table' ? quotaTable : undefined} onview={showView} onpose={act ? () => gestures?.poseQuota() : undefined}>
      {#snippet filters()}
        <FilterLine compact groupes={[]} actifs={[]} onchange={() => {}} libre={{ titre: t('security.quotas.search'), valeur: q, onchange: (v) => typed('q', v), testid: 'security-quota-filter' }}>
          <div class="filters" data-testid="security-filters">
            <Blocks label={t('security.quotas.type')} choices={entityChoices} value={entity} onchange={pick('entity')} name="security-entity" />
            {#if teams.length}<Blocks label={t('team.label')} choices={teamChoices} value={team} onchange={pick('team')} name="security-team" />{/if}
          </div>
        </FilterLine>
        <FilterChips items={orphans} prefix="security" count={false} />
      {/snippet}
    </Ladder>
  {:else if !quotas}
    <div class="state panel"><p class="muted loading">{t('common.loading')}</p></div>
  {/if}
{/if}
</div>

</Screen>

{#snippet bar()}
  <ActionBar items={actions}>
    {#if act}
      {#if tab === 'acls'}<div class="groupe" data-testid="security-acl-actions"></div>{:else if tab === 'users'}<div class="groupe" data-testid="security-user-actions"></div>{:else if tab === 'quotas'}<div class="groupe" data-testid="security-quota-actions"></div>{/if}
    {/if}
  </ActionBar>
{/snippet}

{#snippet aclAdvised()}
  {#if advised}
    <p class="advised" data-testid={advised.testid}>{#each advised.parts as part, i (i)}{#if i}<strong>{advised.strong}</strong>{/if}{part}{/each}</p>
  {/if}
{/snippet}

{#snippet quotaAdvised()}
  {@const a = quotaAdvice(quotaStand(quotas), allQuotas)}
  {#if a?.code === 'masked'}
    <p class="advised" data-testid="security-advice-masked">{#each t('securityQuotas.todo.masked', { name: whoSaid(a.row.entity) }).split('**') as part, i (i)}{#if i % 2}<strong>{part}</strong>{:else}{part}{/if}{/each}</p>
  {/if}
{/snippet}

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="security-photo" />{/if}
  <ObjectActs {cluster} object={{ kind: 'cluster', name: cluster }} host={noteHost} />
  <ExportButton {cluster} view={exportView} title={t('export.title.list')} at={undefined} filters={exportFilters} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={tab === 'users' && router.query.get('review') ? `${t('export.what.list')} ${t('securityAcl.export.noReview')}` : t('export.what.list')} />
{/snippet}

<style>
  /* Alone in its advice: the margins of a paragraph would set it apart from its title. */
  .advised {
    margin: 0;
  }
  .part {
    display: contents;
  }
  @media (min-width: 1101px) and (min-height: 700px) {
    /* The part is the last box of the screen: its own last one, the card, takes the height that is left. */
    :global(:where(:root):not([data-page-gesture]) .contenu) .part {
      display: flex;
      flex-direction: column;
      gap: var(--s2);
    }
    .part > :global(*) {
      flex: none;
    }
    .part > :global(:last-child) {
      flex: 1;
      min-height: 0;
    }
  }
  /* The page or the box that could not be read: its words keep off the border. */
  .state {
    padding: var(--s2) var(--s3);
  }
  .notes:empty {
    display: none;
  }
  .stale {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .find {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
  }
  .narrow {
    width: 15rem;
    max-width: 100%;
    margin-left: auto;
  }
  .chip {
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    padding: var(--s1) var(--s2);
    cursor: pointer;
  }
  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s2) var(--s4);
    margin: var(--s2) 0;
  }
  .hosts {
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  .searches {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: var(--s1) var(--s3);
  }
  .groupe {
    display: contents;
  }
</style>
