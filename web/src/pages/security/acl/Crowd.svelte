<script lang="ts">
  // The ACLs of hundreds of accounts: a square each, in the row of the resource it reaches; a name only for what is given to every account.
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import type { SecurityRights, TopicRightsRow } from '../../../lib/api/security';
  import { fitMiddle } from '../../../lib/fitText';
  import { num } from '../../../lib/format';
  import { TINTS, tint as paint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { secPick } from '../pick';
  import Beyond from './Beyond.svelte';
  import { accountName, columns, defaultRow, layoutCrowd, rowName, type AclPill } from './model';
  import { noteWords, partWords } from './say';

  let { rights, w, h }: { rights: SecurityRights; w: number; h: number } = $props();

  function pillSaid(p: AclPill, row: TopicRightsRow): string {
    const said = t(p.state === 'deny' ? `securityAcl.pill.deny_${p.side}` : `securityAcl.pill.${p.side}`, { name: accountName(p.principal), row: rowName(row) });
    if (p.state === 'deny') return said;
    const part = p.state === 'partial' ? partWords(p.party?.topics, row.topics) : noteWords(p.note);
    return [said, part, noteWords(p.also)].filter(Boolean).join(', ');
  }

  const cols = $derived(columns(w));
  // The legend is under the card: the drawing takes the room it had.
  const tall = $derived(rights.rows_more ? h - 18 : h);
  const drawn = $derived(layoutCrowd(rights.rows ?? [], cols, tall + 28));
  const middle = $derived(cols.m1 - cols.m0 - 12);
  const open = $derived(router.query.get('open'));
  const byDefault = $derived(defaultRow(rights.rows));
  const chosenRow = $derived(open?.startsWith('r:topic:') ? open.slice(8) : open === null && byDefault ? `${byDefault.pattern}:${byDefault.name}` : '');
  const chosenAccount = $derived(open?.startsWith('p:') ? open.slice(2) : '');
  const show = secPick.pick;
  const key = (e: KeyboardEvent, to: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    show(to);
  };
</script>

<g data-testid="security-acl-crowd">
  <text class="m" x={cols.l0} y="24">{t('securityAcl.head.write')}</text>
  <text class="m" x={cols.m0} y="24">{t('securityAcl.head.topics')}</text>
  <text class="m" x={cols.r0} y="24">{t('securityAcl.head.read')}</text>
  <rect class="bed" x={cols.m0} y="38" width={cols.m1 - cols.m0} height={Math.max(0, tall - 46)} rx="12" />

  {#each drawn.rows as row (row.key)}
    {@const c = row.y + row.h / 2}
    {#each row.sides as s (s.side)}
      {@const points = s.side === 'write' ? [{ x: cols.l1 + 4, y: c, w: s.thick }, { x: cols.m0 + 6, y: c, w: s.thick }] : [{ x: cols.m1 - 6, y: c, w: s.thick }, { x: cols.r0 - 4, y: c, w: s.thick }]}
      <DrawFlow {points} tint={s.everyone ? 'warn' : s.side === 'write' ? 'produced' : 'read'} strong={!!s.everyone} />
    {/each}
  {/each}

  {#each drawn.rows as row (row.key)}
    {@const c = row.y + row.h / 2}
    {@const to = `r:topic:${row.key}`}
    {@const zoom = secPick.opens(to)}
    <g class="pick" class:zoom role="button" tabindex="0" aria-label={rowName(row.row)} onclick={() => show(to)} onkeydown={(e) => key(e, to)} data-testid="acl-res-row" data-name={row.row.name}>
      <title>{zoom ? t('again.again', { name: rowName(row.row) }) : [rowName(row.row), ...(row.row.sample ?? [])].join(' · ')}</title>
      <rect class="box" class:on={chosenRow === row.key} x={cols.m0 + 6} y={row.y + 1} width={middle} height={Math.max(4, row.h - 2)} rx="5" />
      <text class="b" x={cols.m0 + 15} y={c + 4.5} font-size="13">{fitMiddle(rowName(row.row), middle - 84, '700 13px sans-serif')}</text>
      {#if row.row.topics !== undefined}<text class="m" x={cols.m1 - 14} y={c + 4} font-size="12" text-anchor="end">{tn('securityAcl.topics', row.row.topics, { n: num(row.row.topics) })}</text>{/if}
      {#if zoom}<Loupe x={cols.m0 + 6 + middle} y={row.y + 1} />{/if}
    </g>
    {#each row.sides as s (s.side)}
      {@const left = s.side === 'write'}
      {#if s.everyone}
        <rect x={left ? cols.l1 - 88 : cols.r0} y={c - 9} width="88" height="18" rx="5" fill={paint('warn', 'chip')} stroke={TINTS.warn} stroke-width="1.6" />
        <text class="b" x={left ? cols.l1 - 44 : cols.r0 + 44} y={c + 4.5} font-size="13" text-anchor="middle">{t('securityAcl.everyone')}</text>
      {/if}
      {#each s.squares as q (q.pill.key)}
        {@const pick = `p:${q.pill.principal}`}
        <g class="pick" class:zoom={secPick.opens(pick)} role="button" tabindex="-1" aria-label={accountName(q.pill.principal)} onclick={() => show(pick)} onkeydown={(e) => key(e, pick)} data-testid="acl-pill" data-principal={q.pill.principal} data-side={q.pill.side} data-state={q.pill.state}>
          <title>{secPick.opens(pick) ? t('again.again', { name: accountName(q.pill.principal) }) : pillSaid(q.pill, row.row)}</title>
          <rect
            class:on={chosenAccount === q.pill.principal}
            class:part={q.pill.state === 'partial'}
            x={q.x - drawn.size / 2}
            y={q.y - drawn.size / 2}
            width={drawn.size}
            height={drawn.size}
            rx="2.5"
            fill={q.pill.state === 'deny' ? 'url(#gd-stripe-bad)' : paint(left ? 'produced' : 'read', 'chip')}
            stroke={TINTS[q.pill.state === 'deny' ? 'bad' : left ? 'produced' : 'read']}
          />
        </g>
      {/each}
      {#if s.left > 0}
        {@const used = (s.everyone ? 94 : 0) + Math.ceil(s.squares.length / (s.squares.length > 1 && s.squares[0].y !== s.squares[1].y ? 2 : 1)) * (drawn.size + 2.5) + 2}
        <text class="m" x={left ? cols.l1 - used : cols.r0 + used} y={c + 4} font-size="12" text-anchor={left ? 'end' : 'start'}>+{num(s.left)}</text>
      {/if}
    {/each}
  {/each}

  {#if rights.rows_more}<text class="m" x={cols.m0} y={h - 6} font-size="12">{tn('securityAcl.rowsMore', rights.rows_more.rows, { n: num(rights.rows_more.rows) })}</text>{/if}
  <Beyond {rights} x={cols.z0} w={cols.z1 - cols.z0} y0={38} y1={tall - 8} />
</g>

<style>
  .zoom {
    cursor: zoom-in;
  }
  .bed {
    fill: url(#gd-body);
    stroke: var(--border-strong);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 1.8;
  }
  .part {
    stroke-dasharray: 2 2;
  }
  rect.on:not(.box) {
    stroke: var(--accent);
    stroke-width: 2.4;
  }
  .pick {
    cursor: pointer;
  }
</style>
