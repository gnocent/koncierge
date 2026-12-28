<script lang="ts">
  // « Give a team », in the right column: the object, the team, the rule, and what the rule does, read before anything is saved.
  import { api } from '../../lib/api';
  import type { TeamRule } from '../../lib/api/flow';
  import { count } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { writeSection } from '../../lib/ruleSave';
  import { session } from '../../lib/session.svelte';
  import { settingsApi, type SectionText } from '../../lib/settings';
  import { NOBODY, type Give } from './address';
  import { told, withRule, type Told } from './attach';

  let {
    give,
    names,
    past,
    onset,
    onsaved,
  }: {
    give: Give;
    /** The teams of the settings, in their order. */
    names: string[];
    past: boolean;
    /** The choice, kept in the address; null: cancelled. */
    onset: (give: Give | null) => void;
    /** The rule is in force: what the screen shows is to be read again. */
    onsaved: () => void;
  } = $props();

  const team = $derived(give.team && give.team !== NOBODY ? give.team : undefined);
  const known = $derived(!!team && names.includes(team));
  let naming = $state(false);
  const fresh = $derived(naming || (!!team && !known));

  const asked = $derived(JSON.stringify([`${give.kind}:${give.name}`, team ?? null, give.rule ?? null]));
  // Counts the conflicts: the section and the effect are then read anew.
  let turn = $state(0);
  let said = $state.raw<Told | null>(null);
  let saving = $state(false);
  let got = $state.raw<{ key: string; turn: number; answer?: TeamRule; section?: SectionText; failed?: string } | null>(null);
  $effect(() => {
    const [key, round] = [asked, turn];
    // Only a super administrator reads the section; it is read with the effect, so that the save is locked on what was shown.
    const admin = !!session.info?.super;
    const [object, to, rule] = JSON.parse(key) as [string, string | null, string | null];
    const stop = new AbortController();
    (async () => {
      const section = admin ? settingsApi.section('teams') : undefined;
      const answer = await api.teamRule(object, to ?? undefined, undefined, stop.signal);
      // A rule of the address that is not one of those offered comes first.
      if (rule !== null && !answer.rules.some((r) => r.pattern === rule)) {
        const one = await api.teamRule(object, to ?? undefined, rule, stop.signal);
        answer.rules = [...one.rules, ...answer.rules];
      }
      const read = await section;
      if (!stop.signal.aborted) got = { key, turn: round, answer, section: read };
    })().catch((e) => !stop.signal.aborted && (got = { key, turn: round, failed: e instanceof Error ? e.message : String(e) }));
    return () => stop.abort();
  });
  // The last answer stays on screen while the next is read; nothing is saved from it.
  const answer = $derived(got?.answer);
  const reading = $derived(got?.key !== asked || got?.turn !== turn);
  const rule = $derived(answer?.rules.find((r) => r.pattern === give.rule) ?? (give.rule === undefined ? (answer?.rules.find((r) => r.proposed) ?? answer?.rules[0]) : undefined));
  const gained = $derived(rule?.gains.reduce((n, g) => n + g.n, 0) ?? 0);
  const objects = (n: number) => tn('eq.give.objects', n, { n: count(n) });

  const kept = $derived(got?.section?.section.read_only ? t('eq.give.file') : undefined);
  const reason = $derived(past ? t('eq.d.pastShut') : session.info?.super ? kept : t('eq.d.adminOnly'));
  const ready = $derived(!reason && !saving && !!team && !reading && !!got?.section && !!rule?.covers);

  async function save() {
    const read = got?.section;
    if (!ready || !read) return;
    saving = true;
    said = null;
    const value = withRule(read.value, team!, give.kind, rule!.pattern);
    const next = told(await writeSection('teams', { section: read.section, base: read.base_version }, value, `${team}: ${rule!.pattern}`));
    saving = false;
    said = next;
    if (next.again) turn++;
    if (next.reload) onsaved();
  }
</script>

