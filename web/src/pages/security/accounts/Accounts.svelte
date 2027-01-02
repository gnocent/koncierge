<script lang="ts">
  // The accounts of a cluster, one block of them at a time (SCRAM passwords, names that the listeners take from certificates, names of an unknown
  // origin): what they come to in a line, then each account between what it reads and what it writes, what is to look at first. Beside a
  // certificate stands a box for each listener that asks for one, drawn from what the server says of what that listener gives. It names what the
  // server says; rights that were not read are never told as none.
  import type { Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur, type Verdict as Said } from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import type { AccountOrigin, SecurityUsers } from '../../../lib/api/security';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { num, dayDate } from '../../../lib/format';
  import { TINTS, tint, type Tint } from '../../../lib/groupDraw';
  import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { rowName } from '../acl/model';
  import Mark from '../Mark.svelte';
  import Pill from '../Pill.svelte';
  import Crowd from './Crowd.svelte';
  import Table from './Table.svelte';
  import { accountFigures, accountZones, certLabels, fromQuotas, originAxes, steps, type AccountCard, type Ends, type Figure, type Verdict, type Shared } from './model';
  import { accountsReasons, accountsSentence, endSaid, listenerCell, listenerSaid, neverServes, unknownWhy } from './say';

  let {
    users,
    origin = 'password',
    onorigin = () => {},
    cards,
    total,
    verdict,
    shared,
    chosen,
    base,
    filters,
    table = false,
    scramRead = true,
    onview,
  }: {
    /** Every account, whatever the filters. */
    users: SecurityUsers;
    /** The block of accounts shown, and the switch to another. */
    origin?: AccountOrigin;
    onorigin?: (o: AccountOrigin) => void;
    /** Those the filters keep, and how many the server counts for them. */
    cards: AccountCard[];
    total: number;
    verdict: Verdict;
    shared: Shared;
    chosen: string;
    base: string;
    filters: Snippet;
    table?: boolean;
    /** The accounts with a password are read: without them, « by password » is not « none ». */
    scramRead?: boolean;
    onview: (id: string) => void;
  } = $props();

  // More accounts than this are too many for a name each.
  const MOST = 40;
  const review = $derived(router.query.get('review') ?? '');
  const zones = $derived(accountZones(cards));
  // The list narrowed to a team, the figures are still those of the cluster: they say so.
  const empty = $derived(verdict.code.startsWith('none'));
  // The names never given are the first figure: the sentence takes its place, in the words of a figure.
  const nom = $derived(verdict.code === 'never' ? tn('securityAccounts.fig.never' as PluralKey, verdict.n ?? 0, { n: num(verdict.n) }) : accountsSentence(verdict));
  const figures = $derived(accountFigures(users, origin, scramRead).filter((f) => f.id !== 'never' || (verdict.code !== 'never' && verdict.code !== 'unjudged')));
  const said = $derived<Said>({ niveau: verdict.level, nom, ...(router.query.get('team') ? { texte: t('again.cluster'), bulle: accountsReasons(verdict) || undefined } : { texte: accountsReasons(verdict) }) });

  const here = (more: Record<string, string | undefined>) => href(`${base}/security`, { ...Object.fromEntries(router.query), open: undefined, ...more });
  function figure(f: Figure): Indicateur {
    const n = num(f.n ?? 0);
    if (f.id === 'never') {
      return {
        id: f.id,
        valeur: f.n ? tn('securityAccounts.fig.never' as PluralKey, f.n, { n }) : t(f.n === undefined ? 'securityAccounts.verdict.unjudged' : 'securityAccounts.fig.noNever'),
        libelle: f.n ? neverServes(f.n, f.acls ?? 0) : '',
        niveau: f.n ? 'warn' : undefined,
        href: f.n ? here({ review: 'never' }) : undefined,
        testid: 'security-ind-never',
      };
    }
    if (f.id === 'certs' || f.id === 'unknown') return { id: f.id, valeur: tn('securityAccounts.fig.count' as PluralKey, f.n ?? 0, { n }), libelle: t(f.id === 'certs' ? 'securityAccounts.fig.byCertificate' : 'securityAccounts.fig.unknownLabel'), testid: `security-ind-${f.id}` };
    if (f.id === 'listeners' && f.n === undefined) return { id: f.id, valeur: t('securityAccounts.fig.listenersUnknown'), libelle: '', testid: 'security-ind-listeners' };
    if (f.id === 'listeners') return { id: f.id, valeur: tn('securityAccounts.fig.listeners' as PluralKey, f.n ?? 0, { n }), libelle: tn('securityAccounts.fig.listenersLabel' as PluralKey, f.n ?? 0, { n }), testid: 'security-ind-listeners' };
    if (f.id === 'passwords') return { id: f.id, valeur: f.n === undefined ? t('securityAccounts.end.unread') : f.n ? tn('securityAccounts.fig.count' as PluralKey, f.n, { n }) : t('securityAccounts.fig.passwordsNone'), libelle: t('securityAccounts.fig.byPassword'), href: f.n ? here({ origin: undefined, review: undefined }) : undefined, testid: 'security-ind-passwords' };
    if (f.id === 'accounts') return { id: f.id, valeur: tn('securityAccounts.fig.count' as PluralKey, f.n ?? 0, { n }), libelle: t('securityAccounts.fig.accounts'), testid: 'security-ind-accounts' };
    if (f.id === 'weak') return { id: f.id, valeur: f.n ? t('securityAccounts.fig.weak', { n }) : t('securityAccounts.fig.noWeak'), libelle: t('securityAccounts.fig.weakLabel'), niveau: f.n ? 'warn' : undefined, href: f.n ? here({ review: 'weak' }) : undefined, testid: 'security-ind-weak' };
    if (f.id === 'sha256') return { id: f.id, valeur: t('securityAccounts.fig.sha256', { n }), libelle: t('securityAccounts.fig.only512', { n: num(f.only512 ?? 0) }), href: f.n ? here({ mechanism: 'SCRAM-SHA-256' }) : undefined, testid: 'security-ind-sha256' };
    return {
      id: f.id,
      valeur: f.n === undefined ? t('securityAccounts.fig.supersUnknown') : tn('securityAccounts.fig.supers' as PluralKey, f.n, { n }),
      libelle: f.n === undefined ? '' : f.declared ? t('securityAccounts.fig.supersDeclared', { date: dayDate(f.declared) }) : t('securityAccounts.fig.supersLabel'),
      href: here({ open: 'settings' }),
      ...(f.n === undefined ? { testid: 'security-supers-unknown' } : { testid: 'security-supers' }),
    };
  }

  // The block of certificates: a column for each listener that asks for one, four at the most (the others are said, and told in the column of the right).
  const cert = $derived(origin === 'certificate');
  const COLS = 4;
  const listeners = $derived(cert ? (users.listeners ?? []).filter((l) => l.auth === 'certificate') : []);
  const shownListeners = $derived(listeners.slice(0, COLS));
  const moreListeners = $derived(listeners.length - shownListeners.length);
  const axes = $derived(originAxes(users.origins).map((o) => ({ value: o, text: t(`securityAccounts.origin.${o}` as Key), tag: num(users.origins?.[o] ?? 0) })));
  // A name by its CN, and its OU beside; the whole name when two accounts would read alike.
  const certName = $derived(certLabels(cards));

  const FONT = '700 13px sans-serif';
  // Tight enough for the accounts of a mid-sized cluster to hold in the card on a laptop.
  const TOP = 28;
  const HEAD = 19;
  const GAP = 1;
  const ROW = 19;
  /** The least width of a name beside its OU. */
  const NAME = 72;
  const minHeight = $derived(TOP + 4 + zones.length * (HEAD + GAP) + cards.length * ROW);

  const rowsOf = (e: Ends) => (e.state === 'rows' ? e.rows.map(rowName) : []);
  function end(c: AccountCard, side: 'reads' | 'writes'): { text: string; tint: Tint; ghost?: boolean; bare?: boolean; more?: number; bubble?: string } {
    const e = c[side];
    // Beside the certificates, the dashes are for a right that serves nothing: a side that is empty, or not read, is bare.
    const bare = cert && (!c.user.never || !c.user.acl_count);
    if (e.state === 'all') return { text: t('securityAccounts.end.all'), tint: 'plain', ghost: !!c.user.never };
    if (e.state === 'unread') return { text: t('securityAccounts.end.unread'), tint: 'plain', ghost: true, bare };
    if (e.state === 'rows') {
      const more = e.rows.length - 1 + e.more;
      // The rights of a name that no listener gives serve nothing: dashed, no colour.
      return { text: rowName(e.rows[0]), tint: side === 'reads' ? 'read' : 'produced', ghost: !!c.user.never, more, bubble: rowsOf(e).join(', ') };
    }
    const text = endSaid(c.user, 'none', side);
    if (side === 'writes' && c.user.admin) return { text, tint: 'plain', ghost: !!c.user.never };
    return { text, tint: 'plain', ghost: true, bare };
  }
  const bubble = (c: AccountCard) =>
    [
      c.name,
      c.user.mechanisms.map((m) => `${m.mechanism}, ${num(m.iterations)}`).join(' ; '),
      unknownWhy(c.user),
      c.tag ? t(`securityAccounts.tag.${c.tag}` as Key) : '',
      c.gone ?? '',
      c.user.acl_count === undefined ? '' : tn('security.accounts.acls', c.user.acl_count),
      c.user.team ?? t('security.accounts.noTeam'),
    ]
      .filter(Boolean)
      .join('\n');
  // The long tag is said whole in the bubble of the account.
  const tagText = (c: AccountCard) => (c.tag === 'maybe_super' ? t('securityAccounts.tag.no_acl') : c.tag ? t(`securityAccounts.tag.${c.tag}` as Key) : '');

  const show = (name: string) => router.set({ open: `p:User:${name}` }, false);
  const key = (e: KeyboardEvent, name: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    show(name);
  };
  const unsure = $derived(cards.some((c) => shownListeners.some((l) => listenerCell(c.user, l.name).state === 'partial')));
  const legend = $derived([
    { signe: reads, texte: t('securityAccounts.sign.read') },
    { signe: writes, texte: t('securityAccounts.sign.write') },
    ...(origin === 'password' ? [{ signe: weakSign, texte: t('securityAccounts.sign.iterations') }] : []),
    ...(cert
      ? [
          { signe: gives, texte: t('securityAccounts.sign.gives') },
          { signe: never, texte: t('securityAccounts.sign.never') },
          ...(unsure ? [{ signe: weakSign, texte: t('securityAccounts.sign.unsure') }] : []),
          { signe: idle, texte: t('securityAccounts.sign.idle') },
        ]
      : []),
  ]);
