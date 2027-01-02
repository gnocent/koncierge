<script lang="ts">
  // The axis « Accès »: one line per account, its ACLs stacked, then the three operations on the consumer group; after them the super users,
  // who go round the ACLs, and every other account. A denial is red and wins. The ribbons run from the account to the doors.
  import type { Picto } from '../../../lib/pictos';
  import { dateTime, dayDate } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import { OPERATIONS, type AccessFacts, type Account, type Line, type Operation, type OpState } from './access';
  import Sign from './Sign.svelte';

  let { facts, picked, onpick }: { facts: AccessFacts; picked: string | null; onpick: (principal: string) => void } = $props();

  const supers = $derived(facts.supers);
  const noSupers = $derived(!!supers && supers.list !== null && !supers.list.length);
  const rows = $derived(facts.accounts.length + 1 + (facts.others !== null ? 1 : 0));
  // What every other account may do: allowed, refused, or not known.
  const others = $derived(facts.others === 'allow' ? 'allow' : facts.others === 'deny' ? 'none' : 'unknown');

  const scope = (l: Line) => {
    const s = t(`gsettings.access.scope.${l.scope}`, { p: l.acl.name });
    return l.host === null ? s : t('gsettings.access.from', { scope: s, host: l.host });
  };
  const word = (s: OpState['state'] | 'unknown') => t(s === 'allow' || s === 'implied' ? 'gsettings.access.allowed' : s === 'deny' ? 'gsettings.access.refused' : s === 'unknown' ? 'gsettings.access.unknown' : 'gsettings.access.notAllowed');
  const under = (o: OpState): string[] => [
    ...(o.state === 'implied' && o.from ? [t('gsettings.access.implied', { op: o.from })] : []),
    ...o.hosts.map((h) => t(h.effect === 'allow' ? 'gsettings.access.hostAllow' : 'gsettings.access.hostDeny', { h: h.host })),
  ];
  const name = (a: Account) => (a.everyone ? t('security.access.everyone') : t('gsettings.access.account'));
  const denies = (a: Account) => a.lines.length > 0 && a.lines.every((l) => l.acl.permission === 'deny');
</script>

