<script lang="ts">
  // What the ribbons do not say: who writes or reads everywhere, who holds the cluster, the topics without any ACL, the consumer groups, and
  // every other right. What is not known is hatched, never left out.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Account, Coverage, SecurityRights } from '../../../lib/api/security';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { num, dayDate } from '../../../lib/format';
  import { t, tn, type PluralKey } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { accountName, reachOf } from './model';
  import { secPick } from '../pick';
  import Loupe from '../../../components/group/draw/Loupe.svelte';

  let { rights, x, w, y0, y1 }: { rights: SecurityRights; x: number; w: number; y0: number; y1: number } = $props();

  interface Card {
    id: string;
    picto: Picto;
    title: string;
    sub: string;
    look?: 'bad' | 'warn' | 'ghost' | 'unknown';
    open?: string;
    bubble?: string;
  }

  const counted = (key: string, n: number) => tn(key as PluralKey, n, { n: num(n) });
  /** The first two names, then how many more. */
  const named = (c: Coverage) => [c.sample.slice(0, 2).map(accountName).join(', '), c.count > 2 ? t('securityAcl.plus', { n: c.count - 2 }) : ''].filter(Boolean).join(' ');

  // Writing everywhere is red, reading everywhere amber; the super users are bound by no ACL.
  const wide = $derived.by(() => {
    const list = (rights.accounts ?? []).filter((a: Account) => a.super_user !== true && (a.everywhere?.read || a.everywhere?.write));
    return [...list].sort((a, b) => Number(!!b.everywhere!.write) - Number(!!a.everywhere!.write));
  });

  const cards = $derived.by(() => {
    const b = rights.beyond;
    if (!b) return [];
    const out: Card[] = wide.slice(0, 2).map((a) => {
      const { read, write } = a.everywhere!;
      return { id: `wide-${a.principal}`, picto: 'critical' as Picto, title: accountName(a.principal), sub: t(write && read ? 'securityAcl.beyond.writeRead' : write ? 'securityAcl.beyond.write' : 'securityAcl.beyond.read'), look: write ? ('bad' as const) : ('warn' as const), open: `p:${a.principal}` };
    });
    if (wide.length > 2) {
      const rest = wide.slice(2);
      out.push({ id: 'wide-more', picto: 'critical', title: t('securityAcl.plus', { n: rest.length }), sub: t(`securityAcl.beyond.${reachOf(rest)}`), look: rest.some((a) => a.everywhere!.write) ? 'bad' : 'warn', bubble: rest.map((a) => accountName(a.principal)).join(', ') });
    }
    if (!b.supers) out.push({ id: 'supers', picto: 'shield', title: t('securityAcl.beyond.supersUnknown'), sub: t('securityAcl.beyond.supersHidden'), look: 'unknown', open: 'settings' });
    else if (b.supers.count) out.push({ id: 'supers', picto: 'shield', title: named(b.supers), sub: rights.declared?.super_users ? t('securityAcl.beyond.supersDeclared', { date: dayDate(rights.declared.at) }) : t('securityAcl.beyond.supers'), open: 'settings', bubble: b.supers.sample.join(', ') });
    if (b.admins.count) out.push({ id: 'admins', picto: 'person', title: named(b.admins), sub: t('securityAcl.beyond.admins'), open: b.admins.count === 1 ? `p:${b.admins.sample[0]}` : undefined, bubble: b.admins.sample.join(', ') });
    const seen = rights.all_topics === true ? '' : ` ${t('securityAcl.beyond.seen')}`;
    // A default that a person declared, the brokers not saying it, is said where the card rests on it.
    const byDeclared = rights.declared?.allow_everyone ? ` · ${t('securityAcl.beyond.defaultDeclared', { date: dayDate(rights.declared.at) })}` : '';
    if (!rights.topology) out.push({ id: 'topics', picto: 'queue', title: t('securityAcl.beyond.topicsUnread'), sub: '', look: 'unknown' });
    if (b.uncovered?.count) {
      const by = rights.summary?.fallback ?? 'unknown';
      out.push({
        id: 'uncovered',
        picto: 'queue',
        title: counted(by === 'allow' ? 'securityAcl.beyond.open' : 'securityAcl.beyond.uncovered', b.uncovered.count),
        sub: t(by === 'allow' ? 'securityAcl.beyond.uncoveredAllow' : by === 'deny' ? 'securityAcl.beyond.uncoveredDeny' : 'securityAcl.beyond.uncoveredUnknown') + seen + (by === 'unknown' ? '' : byDeclared),
        look: 'warn',
        bubble: b.uncovered.sample.join(', '),
      });
    }
    if (b.star_only?.count) out.push({ id: 'star', picto: 'queue', title: counted('securityAcl.beyond.starOnly', b.star_only.count), sub: t('securityAcl.beyond.starOnlySub') + seen, bubble: b.star_only.sample.join(', ') });
    const groups = b.groups.named;
    if (groups.count) out.push({ id: 'groups', picto: 'people', title: counted('securityAcl.beyond.groups', groups.count), sub: counted('securityAcl.beyond.readers', b.groups.accounts.count), bubble: groups.sample.map((g) => (g.pattern === 'prefixed' ? `${g.name}*` : g.name)).join(', ') });
    const fallback = rights.summary?.fallback ?? 'unknown';
    out.push({ id: 'other', picto: 'lock', title: t('securityAcl.beyond.other'), sub: t(fallback === 'deny' ? 'securityAcl.beyond.otherDeny' : fallback === 'allow' ? 'securityAcl.beyond.otherAllow' : 'securityAcl.beyond.otherUnknown') + (fallback === 'unknown' ? '' : byDeclared), look: 'ghost' });
    return out;
  });

  const FONT = '13px sans-serif';
  function lines(text: string, room: number): string[] {
    const out: string[] = [];
    for (const word of text.split(' ').filter(Boolean)) {
      const last = out.at(-1);
      if (last !== undefined && textWidth(`${last} ${word}`, FONT) <= room) out[out.length - 1] = `${last} ${word}`;
      else out.push(word);
    }
    return out;
  }

  const gap = 9;
  const laid = $derived.by(() => {
    const room = w - 48;
    const said = cards.map((c) => ({ ...c, lines: lines(c.sub, room) }));
    const needs = said.map((c) => 28 + 16 * c.lines.length);
    const spare = Math.max(0, y1 - y0 - gap * (said.length - 1) - needs.reduce((a, b) => a + b, 0));
    // Every card as high as its words ask, the room left shared, up to the height of the drawing of the model.
    const extra = Math.min(34, spare / Math.max(1, said.length));
    let y = y0;
    return said.map((c, i) => {
      const h = needs[i] + extra;
      const at = { ...c, y, h };
      y += h + gap;
      return at;
    });
  });

  const show = secPick.pick;
  const key = (e: KeyboardEvent, to: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    show(to);
  };