</script>

{#snippet reads()}<Sign kind="chip" tint="read" />{/snippet}
{#snippet writes()}<Sign kind="chip" tint="produced" />{/snippet}
{#snippet weakSign()}<Sign kind="chip" tint="warn" />{/snippet}
{#snippet gives()}<Sign kind="chip" tint="ok" />{/snippet}
{#snippet never()}<Sign kind="chip" tint="bad" />{/snippet}
{#snippet idle()}<Sign kind="frame" dashed />{/snippet}

{#snippet side(c: AccountCard, which: 'reads' | 'writes', x: number, w: number, y: number, h: number, from: number, to: number)}
  {@const e = end(c, which)}
  <!-- « nothing » is drawn for an account that has neither: an empty side of another is left empty. -->
  {#if c[which].state !== 'none' || (which === 'writes' && c.user.admin) || end(c, which === 'reads' ? 'writes' : 'reads').text === e.text}
  <g data-testid="account-{which}" data-state={c[which].state} data-idle={c.user.never ? 'true' : undefined} use:tip={e.ghost ? e.bubble : undefined}>
    {#if e.ghost}
      {#if !e.bare}
        <path class="ghost" d="M{from} {y}H{to}" />
        <rect class="ghost box" {x} y={y - h / 2} width={w} height={h} rx="5" />
      {/if}
      <text class="m" x={x + 9} y={y + 4.5}>{fitMiddle(e.text, w - 18 - (e.more ? 34 : 0), FONT)}{e.more ? ` +${num(e.more)}` : ''}</text>
    {:else}
      <rect x={from} y={y - (h - 10) / 2} width={to - from} height={h - 10} fill={tint(e.tint, 'flow')} />
      <Pill {x} {y} {w} {h} text={e.text} tint={e.tint} note={e.more ? `+${num(e.more)}` : undefined} bubble={e.bubble} />
    {/if}
  </g>
  {/if}
{/snippet}

{#snippet drawing(w: number, h: number)}
  {@const sw = w > 1300 ? 310 : w < 1000 ? 196 : 238}
  {@const gap = w > 1300 ? 90 : w < 1000 ? 34 : 52}
  {@const m0 = 14 + sw + gap}
  {@const m1 = w - m0}
  {@const xIt = m1 - (w < 1000 ? 108 : 136)}
  <!-- A column is as wide as its longest label, up to 120, while the name of the account and its OU keep their room; from three listeners on, a mark and
       its air are enough: the name comes first. -->
  {@const base = shownListeners.length > 2 ? 44 : w < 1000 ? 56 : w > 1300 ? 96 : 80}
  {@const need = Math.max(base, ...shownListeners.map((l) => Math.ceil(textWidth(l.name, FONT)) + 10))}
  {@const nameNeed = cert ? Math.min(240, Math.max(0, ...cards.map((c) => { const b = certName(c); return textWidth(b.main, FONT) + (b.ou ? Math.min(110, textWidth(b.ou, FONT)) + 12 : 0); }))) + 60 : 0}
  {@const spare = Math.floor((m1 - 14 - (moreListeners ? 34 : 0) - m0 - nameNeed) / Math.max(1, shownListeners.length))}
  {@const colW = Math.max(base, Math.min(120, need, spare))}
  {@const xCols = m1 - 14 - (moreListeners ? 34 : 0) - shownListeners.length * colW}
  {@const xEnd = origin === 'password' ? xIt : cert ? xCols : m1 - 14}
  {@const pitch = Math.max(ROW, Math.min(38, (h - TOP - 4 - zones.length * (HEAD + GAP)) / Math.max(1, cards.length)))}
  {@const ph = Math.min(24, pitch - 2)}
  <text class="m" x="14" y="17">{t('securityAccounts.head.reads')}</text>
  <text class="m" x={m0} y="17" use:tip={origin === 'password' ? t('securityAccounts.secret') : undefined}>{t(cert ? 'securityAccounts.head.certificate' : 'securityAccounts.head.account')}</text>
  {#if origin === 'password'}<text class="m" x={xIt} y="17">{t('securityAccounts.head.iterations')}</text>{/if}
  {#each shownListeners as l, i (l.name)}
    <g use:tip={listenerSaid(l)} data-testid="account-listener" data-listener={l.name}>
      <text class="m" x={xCols + (i + 0.5) * colW} y="17" text-anchor="middle">{fitMiddle(l.name, colW - 6, FONT)}</text>
      {#if l.inter}<text class="m s" x={xCols + (i + 0.5) * colW} y="28" text-anchor="middle">{fitMiddle(t('securityAccounts.listener.inter'), colW - 4, FONT)}</text>{/if}
    </g>
  {/each}
  {#if moreListeners}<text class="m" x={xCols + shownListeners.length * colW + 4} y="17" use:tip={listeners.slice(COLS).map((l) => l.name).join(', ')} data-testid="account-listeners-more">+ {num(moreListeners)}</text>{/if}
  <text class="m" x={w - 14 - sw} y="17">{t('securityAccounts.head.writes')}</text>
  {#each zones as z, i (z.zone)}
    {@const y = TOP + zones.slice(0, i).reduce((s, p) => s + HEAD + GAP + p.accounts.length * pitch, 0)}
    <text x={m0 + 14} y={y + 14} data-testid="account-zone" data-zone={z.zone}><tspan class="b" class:warn={z.zone === 'review' || z.zone === 'weak'}>{t(`securityAccounts.zone.${z.zone}` as Key)}</tspan><tspan class="m" dx="10">{num(z.accounts.length)}</tspan></text>
    {#each z.accounts as c, j (c.name)}
      {@const cy = y + HEAD + j * pitch + pitch / 2}
      {@const weak = !!c.user.weak?.length}
      {@const label = cert ? certName(c) : { main: c.name, ou: undefined }}
      <!-- The name first: what would leave it less than NAME, its tag or its OU, is in the bubble alone. -->
      {@const least = Math.min(NAME, textWidth(label.main, FONT))}
      {@const fits = (text: string, across: number) => (text && across - textWidth(text, FONT) - 12 >= least ? text : '')}
      {@const tag = fits(cert && c.tag === 'never' ? '' : tagText(c), xEnd - m0 - 50)}
      {@const free = xEnd - m0 - 50 - (tag ? textWidth(tag, FONT) + 12 : 0)}
      {@const ou = fits(label.ou ? fitMiddle(label.ou, 110, FONT) : '', free)}
      {@const room = Math.max(24, free - (ou ? textWidth(ou, FONT) + 12 : 0))}
      {@const shownName = fitMiddle(label.main, room, FONT)}
      {@render side(c, 'reads', 14, sw, cy, ph, 14 + sw, m0 + 8)}
      {@render side(c, 'writes', w - 14 - sw, sw, cy, ph, m1 - 8, w - 14 - sw)}
      <g class="pick" role="button" tabindex="0" aria-label={c.name} aria-pressed={c.name === chosen} onclick={() => show(c.name)} onkeydown={(e) => key(e, c.name)} use:tip={bubble(c)} data-testid="account-card" data-user={c.name}>
        <rect class="row" class:flag={z.zone === 'review'} class:on={c.name === chosen} x={m0 + 8} y={cy - ph / 2} width={m1 - m0 - 16} height={ph} rx="6" />
        <DrawPicto name={c.user.super_user ? 'shield' : 'person'} x={m0 + 13} y={cy - 8} size={16} />
        <text class="b" x={m0 + 34} y={cy + 4.5} data-testid="account-card-name">{shownName}</text>
        {#if ou}<text class="m" x={m0 + 34 + textWidth(shownName, FONT) + 10} y={cy + 4.5} data-testid="account-card-ou">{ou}</text>{/if}
        {#if tag}<text class={c.zone === 'review' ? 'b warn' : 'm'} x={xEnd - 10} y={cy + 4.5} text-anchor="end" data-testid="account-card-tag">{tag}</text>{/if}
        {#if origin === 'password'}
          {#each [1, 2, 3] as k (k)}
            {@const lit = steps(c.iterations) >= k}
            <rect class:off={!lit} x={xIt + (k - 1) * 17} y={cy - 4} width="15" height="8" rx="2" fill={lit ? tint(weak ? 'warn' : 'ok', 'chip') : undefined} stroke={lit ? TINTS[weak ? 'warn' : 'ok'] : undefined} />
          {/each}
          <text class={weak ? 'b warn' : 'm'} x={m1 - 18} y={cy + 4.5} text-anchor="end" data-testid="account-card-iterations">{num(c.iterations)}</text>
        {/if}
        {#each shownListeners as l, i (l.name)}
          {@const k = listenerCell(c.user, l.name)}
          <Mark x={xCols + (i + 0.5) * colW - 8} y={cy - 8} state={k.state} bubble={k.bubble} />
        {/each}
      </g>
    {/each}
  {/each}
{/snippet}

<div class="figures"><Indicators testid="security-settings" verdict={said} items={figures.map(figure)} /></div>
<ChoiceLine
  name="security-accounts"
  question={t('security.view.accounts')}
  {axes}
  axe={axes.length ? origin : ''}
  onaxe={(v) => onorigin(v as AccountOrigin)}
  vues={[
    { forme: 'drawing', id: 'draw', testid: 'security-view-accounts' },
    { forme: 'table', id: 'table', testid: 'security-view-table' },
  ]}
  vue={table ? 'table' : 'draw'}
  onvue={onview}
/>
<Card testid="account-cards" plein legende={empty || table || cards.length > MOST ? undefined : legend} filtre={empty ? undefined : filters}>
  <DrawDefs />
  {#if review}
    <p class="note"><a href={href(`${base}/security`, { ...Object.fromEntries(router.query), review: undefined })} data-testid="security-review-off">{t('securityAccounts.reviewOff')}</a></p>
  {/if}
  {#if origin !== 'password' && fromQuotas(users)}<p class="note" data-testid="security-names-from-quotas">{t('securityAccounts.fromQuotas')}</p>{/if}
  {#if total > users.items.length || users.total > users.items.length}<p class="note">{t('securityAccounts.more', { shown: num(users.items.length), total: num(users.total) })}</p>{/if}
  {#if empty}
    <Empty testid="security-none" phrase={accountsSentence(verdict)} />
  {:else if !cards.length}
    <Empty testid="security-none" phrase={t('securityAccounts.empty')} />
  {:else if table}
    <Table {cards} {shared} {chosen} {base} {origin} listeners={shownListeners} moreListeners={listeners.slice(COLS).map((l) => l.name)} onchoose={show} />
  {:else if cards.length > MOST}
    <Crowd {cards} {origin} families={users.families ?? []} more={users.families_more ?? 0} {chosen} onchoose={show} />
  {:else}
    <DrawBox label={t('securityAccounts.label')} minH={minHeight}>
      {#snippet children(w, h)}
        {@render drawing(w, h)}
      {/snippet}
    </DrawBox>
  {/if}
</Card>

<style>
  .note {
    margin: var(--s2) var(--s3) 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .pick {
    cursor: pointer;
  }
  .row {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .row.flag {
    stroke: var(--warn);
    stroke-width: 1.5;
  }
  .row.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .off {
    fill: var(--well);
    stroke: var(--border);
  }
  .ghost {
    fill: none;
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .warn {
    fill: var(--warn-ink);
  }
  .s {
    font-size: var(--t1);
  }
</style>
