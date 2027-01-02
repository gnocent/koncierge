<script lang="ts">
  // The ACLs by account: the accounts kind by kind, a name each, and the one chosen beside them. What it may do is drawn at its right.
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import type { Account, PrincipalReport, SecurityRights } from '../../../lib/api/security';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { TINTS, tint as paint } from '../../../lib/groupDraw';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { secPick } from '../pick';
  import Pill from '../Pill.svelte';
  import Rights from './Rights.svelte';
  import { accountName, chosenAccount, layoutAccounts, listedAccounts, type ZoneId } from './model';

  let { rights, report, ontable, filtered = false }: { rights: SecurityRights; report: PrincipalReport | null; ontable: () => void; filtered?: boolean } = $props();

  const accounts = $derived(listedAccounts(rights, filtered));
  const open = $derived(router.query.get('open'));
  const chosen = $derived(chosenAccount(accounts, open?.startsWith('p:') ? open.slice(2) : ''));
  const one = $derived(accounts.find((a) => a.principal === chosen));

  // An account that no ACL names has nothing to narrow the ACLs to: a second click does nothing.
  const named = (p: string) => !!accounts.find((a) => a.principal === p)?.acls;
  const show = (p: string) => (named(p) ? secPick.pick(`p:${p}`) : router.set({ open: `p:${p}` }, false));
  const key = (e: KeyboardEvent, p: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    show(p);
  };

  const share = (w: number) => (w > 1300 ? 0.44 : w < 1051 ? 0.495 : 0.455);
  const wide = (p: string) => textWidth(accountName(p), '700 13px sans-serif');
  const reaches = (a: Account) => a.super_user !== true && !!a.everywhere?.write;
  const TINT: Record<ZoneId, 'rackn' | 'produced' | 'read' | 'plain'> = { admin: 'rackn', write: 'produced', read: 'read', group: 'rackn', other: 'rackn', none: 'plain' };
  /** A long name breaks after its dashes and dots. */
  function lines(name: string, room: number): string[] {
    const out: string[] = [];
    for (const part of name.split(/(?<=[-._])/)) {
      const last = out.at(-1);
      if (last !== undefined && textWidth(last + part, '700 13px sans-serif') <= room) out[out.length - 1] = last + part;
      else out.push(part);
    }
    return out.slice(0, 6).map((l) => fitMiddle(l, room, '700 13px sans-serif'));
  }
</script>

{#snippet drawing(w: number, h: number)}
  {@const right = Math.round(w * share(w))}
  {@const laid = layoutAccounts(accounts, right, 38, h - 8 - (rights.accounts_more ? 20 : 0), wide)}
  {@const box = { x: right + (w < 1051 ? 34 : 44), w: w < 1051 ? 102 : 118 }}
  {#if laid}
    {@const at = laid.zones.flatMap((z) => z.items).find((p) => p.account.principal === chosen)}
    {@const cy = h / 2}
    <text class="m" x="14" y="24">{t('securityAcl.accounts.head')}</text>
    <text class="m" x={box.x} y="24">{t('securityAcl.accounts.chosen')}</text>
    {#if at}<path class="lead" d="M{at.x + at.w} {at.y + (at.square ? at.w : laid.pillHeight) / 2}H{Math.max(at.x + at.w, right + 4)}C{box.x - 8} {at.y + (at.square ? at.w : laid.pillHeight) / 2} {right + 14} {cy} {box.x} {cy}" />{/if}
    {#each laid.zones as z (z.id)}
      <text x="14" y={z.y} font-size="13" data-testid="acl-zone" data-zone={z.id}><tspan class="b">{t(`securityAcl.zone.${z.id}` as Key)}</tspan><tspan class="m" dx="10">{z.count}</tspan></text>
      {#each z.items as p (p.account.principal)}
        {@const name = p.account.principal}
        {@const zoom = named(name) && secPick.opens(`p:${name}`)}
        <g class="pick" class:zoom role="button" tabindex="0" aria-label={accountName(name)} use:tip={zoom ? t('again.again', { name: accountName(name) }) : name} aria-current={name === chosen ? 'true' : undefined} onclick={() => show(name)} onkeydown={(e) => key(e, name)} data-testid="acl-account" data-principal={name}>
          {#if p.square}
            <rect class="square" class:on={name === chosen} class:ghost={z.id === 'none'} x={p.x} y={p.y} width={p.w} height={p.w} rx="3" fill={paint(reaches(p.account) ? 'bad' : TINT[z.id], 'chip')} stroke={TINTS[reaches(p.account) ? 'bad' : TINT[z.id]]}><title>{name}</title></rect>
          {:else}
            <Pill x={p.x} y={p.y + laid.pillHeight / 2} w={p.w} h={laid.pillHeight} text={accountName(name)} tint={TINT[z.id]} refused={reaches(p.account)} on={name === chosen} bubble="" />
            {#if z.id === 'none'}<rect class="ghost" x={p.x} y={p.y} width={p.w} height={laid.pillHeight} rx="5" />{/if}
          {/if}
          {#if zoom}<Loupe x={p.x + p.w} y={p.y} />{/if}
        </g>
      {/each}
    {/each}
    {#if rights.accounts_more}<text class="m" x="14" y={h - 8}>{tn('securityAcl.accounts.more', rights.accounts_more)}</text>{/if}
    {#if chosen && report?.principal === chosen}
      <Rights {report} from={box.x + box.w} x={box.x + box.w + (w < 1051 ? 38 : 72)} end={w - 14} {cy} top={38} bottom={h - 26} declared={rights.declared?.super_users === true} />
      <text class="m" x={box.x + box.w + (w < 1051 ? 38 : 72)} y="24">{t('securityAcl.rights.head')}</text>
    {/if}
    {#if chosen}
      {@const words = lines(accountName(chosen), box.w - 12)}
      {@const bh = 98 + words.length * 17}
      <rect class="card" x={box.x} y={cy - bh / 2} width={box.w} height={bh} rx="12" />
      <DrawPicto name={one?.super_user ? 'shield' : 'person'} x={box.x + box.w / 2 - 17} y={cy - bh / 2 + 14} size={34} />
      {#each words as line, i (i)}<text class="b" x={box.x + box.w / 2} y={cy - bh / 2 + 68 + i * 17} text-anchor="middle">{line}</text>{/each}
      {#if one}<text class="m" x={box.x + box.w / 2} y={cy + bh / 2 - 14} text-anchor="middle">{one.acls ? tn('securityAcl.fig.acls', one.acls, { n: one.acls }) : t('securityAcl.accounts.noAcl')}</text>{/if}
    {/if}
  {:else}
    <foreignObject x="0" y="0" width={w} height={h}>
      <Empty testid="security-acl-accounts-crowd" phrase={tn('securityAcl.accounts.crowd', accounts.length + (rights.accounts_more ?? 0))} action={{ texte: t('securityAcl.crowd.link'), testid: 'security-acl-accounts-table', onclick: ontable }} />
    </foreignObject>
  {/if}
{/snippet}

<DrawBox label={t('securityAcl.accounts.label')} minH={420}>
  {#snippet children(w, h)}
    {@render drawing(w, h)}
  {/snippet}
</DrawBox>

<style>
  .zoom {
    cursor: zoom-in;
  }
  .lead {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.6;
  }
  .ghost {
    fill: none;
    stroke: var(--muted);
    stroke-dasharray: 4 3;
    pointer-events: none;
  }
  .square.on {
    stroke: var(--accent);
    stroke-width: 2.4;
  }
  .card {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .pick {
    cursor: pointer;
  }
</style>
