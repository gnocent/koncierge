<script lang="ts">
  // The ACLs by resource: who may write, the topics, who may read, a ribbon a right; a striped one is a refusal. What the ribbons do not say
  // goes at the right.
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import DrawFlow from '../../../components/group/draw/DrawFlow.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { SecurityRights } from '../../../lib/api/security';
  import { fitMiddle } from '../../../lib/fitText';
  import { ribbon, type Tint } from '../../../lib/groupDraw';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { secPick } from '../pick';
  import Pill from '../Pill.svelte';
  import Beyond from './Beyond.svelte';
  import { noteWords as note, partWords } from './say';
  import { accountName, defaultRow, layoutResources, rowName, type PlacedPill, type PlacedRow } from './model';

  let { rights, w, h }: { rights: SecurityRights; w: number; h: number } = $props();

  // The legend is under the card: the drawing takes the room it had.
  const drawn = $derived(layoutResources(rights.rows ?? [], w, h + 28));
  const cols = $derived(drawn.cols);
  const side = $derived(cols.l1 - cols.l0);
  const middle = $derived(cols.m1 - cols.m0 - 12);

  const open = $derived(router.query.get('open'));
  const chosenAccount = $derived(open?.startsWith('p:') ? open.slice(2) : '');
  const byDefault = $derived(defaultRow(rights.rows));
  const chosenRow = $derived(open?.startsWith('r:topic:') ? open.slice(8) : open === null && byDefault ? `${byDefault.pattern}:${byDefault.name}` : '');
  // A second click on what is chosen narrows the ACLs to it.
  const show = secPick.pick;
  const key = (e: KeyboardEvent, to: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    show(to);
  };

  const who = (principal: string) => (principal === 'User:*' ? t('securityAcl.everyone') : accountName(principal));
  const operation = (op: string) => t(`securityAcl.op.${op}` as Key);
  const tint = (p: PlacedPill): Tint => (p.more ? 'plain' : p.everyone ? 'warn' : p.side === 'write' ? 'produced' : 'read');
  function bubble(p: PlacedPill, row: PlacedRow) {
    const said = t(`securityAcl.pill.${p.state === 'deny' ? `deny_${p.side}` : p.side}` as Key, { name: who(p.principal), row: rowName(row.row) });
    if (p.state === 'deny') return said;
    const part = p.state === 'partial' ? partWords(p.party?.topics ?? row.row.everyone?.[p.side]?.topics, row.row.topics) : note(p.note);
    return [said, part, note(p.also)].filter(Boolean).join(', ');
  }
  const under = (row: PlacedRow) =>
    [row.row.topics === undefined ? '' : tn('securityAcl.topics', row.row.topics), row.refused ? t('securityAcl.refused', { op: operation(row.refused) }) : ''].filter(Boolean).join(', ');
  const faded = (p: PlacedPill) => chosenAccount !== '' && p.principal !== chosenAccount;
</script>

<text class="m" x={cols.l0} y="24">{t('securityAcl.head.write')}</text>
<text class="m" x={cols.m0} y="24">{t('securityAcl.head.topics')}</text>
<text class="m" x={cols.r0} y="24">{t('securityAcl.head.read')}</text>
<rect class="bed" x={cols.m0} y="38" width={cols.m1 - cols.m0} height={Math.max(0, h - 46)} rx="12" />

{#each drawn.rows as row (row.key)}
  {#each [...row.writers, ...row.readers].filter((p) => !p.more) as p (p.key)}
    {@const points = [{ x: p.ribbon.from[0], y: p.ribbon.from[1], w: 7 }, { x: p.ribbon.to[0], y: p.ribbon.to[1], w: 7 }]}
    <g class:dim={faded(p)}>
      {#if p.state === 'deny'}
        <path d={ribbon(points).body} fill="url(#gd-stripe-bad)" />
      {:else}
        <DrawFlow {points} tint={tint(p)} strong />
      {/if}
    </g>
  {/each}
{/each}

{#each drawn.rows as row (row.key)}
  {@const on = chosenRow === row.key}
  {@const to = `r:topic:${row.key}`}
  {@const zoom = secPick.opens(to)}
  <g
    class="pick"
    class:zoom
    class:dim={chosenAccount !== '' && ![...row.writers, ...row.readers].some((p) => p.principal === chosenAccount)}
    role="button"
    tabindex="0"
    aria-label={rowName(row.row)}
    aria-pressed={on}
    onclick={() => show(to)}
    onkeydown={(e) => key(e, to)}
    use:tip={zoom ? t('again.again', { name: rowName(row.row) }) : [rowName(row.row), ...(row.row.sample ?? [])].join(' · ')}
    data-testid="acl-res-row"
    data-name={row.row.name}
  >
    <rect class="box" class:on x={cols.m0 + 6} y={row.y} width={middle} height={row.h} rx="8" />
    <DrawPicto name="queue" x={cols.m0 + 13} y={row.y + row.h / 2 - 9} size={18} />
    <text class="b" x={cols.m0 + 37} y={row.y + row.h / 2 - (under(row) ? 1.5 : -4.5)}>{fitMiddle(rowName(row.row), middle - 36, '700 13px sans-serif')}</text>
    <text class={row.refused ? 'bad' : 'm'} x={cols.m0 + 37} y={row.y + row.h / 2 + 13} font-size="12">{fitMiddle(under(row), middle - 36, '12px sans-serif')}</text>
    {#if zoom}<Loupe x={cols.m0 + 6 + middle} y={row.y} />{/if}
  </g>
  {#each [...row.writers, ...row.readers] as p (p.key)}
    {@const x = p.side === 'write' ? cols.l0 : cols.r0}
    {#if p.more}
      <Pill {x} y={p.y} w={side} h={drawn.pillHeight} text={tn('securityAcl.more', p.more)} tint="plain" />
    {:else}
      {@const pick = `p:${p.principal}`}
      {@const zoomed = secPick.opens(pick)}
      <g class="pick" class:zoom={zoomed} role="button" tabindex="0" aria-label={bubble(p, row)} use:tip={zoomed ? t('again.again', { name: who(p.principal) }) : bubble(p, row)} aria-pressed={chosenAccount === p.principal} onclick={() => show(pick)} onkeydown={(e) => key(e, pick)} data-testid="acl-pill" data-principal={p.principal} data-side={p.side} data-state={p.state}>
        <Pill {x} y={p.y} w={side} h={drawn.pillHeight} text={who(p.principal)} note={note(p.note)} tint={tint(p)} refused={p.state === 'deny'} on={chosenAccount === p.principal || (on && p.everyone)} dim={faded(p)} bubble="" />
        {#if zoomed}<Loupe x={x + side} y={p.y - drawn.pillHeight / 2} />{/if}
      </g>
    {/if}
  {/each}
{/each}

<Beyond {rights} x={cols.z0} w={cols.z1 - cols.z0} y0={38} y1={h - 8} />

<style>
  .bed {
    fill: url(#gd-body);
    stroke: var(--border-strong);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .pick {
    cursor: pointer;
  }
  .zoom {
    cursor: zoom-in;
  }
  .dim {
    opacity: 0.25;
  }
</style>
