<script lang="ts">
  // The rights of the account chosen, drawn at its right: a block a resource, a line a right with the ACL that decides, a ribbon from the account.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { PrincipalReport } from '../../../lib/api/security';
  import { fitMiddle } from '../../../lib/fitText';
  import { t, tn, type Key } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { aclText } from '../../../lib/security';
  import { tip } from '../../../lib/tip';
  import Mark from '../Mark.svelte';
  import { accountBlocks, aclName, coversKey, HEAD, layoutBlocks, type RightBlock, type RightLine } from './model';

  let {
    report,
    from,
    x,
    end,
    cy,
    top,
    bottom,
    declared = false,
  }: {
    report: PrincipalReport;
    /** The right edge of the card of the account. */
    from: number;
    x: number;
    end: number;
    cy: number;
    top: number;
    bottom: number;
    /** The super users were declared, not read. */
    declared?: boolean;
  } = $props();

  const sup = $derived(report.super_user === true);
  // A super user is above the ACLs: none of them is drawn as what it may or may not do.
  const laid = $derived(layoutBlocks(accountBlocks(sup ? [] : report.patterns), top, bottom));
  const PICTOS: Record<string, Picto> = { topic: 'queue', group: 'people', cluster: 'cluster', transactional_id: 'chain' };

  const label = (b: RightBlock) =>
    b.type === 'cluster' ? t('securityAcl.rights.cluster') : b.name === '*' && (b.type === 'topic' || b.type === 'group') ? t(`securityAcl.rights.all.${b.type}`) : `${b.name}${b.pattern === 'prefixed' ? '*' : ''}`;
  const operations = (l: RightLine) => {
    const said = l.operations.map((op) => t(`securityAcl.op.${op}` as Key)).join(', ');
    return said.charAt(0).toUpperCase() + said.slice(1) + (l.state === 'deny' ? ` : ${t('securityAcl.note.denied')}` : l.by_host ? `, ${t('securityAcl.note.by_host')}` : '');
  };
  const by = (l: RightLine) => (l.acl ? `ACL ${aclName(l.acl, { deny: t('securityAcl.acl.deny'), everyone: t('securityAcl.acl.ofEveryone'), from: (hosts) => t('securityAcl.note.from', { hosts }) })}` : t('securityAcl.accounts.noAcl'));
  const tintOf = (l: RightLine) => (l.operations[0] === 'Read' ? 'read' : l.operations[0] === 'Write' || l.operations[0] === 'IdempotentWrite' ? 'produced' : 'plain');
  const bubble = (b: RightBlock) =>
    [label(b), b.covers ? tn(b.type === 'group' ? 'security.covers.group' : 'security.covers.topic', b.covers.count) : '', b.covers?.sample.join(', ') ?? ''].filter(Boolean).join(' · ');
  const ribbon = (y: number) => `M${from} ${cy + (y - cy) * 0.12}C${(from + x) / 2} ${cy + (y - cy) * 0.12} ${(from + x) / 2} ${y} ${x + 10} ${y}`;
</script>

{#each laid.blocks as b (b.key)}
  {#each b.lines as l, i (i)}
    {#if l.state !== 'none'}<path class="ribbon {l.state === 'deny' ? 'deny' : tintOf(l)}" d={ribbon(b.y + HEAD + (i + 0.5) * laid.lineHeight)} />{/if}
  {/each}
{/each}
{#each laid.blocks as b (b.key)}
  {@const room = end - x - 44 - (b.shared ? 100 : b.covers ? (b.type === 'group' ? 140 : 80) : 0)}
  <g data-testid="pattern-row" data-resource={b.type} data-pattern={b.pattern} data-name={b.name}>
    <rect class="card" x={x} y={b.y} width={end - x} height={b.h} rx="10" />
    <DrawPicto name={PICTOS[b.type] ?? 'lock'} x={x + 10} y={b.y + 7} size={17} />
    <text class="b" x={x + 34} y={b.y + 20} font-size="13" use:tip={bubble(b)}>{fitMiddle(label(b), room, '700 13px sans-serif')}</text>
    {#if b.shared}
      <text class="b warn" x={end - 10} y={b.y + 20} font-size="13" text-anchor="end">{t('securityAcl.rights.shared')}</text>
    {:else if b.covers}
      <text class="m" x={end - 10} y={b.y + 20} font-size="12" text-anchor="end" data-testid="pattern-covers" data-count={b.covers.count}>{tn(coversKey(b.type), b.covers.count, { n: b.covers.count })}</text>
    {/if}
    {#each b.lines as l, i (i)}
      {@const c = b.y + HEAD + (i + 0.5) * laid.lineHeight}
      {@const two = laid.lineHeight >= 33}
      <Mark x={x + 10} y={c - 8} state={l.state} />
      <text class="b" class:bad={l.state === 'deny'} x={x + 34} y={two ? c - 3 : c + 4} font-size="13">{fitMiddle(operations(l), two ? end - x - 44 : (end - x) * 0.55, '700 13px sans-serif')}</text>
      <text class="m" x={two ? x + 34 : end - 10} y={two ? c + 12 : c + 4} font-size="12" text-anchor={two ? 'start' : 'end'} use:tip={by(l)}>{fitMiddle(by(l), two ? end - x - 44 : (end - x) * 0.4 - 30, '400 12px sans-serif')}</text>
    {/each}
    {#if b.deniedTotal}
      <circle class="dot" cx={end - 6} cy={b.y + 6} r="4" data-testid="pattern-denied" data-count={b.deniedTotal} use:tip={t('security.principal.deniedBy', { acls: b.deniedBy.map(aclText).join(' | ') })} />
    {/if}
  </g>
{/each}
{#if !laid.blocks.length}
  <g data-testid="security-none">
    <rect class="card" class:ghost={!sup} x={x} y={cy - 31} width={end - x} height="62" rx="10" />
    <Mark x={x + 12} y={cy - 8} state={sup ? 'allow' : 'none'} />
    <text class="b" x={x + 38} y={cy - 4} font-size="13">{t(sup ? 'securityAcl.rights.everything' : 'securityAcl.rights.nothing')}</text>
    <text class="m" x={x + 38} y={cy + 14} font-size="12">{sup ? t(declared ? 'securityAcl.line.superDeclared' : 'securityAcl.line.super') : t('securityAcl.rights.onlyEveryone')}</text>
  </g>
{/if}
{#if laid.more}<text class="m" x={x} y={bottom + 16} font-size="12">{tn('securityAcl.line.more', laid.more)}</text>{/if}

<style>
  .card {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .ghost {
    stroke-dasharray: 6 5;
  }
  .ribbon {
    fill: none;
    stroke-width: 9;
    opacity: 0.45;
  }
  .ribbon.read {
    stroke: var(--series-2);
  }
  .ribbon.produced {
    stroke: var(--series-1);
  }
  .ribbon.plain {
    stroke: var(--muted);
    opacity: 0.3;
  }
  .ribbon.deny {
    stroke: var(--bad);
    stroke-dasharray: 3 3;
  }
  .warn {
    fill: var(--warn-ink);
  }
  .bad {
    fill: var(--bad-ink);
  }
  .dot {
    fill: var(--bad);
  }
</style>