</script>

{#each laid as c (c.id)}
  {@const top = c.y + (c.h - 16 * (c.lines.length + 1)) / 2 + 12}
  {@const zoom = !!c.open && secPick.opens(c.open)}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <g
    class:pick={c.open}
    class:zoom
    role={c.open ? 'button' : 'group'}
    tabindex={c.open ? 0 : undefined}
    aria-label="{c.title} {c.sub}"
    onclick={() => c.open && show(c.open)}
    onkeydown={(e) => c.open && key(e, c.open)}
    use:tip={zoom ? t('again.again', { name: c.title }) : (c.bubble ?? c.title)}
    data-testid="acl-beyond"
    data-beyond={c.id}
    data-look={c.look}
  >
    <rect class="card {c.look ?? ''}" {x} y={c.y} width={w} height={c.h} rx="9" />
    <DrawPicto name={c.picto} x={x + 10} y={c.y + c.h / 2 - 12} size={24} />
    <text class="b" class:said={c.look === 'unknown'} x={x + 43} y={top}>{fitMiddle(c.title, w - 48, '700 13px sans-serif')}</text>
    {#each c.lines as line, i (i)}
      <text class="m" class:said={c.look === 'unknown'} x={x + 43} y={top + 16 * (i + 1)}>{line}</text>
    {/each}
    {#if zoom}<Loupe x={x + w} y={c.y} />{/if}
  </g>
{/each}

<style>
  .card {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .card.bad {
    fill: url(#gt-bad-bed);
    stroke: var(--bad);
    stroke-width: 2;
  }
  .card.warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .card.ghost {
    stroke: var(--muted);
    stroke-dasharray: 6 5;
  }
  .card.unknown {
    fill: url(#gd-missing);
    stroke: var(--muted);
  }
  /* A halo keeps the words legible over the hatching. */
  .said {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
  }
  .pick {
    cursor: pointer;
  }
  .zoom {
    cursor: zoom-in;
  }
</style>
