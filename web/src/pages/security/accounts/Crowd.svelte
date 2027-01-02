<script lang="ts">
  // Too many accounts to draw one by one: a square each, those to review by their name, between the families of topics that are read and written.
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import type { AccountFamily } from '../../../lib/api/security';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { num } from '../../../lib/format';
  import { tint } from '../../../lib/groupDraw';
  import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import { rowName } from '../acl/model';
  import Pill from '../Pill.svelte';
  import type { AccountOrigin } from '../../../lib/api/security';
  import { accountZones, certLabels, type AccountCard } from './model';

  let { cards, origin = 'password', families, more, chosen, onchoose }: { cards: AccountCard[]; /** A certificate is named by its CN. */ origin?: AccountOrigin; families: AccountFamily[]; more: number; chosen: string; onchoose: (name: string) => void } = $props();

  const certName = $derived(certLabels(cards));
  const shownName = (c: AccountCard) => (origin === 'certificate' ? certName(c).main : c.name);

  const FONT = '700 12px sans-serif';
  const zones = $derived(accountZones(cards));
  const readers = $derived(families.filter((f) => f.readers).sort((a, b) => b.readers - a.readers));
  const writers = $derived(families.filter((f) => f.writers).sort((a, b) => b.writers - a.writers));
  const LINE = 23;
  const SQ = 16;
  const named = (z: { zone: string }) => z.zone === 'review';

  /** The places of the accounts of the middle, for its width. */
  function layout(width: number) {
    let y = 40;
    return zones.map((z) => {
      const head = y;
      y += 24;
      let x = 0;
      const items = z.accounts.map((c) => {
        const w = named(z) ? Math.min(width, textWidth(shownName(c), FONT) + 18) : SQ - 3;
        const step = named(z) ? w + 6 : SQ;
        if (x + w > width) {
          x = 0;
          y += named(z) ? LINE : SQ;
        }
        const at = { c, x, y, w };
        x += step;
        return at;
      });
      y += (named(z) ? LINE : SQ) + 10;
      return { zone: z.zone, n: z.accounts.length, head, items, end: y };
    });
  }
  // A first guess of the height, for the narrowest middle.
  const minH = $derived(Math.max(420, (layout(300).at(-1)?.end ?? 0) + 20));
  const key = (e: KeyboardEvent, name: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onchoose(name);
  };
  const bubble = (c: AccountCard) => [c.name, c.user.ou ?? '', ...c.user.mechanisms.map((m) => `${m.mechanism}, ${num(m.iterations)}`), c.user.acl_count === undefined ? '' : tn('security.accounts.acls', c.user.acl_count)].filter(Boolean).join('\n');
  const tone = (zone: string) => (zone === 'fine' ? 'ok' : zone === 'unread' ? 'plain' : 'warn');
</script>

{#snippet side(list: AccountFamily[], which: 'readers' | 'writers', x: number, sw: number, from: number, to: number, h: number)}
  {@const most = Math.max(1, Math.floor((h - 70) / 27))}
  {#each list.slice(0, most) as f, i (rowName(f))}
    {@const cy = 52 + i * 27}
    <g data-testid="account-family" data-side={which}>
      <rect x={from} y={cy - 7} width={to - from} height="14" fill={tint(which === 'readers' ? 'read' : 'produced', 'flow')} />
      <Pill {x} y={cy} w={sw} h={23} text={rowName(f)} tint={which === 'readers' ? 'read' : 'produced'} note={num(f[which])} bubble={`${rowName(f)}\n${tn('securityAccounts.family' as PluralKey, f[which], { n: num(f[which]) })}`} />
    </g>
  {/each}
  {@const rest = Math.max(0, list.length - most) + more}
  {#if rest}<text class="m" x={x + 9} y={52 + Math.min(most, list.length) * 27 + 4}>{tn('securityAccounts.families' as PluralKey, rest, { n: num(rest) })}</text>{/if}
{/snippet}


<DrawBox label={t('securityAccounts.label')} {minH}>
  {#snippet children(w, h)}
    {@const sw = w > 1300 ? 310 : w < 1000 ? 180 : 230}
    {@const gap = w < 1000 ? 24 : 52}
    {@const m0 = 14 + sw + gap}
    {@const mw = w - 2 * m0}
    <text class="m" x="14" y="22">{t('securityAccounts.head.reads')}</text>
    <text class="m" x={m0} y="22" use:tip={origin === 'password' ? t('securityAccounts.secret') : undefined}>{t(origin === 'certificate' ? 'securityAccounts.head.certificate' : 'securityAccounts.head.account')}</text>
    <text class="m" x={w - 14 - sw} y="22">{t('securityAccounts.head.writes')}</text>
    {@render side(readers, 'readers', 14, sw, 14 + sw, m0, h)}
    {@render side(writers, 'writers', w - 14 - sw, sw, w - m0, w - 14 - sw, h)}
    {#each layout(Math.max(120, mw - 28)) as z (z.zone)}
      <text x={m0 + 14} y={z.head + 16} data-testid="account-zone" data-zone={z.zone}><tspan class="b" class:warn={z.zone === 'review' || z.zone === 'weak'}>{t(`securityAccounts.zone.${z.zone}` as Key)}</tspan><tspan class="m" dx="10">{num(z.n)}</tspan></text>
      {#each z.items as a (a.c.name)}
        <g class="pick" role="button" tabindex="0" aria-label={a.c.name} aria-pressed={a.c.name === chosen} onclick={() => onchoose(a.c.name)} onkeydown={(e) => key(e, a.c.name)} use:tip={bubble(a.c)} data-testid="account-card" data-user={a.c.name}>
          <rect class="sq" class:on={a.c.name === chosen} class:bare={a.c.tag === 'no_acl'} x={m0 + 14 + a.x} y={a.y} width={a.w} height={z.zone === 'review' ? 20 : SQ - 3} rx={z.zone === 'review' ? 6 : 3} fill={a.c.tag === 'no_acl' ? undefined : tint(tone(z.zone), 'chip')} />
          {#if z.zone === 'review'}<text class="b" x={m0 + 23 + a.x} y={a.y + 14}>{fitMiddle(shownName(a.c), a.w - 16, FONT)}</text>{/if}
        </g>
      {/each}
    {/each}
  {/snippet}
</DrawBox>

<style>
  .pick {
    cursor: pointer;
  }
  .sq {
    stroke: var(--border-strong);
  }
  .sq.bare {
    fill: var(--surface);
    stroke: var(--warn);
    stroke-dasharray: 4 3;
  }
  .sq.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
