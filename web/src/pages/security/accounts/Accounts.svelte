<script lang="ts">
  // The SCRAM accounts of a cluster: what they come to in a line, then each account between what it reads and what it writes, what is to
  // look at first. It names what the server says; rights that were not read are never told as none.
  import type { Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur, type Verdict as Said } from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import type { SecurityUsers } from '../../../lib/api/security';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { num } from '../../../lib/format';
  import { TINTS, tint, type Tint } from '../../../lib/groupDraw';
  import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
  import { href, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { rowName } from '../acl/model';
  import Pill from '../Pill.svelte';
  import Crowd from './Crowd.svelte';
  import Table from './Table.svelte';
  import { accountFigures, accountZones, steps, type AccountCard, type Ends, type Figure, type Verdict, type Shared } from './model';
  import { accountsReasons, accountsSentence } from './say';

  let {
    users,
    cards,
    total,
    verdict,
    shared,
    chosen,
    base,
    filters,
    table = false,
    onview,
  }: {
    /** Every account, whatever the filters. */
    users: SecurityUsers;
    /** Those the filters keep, and how many the server counts for them. */
    cards: AccountCard[];
    total: number;
    verdict: Verdict;
    shared: Shared;
    chosen: string;
    base: string;
    filters: Snippet;
    table?: boolean;
    onview: (id: string) => void;
  } = $props();

  // More accounts than this are too many for a name each.
  const MOST = 40;
  const review = $derived(router.query.get('review') ?? '');
  const zones = $derived(accountZones(cards));
  // The list narrowed to a team, the figures are still those of the cluster: they say so.
  const said = $derived<Said>({ niveau: verdict.level, nom: accountsSentence(verdict), ...(router.query.get('team') ? { texte: t('again.cluster'), bulle: accountsReasons(verdict) || undefined } : { texte: accountsReasons(verdict) }) });

  const here = (more: Record<string, string>) => href(`${base}/security`, { ...Object.fromEntries(router.query), open: undefined, ...more });
  function figure(f: Figure): Indicateur {
    const n = num(f.n ?? 0);
    if (f.id === 'accounts') return { id: f.id, valeur: tn('securityAccounts.fig.count' as PluralKey, f.n ?? 0, { n }), libelle: t('securityAccounts.fig.accounts'), testid: 'security-ind-accounts' };
    if (f.id === 'weak') return { id: f.id, valeur: f.n ? t('securityAccounts.fig.weak', { n }) : t('securityAccounts.fig.noWeak'), libelle: t('securityAccounts.fig.weakLabel'), niveau: f.n ? 'warn' : undefined, href: f.n ? here({ review: 'weak' }) : undefined, testid: 'security-ind-weak' };
    if (f.id === 'sha256') return { id: f.id, valeur: t('securityAccounts.fig.sha256', { n }), libelle: t('securityAccounts.fig.only512', { n: num(f.only512 ?? 0) }), href: f.n ? here({ mechanism: 'SCRAM-SHA-256' }) : undefined, testid: 'security-ind-sha256' };
    return {
      id: f.id,
      valeur: f.n === undefined ? t('securityAccounts.fig.supersUnknown') : tn('securityAccounts.fig.supers' as PluralKey, f.n, { n }),
      libelle: f.n === undefined ? '' : t('securityAccounts.fig.supersLabel'),
      href: here({ open: 'settings' }),
      ...(f.n === undefined ? { testid: 'security-supers-unknown' } : { testid: 'security-supers' }),
    };
  }

  const FONT = '700 13px sans-serif';
  // Tight enough for the accounts of a mid-sized cluster to hold in the card on a laptop.
  const TOP = 28;
  const HEAD = 19;
  const GAP = 1;
  const ROW = 19;
  const minHeight = $derived(TOP + 4 + zones.length * (HEAD + GAP) + cards.length * ROW);

  const rowsOf = (e: Ends) => (e.state === 'rows' ? e.rows.map(rowName) : []);
  function end(c: AccountCard, side: 'reads' | 'writes'): { text: string; tint: Tint; ghost?: boolean; more?: number; bubble?: string } {
    const e = c[side];
    if (e.state === 'all') return { text: t('securityAccounts.end.all'), tint: 'plain' };
    if (e.state === 'unread') return { text: t('securityAccounts.end.unread'), tint: 'plain', ghost: true };
    if (e.state === 'rows') {
      const more = e.rows.length - 1 + e.more;
      return { text: rowName(e.rows[0]), tint: side === 'reads' ? 'read' : 'produced', more, bubble: rowsOf(e).join(', ') };
    }
    if (side === 'writes' && c.user.admin) return { text: t('securityAccounts.end.admin'), tint: 'plain' };
    return { text: t('securityAccounts.end.none'), tint: 'plain', ghost: true };
  }
  const bubble = (c: AccountCard) =>
    [
      c.name,
      c.user.mechanisms.map((m) => `${m.mechanism}, ${num(m.iterations)}`).join(' ; '),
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
  const legend = [
    { signe: reads, texte: t('securityAccounts.sign.read') },
    { signe: writes, texte: t('securityAccounts.sign.write') },
    { signe: weakSign, texte: t('securityAccounts.sign.iterations') },
  ];
</script>

{#snippet reads()}<Sign kind="chip" tint="read" />{/snippet}
{#snippet writes()}<Sign kind="chip" tint="produced" />{/snippet}
{#snippet weakSign()}<Sign kind="chip" tint="warn" />{/snippet}

{#snippet side(c: AccountCard, which: 'reads' | 'writes', x: number, w: number, y: number, h: number, from: number, to: number)}
  {@const e = end(c, which)}
  <!-- « nothing » is drawn for an account that has neither: an empty side of another is left empty. -->
  {#if c[which].state !== 'none' || e.text !== t('securityAccounts.end.none') || end(c, which === 'reads' ? 'writes' : 'reads').text === e.text}
  <g data-testid="account-{which}" data-state={c[which].state}>
    {#if e.ghost}
      <path class="ghost" d="M{from} {y}H{to}" />
      <rect class="ghost box" {x} y={y - h / 2} width={w} height={h} rx="5" />
      <text class="m" x={x + 9} y={y + 4.5}>{e.text}</text>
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
  {@const pitch = Math.max(ROW, Math.min(38, (h - TOP - 4 - zones.length * (HEAD + GAP)) / Math.max(1, cards.length)))}
  {@const ph = Math.min(24, pitch - 2)}
  <text class="m" x="14" y="17">{t('securityAccounts.head.reads')}</text>
  <text class="m" x={m0} y="17" use:tip={t('securityAccounts.secret')}>{t('securityAccounts.head.account')}</text>
  <text class="m" x={xIt} y="17">{t('securityAccounts.head.iterations')}</text>
  <text class="m" x={w - 14 - sw} y="17">{t('securityAccounts.head.writes')}</text>
  {#each zones as z, i (z.zone)}
    {@const y = TOP + zones.slice(0, i).reduce((s, p) => s + HEAD + GAP + p.accounts.length * pitch, 0)}
    <text x={m0 + 14} y={y + 14} data-testid="account-zone" data-zone={z.zone}><tspan class="b" class:warn={z.zone === 'review' || z.zone === 'weak'}>{t(`securityAccounts.zone.${z.zone}` as Key)}</tspan><tspan class="m" dx="10">{num(z.accounts.length)}</tspan></text>
    {#each z.accounts as c, j (c.name)}
      {@const cy = y + HEAD + j * pitch + pitch / 2}
      {@const weak = !!c.user.weak?.length}
      {@const tag = tagText(c)}
      {@const room = xIt - m0 - 50 - (tag ? textWidth(tag, FONT) + 12 : 0)}
      {@render side(c, 'reads', 14, sw, cy, ph, 14 + sw, m0 + 8)}
      {@render side(c, 'writes', w - 14 - sw, sw, cy, ph, m1 - 8, w - 14 - sw)}
      <g class="pick" role="button" tabindex="0" aria-label={c.name} aria-pressed={c.name === chosen} onclick={() => show(c.name)} onkeydown={(e) => key(e, c.name)} use:tip={bubble(c)} data-testid="account-card" data-user={c.name}>
        <rect class="row" class:flag={z.zone === 'review'} class:on={c.name === chosen} x={m0 + 8} y={cy - ph / 2} width={m1 - m0 - 16} height={ph} rx="6" />
        <DrawPicto name={c.user.super_user ? 'shield' : 'person'} x={m0 + 13} y={cy - 8} size={16} />
        <text class="b" x={m0 + 34} y={cy + 4.5} data-testid="account-card-name">{fitMiddle(c.name, room, FONT)}</text>
        {#if tag}<text class={c.zone === 'review' ? 'b warn' : 'm'} x={xIt - 10} y={cy + 4.5} text-anchor="end" data-testid="account-card-tag">{tag}</text>{/if}
        {#each [1, 2, 3] as k (k)}
          {@const lit = steps(c.iterations) >= k}
          <rect class:off={!lit} x={xIt + (k - 1) * 17} y={cy - 4} width="15" height="8" rx="2" fill={lit ? tint(weak ? 'warn' : 'ok', 'chip') : undefined} stroke={lit ? TINTS[weak ? 'warn' : 'ok'] : undefined} />
        {/each}
        <text class={weak ? 'b warn' : 'm'} x={m1 - 18} y={cy + 4.5} text-anchor="end" data-testid="account-card-iterations">{num(c.iterations)}</text>
      </g>
    {/each}
  {/each}
{/snippet}

<div class="figures"><Indicators testid="security-settings" verdict={said} items={accountFigures(users).map(figure)} /></div>
<ChoiceLine
  name="security-accounts"
  question={t('security.view.accounts')}
  axes={[]}
  axe=""
  onaxe={() => {}}
  vues={[
    { forme: 'drawing', id: 'draw', testid: 'security-view-accounts' },
    { forme: 'table', id: 'table', testid: 'security-view-table' },
  ]}
  vue={table ? 'table' : 'draw'}
  onvue={onview}
/>
<Card testid="account-cards" plein legende={verdict.code === 'none' || table || cards.length > MOST ? undefined : legend} filtre={verdict.code === 'none' ? undefined : filters}>
  <DrawDefs />
  {#if review}
    <p class="note"><a href={href(`${base}/security`, { ...Object.fromEntries(router.query), review: undefined })} data-testid="security-review-off">{t('securityAccounts.reviewOff')}</a></p>
  {/if}
  {#if total > users.items.length || users.total > users.items.length}<p class="note">{t('securityAccounts.more', { shown: num(users.items.length), total: num(users.total) })}</p>{/if}
  {#if verdict.code === 'none'}
    <Empty testid="security-none" phrase={t('securityAccounts.verdict.none')} />
  {:else if !cards.length}
    <Empty testid="security-none" phrase={t('securityAccounts.empty')} />
  {:else if table}
    <Table {cards} {shared} {chosen} {base} onchoose={show} />
  {:else if cards.length > MOST}
    <Crowd {cards} families={users.families ?? []} more={users.families_more ?? 0} {chosen} onchoose={show} />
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
</style>