{#snippet person()}
  <svg class="person" width="30" height="30" viewBox="0 0 24 24" aria-hidden="true">
    <path class="body" d="M4.2 21.4c0-5.5 3.4-8 7.8-8s7.8 2.5 7.8 8z" />
    <circle class="skull" cx="12" cy="7.6" r="4.3" />
  </svg>
{/snippet}
{#snippet pic(n: Picto)}<svg class="sym" width="30" height="30" aria-hidden="true"><Pic name={n} x={0} y={0} size={30} /></svg>{/snippet}

{#snippet door(op: Operation, state: OpState['state'] | 'unknown', notes: string[])}
  <span class="cell" data-op={op} data-state={state}>
    <span class="mark" role="img" aria-label="{op} : {word(state)}">
      {#if state === 'allow' || state === 'implied'}
        <Sign kind="tick" size={32} />
      {:else if state === 'unknown'}
        <span class="dash">–</span>
      {:else}
        <svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true"><path class="cross" class:denied={state === 'deny'} d="M6 6l10 10M16 6L6 16" /></svg>
      {/if}
    </span>
    <span class="notes">
      {#if state === 'deny'}<span class="note bad">{t('gsettings.access.refused')}</span>{/if}
      {#each notes as n (n)}<span class="note">{n}</span>{/each}
    </span>
  </span>
{/snippet}

<div class="grid" role="group" aria-label={t('security.access.title')}>
  <div class="heads">
    <span class="head">{t('gsettings.access.who')}</span>
    <span></span>
    <span class="head"><span use:tip={t('security.access.help')} data-testid="access-method">{t('gsettings.access.byAcl')} <span class="help" aria-hidden="true">?</span></span></span>
    <span></span>
    {#each OPERATIONS as op (op)}
      <span class="op"><b>{op}</b><span>{t(`gsettings.access.what.${op}`)}</span></span>
    {/each}
  </div>
  {#each OPERATIONS as op, i (op)}<span class="door" class:odd={i % 2} style:grid-column={5 + i} style:grid-row="2 / span {rows}" aria-hidden="true"></span>{/each}

  {#each facts.accounts as a, n (a.principal)}
    <div class="row" style:grid-row={n + 2}>
      <button type="button" class="who" aria-pressed={picked === a.principal} onclick={() => onpick(a.principal)} data-testid="access-principal" data-principal={a.principal}>
        {@render person()}
        <span><b>{a.principal}</b><span class="muted">{name(a)}</span></span>
      </button>
      <span class="ribbon" class:red={denies(a)} aria-hidden="true"></span>
      <span class="acls">
        {#each a.lines as l, i (i)}
          <span class="acl" class:deny={l.acl.permission === 'deny'}>
            {@render pic('certificate')}
            <span><b>{t(l.acl.permission === 'deny' ? 'gsettings.access.aclDeny' : 'gsettings.access.acl', { op: l.acl.operation })}</b><span class="muted">{scope(l)}</span></span>
          </span>
        {/each}
      </span>
      <span class="ribbon" class:red={denies(a)} aria-hidden="true"></span>
      {#each OPERATIONS as op (op)}{@render door(op, a.ops[op].state, under(a.ops[op]))}{/each}
    </div>
  {/each}

  <div class="row" style:grid-row={facts.accounts.length + 2} data-testid="access-supers">
    <span class="who" class:none={noSupers}>
      {@render pic('shield')}
      <span><b>{!supers || supers.list === null ? '–' : supers.list.length ? supers.list.map((u) => u.replace(/^User:/, '')).join(', ') : t('gsettings.top.aucun')}</b><span class="muted">{supers?.declared ? t('gsettings.access.supersDeclared', { date: dayDate(supers.declared.at) }) : 'super.users'}</span></span>
    </span>
    {#if supers?.list?.length}
      <span class="through"><span class="pass">{tn('gsettings.access.passes', supers.list.length)}</span></span>
    {:else}
      <span class="said">
        {#if supers && supers.list === null}<span class="muted" data-testid="access-supers-unknown">{t('security.settings.superUnknown')}</span>
        {:else if noSupers}<span class="muted">{t('security.settings.superNone')}</span>{/if}
      </span>
    {/if}
    {#each OPERATIONS as op (op)}{@render door(op, supers?.list?.length ? 'allow' : noSupers ? 'none' : 'unknown', [])}{/each}
  </div>

  {#if facts.others !== null}
    <div class="row" style:grid-row={facts.accounts.length + 3} data-testid={facts.noAcl ? 'access-noacl' : 'access-others'}>
      <span class="who other">
        <span class="faded">{@render person()}</span>
        <span><b>{t(facts.noAcl ? 'gsettings.access.every' : 'gsettings.access.others')}</b></span>
      </span>
      <span class="line" aria-hidden="true"></span>
      <span class="said wide">
        {@render pic('lock')}
        <span>
          {#if facts.noAcl}
            <b>{t('security.access.noACL')}</b>
            <span class="muted" data-testid="access-fallback" data-fallback={facts.others}>{t(`security.access.fallback.${facts.others}` as Key)}</span>
            {#if facts.othersDeclared}<span class="muted" data-testid="access-fallback-declared">{t('security.settings.defaultDeclared', { by: facts.othersDeclared.by, at: dateTime(facts.othersDeclared.at) })}</span>{/if}
          {:else if facts.others === 'unknown'}
            <b>{t('gsettings.access.unknown')}</b><span class="muted">{tn('gsettings.top.cutList', facts.accounts.length, { count: facts.accounts.length })}</span>
          {:else}
            <b>{t('gsettings.access.refused')}</b><span class="muted">{t('gsettings.access.othersDeny')}</span>
          {/if}
        </span>
      </span>
      {#each OPERATIONS as op (op)}{@render door(op, others, [])}{/each}
    </div>
  {/if}
</div>

<style>
  .grid {
    display: grid;
    grid-template-columns: minmax(0, 248px) minmax(var(--s4), 1fr) minmax(0, 320px) minmax(var(--s4), 1fr) repeat(3, 122px);
    row-gap: var(--s4);
    align-content: start;
    font-size: var(--t2);
  }
  .heads,
  .row {
    display: grid;
    grid-column: 1 / -1;
    grid-template-columns: subgrid;
    align-items: center;
    z-index: 1;
  }
  .heads {
    grid-row: 1;
    align-items: end;
  }
  .row {
    min-height: 72px;
  }
  .head {
    color: var(--muted);
    align-self: center;
  }
  .help {
    display: inline-block;
    min-width: 1.4em;
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--t1);
    text-align: center;
  }
  .op {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
  }
  .op span,
  .muted,
  .note {
    color: var(--muted);
    font-size: var(--t1);
  }
  .door {
    z-index: 0;
    margin: 0 var(--s1);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--muted) 5%, var(--surface));
  }
  .door.odd {
    background: color-mix(in srgb, var(--muted) 2%, var(--surface));
  }
  .who,
  .acl,
  .said.wide {
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-width: 0;
    padding: var(--s2) var(--s3);
  }
  .who,
  .acl {
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
  }
  .who {
    align-self: stretch;
    color: inherit;
    font-family: inherit;
    font-size: inherit;
    text-align: left;
  }
  button.who {
    cursor: pointer;
  }
  button.who[aria-pressed='true'] {
    border: 2px solid var(--accent);
    background: var(--accent-soft);
  }
  .who.other {
    border-style: dashed;
  }
  .who > span:last-child,
  .acl > span,
  .said.wide > span {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .acls {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .acl.deny {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 6%, var(--surface));
  }
  .sym,
  .person,
  .faded {
    flex: none;
  }
  .faded {
    opacity: 0.45;
  }
  .body {
    fill: var(--series-2);
    stroke: var(--pic-line);
    stroke-width: 1.25;
  }
  .skull {
    fill: var(--series-1);
    stroke: var(--pic-line);
    stroke-width: 1.25;
  }
  .ribbon,
  .through {
    height: 18px;
    background: linear-gradient(90deg, color-mix(in srgb, var(--ok) 18%, var(--surface)), color-mix(in srgb, var(--ok) 48%, var(--surface)));
  }
  .ribbon.red {
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 18%, var(--surface)), color-mix(in srgb, var(--bad) 48%, var(--surface)));
  }
  .through {
    display: flex;
    grid-column: 2 / 5;
    align-items: center;
    justify-content: center;
  }
  .pass {
    padding: var(--s1) var(--s4);
    border: 1px solid var(--ok);
    border-radius: var(--r2);
    background: var(--surface);
    font-weight: 600;
  }
  .said {
    grid-column: 2 / 5;
    padding: 0 var(--s3);
  }
  .line {
    height: 2px;
    background: var(--border-strong);
  }
  .said.wide {
    grid-column: 3 / 5;
  }
  /* The mark stays in the middle of the line of the account, its notes under it. */
  .cell {
    display: grid;
    grid-template-rows: 1fr auto 1fr;
    align-self: stretch;
    justify-items: center;
    padding: 0 var(--s1);
    text-align: center;
  }
  .cell .mark {
    grid-row: 2;
  }
  .cell .notes {
    display: flex;
    grid-row: 3;
    flex-direction: column;
  }
  .cross {
    stroke: color-mix(in srgb, var(--muted) 55%, var(--surface));
    stroke-width: 2.6;
    stroke-linecap: round;
  }
  .cross.denied {
    stroke: var(--bad);
  }
  .note.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .dash {
    color: var(--muted);
  }
  @media (max-width: 700px) {
    .grid {
      grid-template-columns: repeat(3, minmax(0, 1fr));
      row-gap: var(--s2);
    }
    .heads > :not(.op),
    .door,
    .ribbon,
    .line {
      display: none;
    }
    .row {
      row-gap: var(--s2);
      padding-bottom: var(--s3);
      border-bottom: 1px solid var(--border);
    }
    .row > .who,
    .acls,
    .through,
    .said,
    .said.wide {
      grid-column: 1 / -1;
    }
  }
</style>
