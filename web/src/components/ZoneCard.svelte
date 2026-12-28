<script lang="ts">
  // The card of one zone (overlay ?zones=1): the proposal of the register in grey, then the label of the user, which he edits and saves.
  import { api, ApiError, type ZoneLabel, type ZoneLabelBody } from '../lib/api';
  import { dateTime } from '../lib/format';
  import { t, type Key } from '../lib/i18n';
  import { allZones, zoneLabel } from '../lib/zones';
  import type { Domain, Zone, ZoneDecision, ZoneState } from '../lib/zones/types';
  import Blocks, { type Choice } from './Blocks.svelte';

  let { zone, label, readonly = false, onclose, onsaved, onreadonly }: {
    zone: Zone;
    label?: ZoneLabel;
    readonly?: boolean;
    onclose: () => void;
    onsaved: (l: ZoneLabel | null) => void;
    onreadonly: () => void;
  } = $props();

  const DOMAINS: Domain[] = ['socle', 'hors', 'physique', 'donnees', 'consommation', 'exploitation', 'organisation'];
  const STATES: ZoneState[] = ['garde', 'deplacee', 'evolue', 'fusion', 'nouvelle'];
  const DECISIONS: ZoneDecision[] = ['proposee', 'validee', 'refusee'];
  const choices = <T extends string>(list: T[], prefix: string): Choice<T>[] => list.map((v) => ({ value: v, text: t(`${prefix}.${v}` as Key) }));

  // The fields are copied from the label once, when the card opens for a zone (the parent re-creates the card per zone).
  // svelte-ignore state_referenced_locally
  let domain = $state<Domain | undefined>(label?.domain);
  // svelte-ignore state_referenced_locally
  let screen = $state(label?.screen ?? '');
  // svelte-ignore state_referenced_locally
  let view = $state(label?.view ?? '');
  // svelte-ignore state_referenced_locally
  let myState = $state<ZoneState | undefined>(label?.state);
  // svelte-ignore state_referenced_locally
  let decision = $state<ZoneDecision | undefined>(label?.decision);
  // svelte-ignore state_referenced_locally
  let comment = $state(label?.comment ?? '');
  let busy = $state(false);
  let failed = $state(false);
  let locked = $state(false);
  const ro = $derived(readonly || locked);

  const screens = [...new Set(allZones.map((z) => z.to.screen).filter(Boolean))].sort();
  const views = [...new Set(allZones.map((z) => z.to.view ?? '').filter(Boolean))].sort();

  const body = (): ZoneLabelBody => ({
    ...(domain ? { domain } : {}),
    ...(screen.trim() ? { screen: screen.trim() } : {}),
    ...(view.trim() ? { view: view.trim() } : {}),
    ...(myState ? { state: myState } : {}),
    ...(decision ? { decision } : {}),
    ...(comment.trim() ? { comment: comment.trim() } : {}),
  });

  async function put(b: ZoneLabelBody) {
    busy = true;
    failed = false;
    try {
      const saved = await api.putZoneLabel(zone.id, b);
      onsaved(saved);
      if (!saved) {
        domain = myState = decision = undefined;
        screen = view = comment = '';
      }
    } catch (e) {
      if (e instanceof ApiError && (e.status === 403 || e.status === 404)) {
        locked = true;
        onreadonly();
      } else failed = true;
    } finally {
      busy = false;
    }
  }

  const when = (at: string | number) => dateTime(new Date(at).getTime());
  const stateName = (s: ZoneState) => t(`zones.state.${s}` as Key);
</script>

<div class="head">
  <strong>{zone.id} · {zone.name}</strong>
  <button class="x" onclick={onclose} aria-label={t('zones.card.close')}>×</button>
</div>
<dl class="registry" data-testid="zone-registry" aria-label={t('zones.card.registry')}>
  <dt>{t('zones.card.to')}</dt><dd>{zoneLabel(zone)}</dd>
  <dt>{t('zones.card.state')}</dt><dd><span class="dot {zone.state}"></span>{stateName(zone.state)}</dd>
  {#if zone.into}<dt>{t('zones.card.into')}</dt><dd>{zone.into}</dd>{/if}
  {#if zone.proposal}<dt>{t('zones.card.proposal')}</dt><dd>{zone.proposal}</dd>{/if}
</dl>
<form class="mine" onsubmit={(e) => { e.preventDefault(); if (!ro && !busy) put(body()); }} data-testid="zone-form">
  <strong>{t('zones.card.mine')}</strong>
  {#if ro}<p class="warn" data-testid="zone-readonly">{t('zones.card.readonly')}</p>{/if}
  <fieldset disabled={ro || busy}>
    <Blocks label={t('zones.card.domain')} choices={choices(DOMAINS, 'zones.domain')} value={domain ?? null} onchange={(v) => (domain = v)} name="zone-domain" />
    <label>{t('zones.card.screen')}<input list="zone-screens" bind:value={screen} data-testid="zone-screen" /></label>
    <label>{t('zones.card.view')}<input list="zone-views" bind:value={view} data-testid="zone-view" /></label>
    <datalist id="zone-screens">{#each screens as s (s)}<option value={s}></option>{/each}</datalist>
    <datalist id="zone-views">{#each views as v (v)}<option value={v}></option>{/each}</datalist>
    <Blocks label={t('zones.card.myState')} choices={choices(STATES, 'zones.state')} value={myState ?? null} onchange={(v) => (myState = v)} name="zone-state" />
    <Blocks label={t('zones.card.myDecision')} choices={choices(DECISIONS, 'zones.decision')} value={decision ?? null} onchange={(v) => (decision = v)} name="zone-decision" />
    <label>{t('zones.card.comment')}<textarea rows="3" bind:value={comment} data-testid="zone-comment"></textarea></label>
  </fieldset>
  {#if failed}<p class="warn" data-testid="zone-failed">{t('zones.card.failed')}</p>{/if}
  <div class="row">
    <button type="submit" disabled={ro || busy} data-testid="zone-save">{t('zones.card.save')}</button>
    <button type="button" disabled={ro || busy || !label} onclick={() => put({})} data-testid="zone-clear">{t('zones.card.clear')}</button>
  </div>
  {#if label}<p class="muted" data-testid="zone-saved">{t('zones.card.saved', { at: when(label.at), by: label.by })}</p>{/if}
</form>

<style>
  .head { display: flex; justify-content: space-between; gap: 0.5rem; }
  .x { border: 0; background: none; cursor: pointer; color: var(--muted); }
  dl { margin: 0.4rem 0; display: grid; grid-template-columns: auto 1fr; gap: 0.2rem 0.6rem; color: var(--muted); }
  dd { margin: 0; }
  .dot { display: inline-block; width: 0.6rem; height: 0.6rem; border-radius: 50%; background: var(--muted); margin-right: 0.35rem; }
  .mine { border-top: 1px solid var(--border-strong); padding-top: 0.4rem; display: grid; gap: 0.4rem; }
  fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: 0.4rem; min-width: 0; }
  label { display: grid; gap: 0.15rem; }
  input, textarea { font: inherit; width: 100%; box-sizing: border-box; }
  .row { display: flex; gap: 0.4rem; flex-wrap: wrap; }
  .warn { color: var(--bad-ink); margin: 0; }
  .muted { color: var(--muted); margin: 0; }
</style>