<div class="attach" data-testid="team-attach" data-object={`${give.kind}:${give.name}`}>
  <h4>{t('eq.give.title')}</h4>
  <p class="object">{give.name}</p>

  {#if said}
    <p class={said.done && said.reload ? undefined : 'warn'} role="status" data-testid="team-attach-said">{tk(said.key, said.vars, said.key)}</p>
    {#if said.settings}<p><a href={href('/settings', { section: 'teams' })}>{t('eq.give.settings')}</a></p>{/if}
  {/if}

  {#if said?.done}
    <p class="acts"><button type="button" onclick={() => onset(null)} data-testid="team-attach-cancel">{t('eq.give.close')}</button></p>
  {:else}

  <p class="label">{t('eq.d.team')}</p>
  <div class="blocks" role="group" aria-label={t('eq.d.team')}>
    {#each names as n (n)}
      <button type="button" aria-pressed={!fresh && team === n} onclick={() => ((naming = false), onset({ ...give, team: n }))} data-testid="team-attach-team">{n}</button>
    {/each}
    <button type="button" aria-pressed={fresh} onclick={() => ((naming = true), onset({ ...give, team: undefined }))} data-testid="team-attach-new">{t('eq.give.newTeam')}</button>
  </div>
  {#if fresh}
    <input type="text" maxlength="64" value={team ?? ''} placeholder={t('eq.give.teamName')} aria-label={t('eq.give.teamName')} onchange={(e) => onset({ ...give, team: e.currentTarget.value.trim() || undefined })} data-testid="team-attach-name" />
  {/if}

  <p class="label">{t('eq.give.rule')}</p>
  {#if answer}
    <div class="blocks rules" role="group" aria-label={t('eq.give.rule')}>
      {#each answer.rules as r (r.pattern)}
        <button type="button" aria-pressed={rule?.pattern === r.pattern} title={r.pattern} onclick={() => onset({ ...give, rule: r.pattern })} data-testid="team-attach-rule">
          {r.kind === 'prefix' ? t('eq.give.prefix', { start: r.starts ?? '' }) : r.kind === 'name' ? t('eq.give.exact') : r.pattern}
        </button>
      {/each}
    </div>
  {/if}

  <div class="effect" aria-live="polite" data-testid="team-attach-effect">
    {#if !reading && got?.failed}
      <p class="warn">{t('common.error', { msg: got.failed })}</p>
    {:else if reading}
      <p class="muted loading">{t('common.loading')}</p>
    {:else if rule}
      {#if !rule.covers}
        <p class="warn">{t('eq.give.notCovered')}</p>
      {/if}
      {#if !team}
        <p class="muted">{t('eq.give.choose')}</p>
      {:else}
        <p>
          {#if gained}
            {t('eq.give.gives', { objects: objects(gained), team })}
            {rule.gains.map((g) => t('eq.give.on', { n: count(g.n), cluster: g.cluster })).join(', ')}
          {:else}
            {t('eq.give.givesNothing')}
          {/if}
        </p>
        {#each rule.takes as k (`${k.team} ${k.cluster}`)}
          <p class="warn">{t('eq.give.takes', { objects: objects(k.n), team: k.team, cluster: k.cluster })} {k.names.join(', ')}{k.n > k.names.length ? '…' : ''}</p>
        {/each}
        {#if rule.kept}<p class="muted">{tn('eq.give.kept', rule.kept, { n: count(rule.kept) })}</p>{/if}
        {#if answer?.new_team}<p class="muted">{t('eq.give.last')}</p>{/if}
      {/if}
      {#if answer?.unread?.length}<p class="warn">{t('eq.give.unread', { clusters: answer.unread.join(', ') })}</p>{/if}
      {#if answer?.groups_incomplete?.length}<p class="warn">{t('eq.give.incomplete', { clusters: answer.groups_incomplete.join(', ') })}</p>{/if}
      {#if answer?.partial}<p class="muted">{t('eq.give.partial')}</p>{/if}
    {/if}
  </div>

  <p class="acts">
    <button type="button" disabled={!ready} title={reason} onclick={save} data-testid="team-attach-save">{t('eq.give.save')}</button>
    <button type="button" onclick={() => onset(null)} data-testid="team-attach-cancel">{t('eq.give.cancel')}</button>
  </p>
  {#if reason}<p class="muted">{reason}</p>{/if}
  {/if}
</div>

<style>
  h4 {
    margin: 0;
  }
  p {
    margin: var(--s2) 0;
    overflow-wrap: anywhere;
  }
  .object {
    font-weight: 600;
  }
  .label {
    margin-bottom: var(--s1);
    color: var(--muted);
  }
  .blocks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    max-height: 184px;
    overflow: hidden auto;
  }
  .blocks button {
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .rules {
    flex-direction: column;
    align-items: flex-start;
  }
  input {
    width: 100%;
    margin-top: var(--s2);
  }
  .warn {
    color: var(--warn-ink);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
</style>
