<script lang="ts">
  // The form of the alerts: the simple settings only (the delays, the producers that go silent, the certificates, the channels). The lists of
  // rules (thresholds `rules`, `events`, the exceptions `producer_silent.topics`) are not fields: they are kept as they are when the form is
  // saved and counted by the note of the advanced settings. The rules and the events are set in the view Rules of the screen Alerts; the rest, in "YAML (expert)".
  import FormField from './form/FormField.svelte';
  import FormGroup from './form/FormGroup.svelte';
  import FormList from './form/FormList.svelte';
  import FormSecret from './form/FormSecret.svelte';
  import FormToggle from './form/FormToggle.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import SettingsProcedures, { checkProcedures, type Procedure } from './SettingsProcedures.svelte';
  import DiskAxis from '../pages/settings/DiskAxis.svelte';
  import Limits from '../pages/settings/Limits.svelte';
  import { addressOf } from '../pages/settings/facts';
  import { GROUP } from '../pages/settings/limitsFacts';
  import { clusters } from '../lib/clusters.svelte';
  import { timeOfDay } from '../lib/format';
  import { goDuration } from '../lib/goDuration';
  import { t, tn } from '../lib/i18n';
  import { enc, href, router } from '../lib/router.svelte';
  import type { SettingsSection } from '../lib/settings';
  import { formOf } from '../lib/settingsForm.svelte';

  let {
    info,
    locked,
    onchange,
    onlost,
    onsee,
  }: {
    info: SettingsSection;
    locked: boolean;
    onchange: () => void;
    onlost: () => void;
    onsee: (version: number) => void;
  } = $props();

  // The rules are read on a cluster: the first one the person sees.
  const first = $derived(clusters.list[0]);

  interface Alerts {
    min_duration?: string;
    exclude?: string[];
    saturation_days?: number;
    disk_target?: { default?: number; clusters?: Record<string, number> };
    abandoned_days?: number;
    producer_silent?: { min_rate?: number; silence?: string | number };
    future_timestamp?: { ahead?: string | number };
    partitioning?: { under_rate?: number; under_disk_share?: number; over_rate?: number; over_factor?: number; target_rate?: number };
    certificates?: { warn?: string; severe?: string };
    webhook?: { url?: string };
    mail?: { addr?: string; from?: string; to?: string[] };
    procedures?: Procedure[];
  }

  // internal/config/config.go: validate, validateProducerSilent; internal/config/certificates.go: validateCertificates.
  const http = (u: string) => /^https?:\/\//.test(u);
  const days = (n: number | undefined) => n !== undefined && (!Number.isInteger(n) || n < 0);

  function validate(value: unknown): Record<string, string> {
    const e: Record<string, string> = {};
    const a = (value ?? {}) as Alerts;
    if (a.min_duration !== undefined) {
      const ms = goDuration(String(a.min_duration));
      if (ms === null) e.min_duration = t('settings.form.alerts.err.duration');
    }
    const target = (n: unknown) => n !== undefined && !(typeof n === 'number' && n >= 60 && n <= 90 && n % 5 === 0);
    if (target(a.disk_target?.default)) e['disk_target.default'] = t('settings.form.alerts.err.target');
    if (Object.values(a.disk_target?.clusters ?? {}).some(target)) e['disk_target.clusters'] = t('settings.form.alerts.err.target');
    if (days(a.saturation_days)) e.saturation_days = t('settings.form.alerts.err.days');
    if (days(a.abandoned_days)) e.abandoned_days = t('settings.form.alerts.err.days');
    a.exclude?.forEach((k, i) => {
      if (k.trim() === '') e[`exclude[${i}]`] = t('settings.form.alerts.err.kind');
    });
    const p = a.producer_silent;
    if (p?.min_rate !== undefined && !(p.min_rate > 0)) e['producer_silent.min_rate'] = t('settings.form.alerts.err.rate');
    if (p?.silence !== undefined && goDuration(String(p.silence)) === null) e['producer_silent.silence'] = t('settings.form.alerts.err.duration');
    const ahead = a.future_timestamp?.ahead;
    if (ahead !== undefined && ahead !== '') {
      const ms = goDuration(String(ahead));
      if (ms === null) e['future_timestamp.ahead'] = t('settings.form.alerts.err.duration');
      else if (ms < 60_000) e['future_timestamp.ahead'] = t('settings.form.alerts.err.minute');
    }
    for (const k of ['under_rate', 'over_rate', 'over_factor', 'target_rate'] as const) {
      const v = a.partitioning?.[k];
      if (v !== undefined && !(v > 0)) e[`partitioning.${k}`] = t('settings.form.alerts.err.positive');
    }
    const share = a.partitioning?.under_disk_share;
    if (share !== undefined && !(share >= 1 && share <= 100)) e['partitioning.under_disk_share'] = t('settings.form.alerts.err.share');
    const warn = a.certificates?.warn === undefined ? null : goDuration(String(a.certificates.warn), true);
    const severe = a.certificates?.severe === undefined ? null : goDuration(String(a.certificates.severe), true);
    if (a.certificates?.warn !== undefined && (warn === null || warn <= 0)) e['certificates.warn'] = t('settings.form.alerts.err.span');
    if (a.certificates?.severe !== undefined && (severe === null || severe <= 0)) e['certificates.severe'] = t('settings.form.alerts.err.span');
    else if (warn && severe && severe >= warn) e['certificates.severe'] = t('settings.form.alerts.err.severe');
    if (a.webhook?.url !== undefined && !http(a.webhook.url)) e['webhook.url'] = t('settings.form.alerts.err.webhook');
    if (a.mail?.addr !== undefined) {
      if (a.mail.from === undefined) e['mail.from'] = t('settings.form.alerts.err.from');
      if (!a.mail.to?.length) e['mail.to'] = t('settings.form.alerts.err.to');
    }
    a.mail?.to?.forEach((to, i) => {
      if (to.trim() === '' || /[\r\n]/.test(to)) e[`mail.to[${i}]`] = t('settings.form.alerts.err.address');
    });
    Object.assign(e, checkProcedures(a.procedures));
    return e;
  }

  const form = formOf('alerts', {
    known: [
      'min_duration',
      'exclude',
      'saturation_days',
      'disk_target',
      'abandoned_days',
      'producer_silent.min_rate',
      'producer_silent.silence',
      'future_timestamp.ahead',
      'partitioning.under_rate',
      'partitioning.under_disk_share',
      'partitioning.over_rate',
      'partitioning.over_factor',
      'partitioning.target_rate',
      'certificates.warn',
      'certificates.severe',
      'webhook.url',
      'mail.addr',
      'mail.from',
      'mail.to',
      'mail.username',
      'mail.password_file',
      'procedures[].kind',
      'procedures[].label',
      'procedures[].url',
    ],
    empty: () => ({}),
    validate,
  });

  const a = $derived((form.draft ?? {}) as Alerts);
  const delays = $derived(t('settings.form.alerts.delaysSummary', { d: a.min_duration ?? '2m', s: a.saturation_days ?? 7, a: a.abandoned_days ?? 3 }));
  const TARGETS = [60, 65, 70, 75, 80, 85, 90];
  const defaultTarget = $derived(a.disk_target?.default ?? 85);
  const own = $derived(a.disk_target?.clusters ?? {});
  const targetSummary = $derived(t('settings.form.alerts.targetSummary', { d: defaultTarget, n: Object.keys(own).length }));
  /** Takes the objective of a cluster, 0 for the default: the draft keeps only the clusters that have their own. */
  function pick(id: string, n: number) {
    const next = { ...own };
    if (n === 0) delete next[id];
    else next[id] = n;
    form.set('disk_target.clusters', Object.keys(next).length ? next : undefined);
  }
  /** The brokers of a cluster that the last reading puts at the objective or over it, the fullest first. */
  const above = (c: (typeof clusters.list)[number], pct: number) => (c.disk_percents ?? []).filter((b) => b.percent >= pct).sort((x, y) => y.percent - x.percent);
  // The group that the box of the drawing was about opens with the form.
  const lu = $derived(addressOf(router.query).lu);
  const asked = (group: string) => !!lu && GROUP[lu as keyof typeof GROUP] === group;
  /** Back to the drawing: the draft stays. */
  const draw = () => router.set({ edit: null });
  // The clusters with their own objective; the others follow the choice made for all.
  const apart = $derived(clusters.list.filter((c) => own[c.id] !== undefined));
  const rest = $derived(clusters.list.filter((c) => own[c.id] === undefined));
  let adding = $state(false);

  const futureSummary = $derived(t('settings.form.alerts.futureSummary', { a: a.future_timestamp?.ahead ?? '1h' }));
  const silent = $derived(t('settings.form.alerts.silentSummary', { r: a.producer_silent?.min_rate ?? 1, s: a.producer_silent?.silence ?? '1h' }));
  const MIB = 1 << 20;
  const split = $derived(
    t('settings.form.alerts.splitSummary', { u: (a.partitioning?.under_rate ?? 5 * MIB) / MIB, d: a.partitioning?.under_disk_share ?? 10, o: (a.partitioning?.over_rate ?? 1024) / 1024 }),
  );
  const certs = $derived(t('settings.form.alerts.certsSummary', { w: a.certificates?.warn ?? '30d', s: a.certificates?.severe ?? '7d' }));
  const procSummary = $derived(a.procedures?.length ? tn('settings.form.alerts.proceduresSummary', a.procedures.length) : t('settings.form.alerts.proceduresNone'));
  const channels = $derived([a.webhook?.url ? 'webhook' : '', a.mail?.addr ? t('settings.form.alerts.mail') : ''].filter(Boolean).join(' · ') || t('settings.form.alerts.noChannel'));
</script>

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee}>
  {#snippet drawing()}
    <Limits value={form.draft} {info} onopen={(at) => router.set({ lu: at, edit: '1' })} />
  {/snippet}
  {#snippet fields()}
    <button type="button" class="back" onclick={draw} data-testid="settings-draw-back">{t('settingsLimits.limits.draw')}</button>
    <FormGroup title={t('settings.form.alerts.delays')} summary={delays} errors={['min_duration', 'saturation_days', 'abandoned_days', 'exclude'].reduce((n, p) => n + form.errorsUnder(p), 0)} open testid="settings-group:delays">
      <div class="two">
        <FormField {form} path="min_duration" label={t('settings.form.alerts.minDuration')} yamlKey="alerts.min_duration" hint={t('settings.form.alerts.minDurationHint')} mono placeholder="2m" />
        <FormField {form} path="saturation_days" label={t('settings.form.alerts.saturation')} yamlKey="alerts.saturation_days" hint={t('settings.form.alerts.saturationHint')} type="number" min={0} placeholder="7" />
        <FormField {form} path="abandoned_days" label={t('settings.form.alerts.abandoned')} yamlKey="alerts.abandoned_days" hint={t('settings.form.alerts.abandonedHint')} type="number" min={0} placeholder="3" />
      </div>
      <FormList {form} path="exclude" label={t('settings.form.alerts.exclude')} yamlKey="alerts.exclude" hint={t('settings.form.alerts.excludeHint')} addLabel={t('settings.form.alerts.addKind')} />
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.target')} summary={targetSummary} errors={form.errorsUnder('disk_target')} open testid="settings-group:target">
      <p class="muted small">{t('settings.form.alerts.targetHelp')}</p>
      <ul class="uses small muted">
        <li>{t('settings.form.alerts.targetAlert')}</li>
        <li>{t('settings.form.alerts.targetPlan')}</li>
        <li>{t('settings.form.alerts.targetProjection')}</li>
      </ul>
      <FormToggle {form} path="disk_target.default" label={t('settings.form.alerts.targetDefault')} yamlKey="alerts.disk_target.default" fallback={85} choices={TARGETS.map((n) => ({ value: n, text: `${n} %` }))} />
      <DiskAxis rows={clusters.list.map((c) => ({ id: c.id, name: c.name, dots: c.disk_percents ?? [], own: own[c.id] }))} target={defaultTarget} />
      {#if !apart.length}<p class="muted small">{t('settingsLimits.limits.apart.none')}</p>{/if}
      {#each apart as c (c.id)}
        {@const mine = own[c.id] ?? 0}
        {@const pct = mine || defaultTarget}
        {@const over = above(c, pct)}
        <div data-testid="settings-target:{c.id}">
          <FormToggle
            {form}
            path="disk_target.clusters"
            label={c.name}
            yamlKey="alerts.disk_target.clusters"
            current={mine}
            onpick={(v) => pick(c.id, Number(v))}
            choices={[{ value: 0, text: mine ? t('settings.form.alerts.targetDefault') : t('settings.form.alerts.targetDefaultOf', { n: defaultTarget }) }, ...TARGETS.map((n) => ({ value: n, text: `${n} %` }))]} />
          {#if !c.disk_percents?.length}
            <p class="muted small" data-testid="settings-target-note:{c.id}">{t('settings.form.alerts.targetUnread')}</p>
          {:else}
            {@const at = timeOfDay(c.disk_percents[0].at)}
            {#if over.length}
              <p class="warn-note small" data-testid="settings-target-above:{c.id}" data-count={over.length}>
                <strong>{t('settings.form.alerts.targetAbove', { n: over.length, cluster: c.name, pct, list: over.map((b) => `${b.broker} (${b.percent} %)`).join(', ') })}</strong>
                {t('settings.form.alerts.targetAboveWhat', { at })}
              </p>
            {:else}
              <p class="muted small" data-testid="settings-target-note:{c.id}">{t('settings.form.alerts.targetNone', { at })}</p>
            {/if}
          {/if}
        </div>
      {/each}
      {#if rest.length}
        <div class="adding">
          <button type="button" aria-expanded={adding} onclick={() => (adding = !adding)} data-testid="settings-target-add">{t('settingsLimits.limits.apart.add')}</button>
          {#if adding}
            <div class="blocks" role="group" aria-label={t('settingsLimits.limits.apart.pick')}>
              {#each rest as c (c.id)}
                <button type="button" onclick={() => (pick(c.id, defaultTarget), (adding = false))} data-testid="settings-target-add:{c.id}">{c.name}</button>
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.silent')} summary={silent} errors={form.errorsUnder('producer_silent')} open={asked('silent')} testid="settings-group:silent">
      <div class="two">
        <FormField {form} path="producer_silent.min_rate" label={t('settings.form.alerts.minRate')} yamlKey="alerts.producer_silent.min_rate" hint={t('settings.form.alerts.minRateHint')} type="number" min={0} placeholder="1" />
        <FormField {form} path="producer_silent.silence" label={t('settings.form.alerts.silence')} yamlKey="alerts.producer_silent.silence" hint={t('settings.form.alerts.silenceHint')} mono placeholder="1h" />
      </div>
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.future')} summary={futureSummary} errors={form.errorsUnder('future_timestamp')} open={asked('future')} testid="settings-group:future">
      <FormField {form} path="future_timestamp.ahead" label={t('settings.form.alerts.ahead')} yamlKey="alerts.future_timestamp.ahead" hint={t('settings.form.alerts.aheadHint')} mono placeholder="1h" />
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.split')} summary={split} errors={form.errorsUnder('partitioning')} open={asked('split')} testid="settings-group:split">
      <p class="muted small">{t('settings.form.alerts.splitHelp')}</p>
      <div class="two">
        <FormField {form} path="partitioning.under_rate" label={t('settings.form.alerts.underRate')} yamlKey="alerts.partitioning.under_rate" hint={t('settings.form.alerts.underRateHint')} type="number" min={0} scale={1048576} placeholder="5" />
        <FormField {form} path="partitioning.under_disk_share" label={t('settings.form.alerts.underDisk')} yamlKey="alerts.partitioning.under_disk_share" hint={t('settings.form.alerts.underDiskHint')} type="number" min={1} max={100} placeholder="10" />
        <FormField {form} path="partitioning.over_rate" label={t('settings.form.alerts.overRate')} yamlKey="alerts.partitioning.over_rate" hint={t('settings.form.alerts.overRateHint')} type="number" min={0} scale={1024} placeholder="1" />
        <FormField {form} path="partitioning.over_factor" label={t('settings.form.alerts.overFactor')} yamlKey="alerts.partitioning.over_factor" type="number" min={0} placeholder="2" />
        <FormField {form} path="partitioning.target_rate" label={t('settings.form.alerts.targetRate')} yamlKey="alerts.partitioning.target_rate" hint={t('settings.form.alerts.targetRateHint')} type="number" min={0} scale={1048576} placeholder="2.5" />
      </div>
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.certs')} summary={certs} errors={form.errorsUnder('certificates')} open={asked('certs')} testid="settings-group:certs">
      <div class="two">
        <FormField {form} path="certificates.warn" label={t('settings.form.alerts.warn')} yamlKey="alerts.certificates.warn" hint={t('settings.form.alerts.spanHint')} mono placeholder="30d" />
        <FormField {form} path="certificates.severe" label={t('settings.form.alerts.severe')} yamlKey="alerts.certificates.severe" mono placeholder="7d" />
      </div>
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.channels')} summary={channels} errors={form.errorsUnder('webhook') + form.errorsUnder('mail')} open={asked('channels')} testid="settings-group:channels">
      <FormField {form} path="webhook.url" label={t('settings.form.alerts.webhook')} yamlKey="alerts.webhook.url" hint={t('settings.form.alerts.webhookHint')} mono placeholder="https://" />
      <div class="two">
        <FormField {form} path="mail.addr" label={t('settings.form.alerts.mailAddr')} yamlKey="alerts.mail.addr" hint={t('settings.form.alerts.mailAddrHint')} mono placeholder="smtp.example:587" />
        <FormField {form} path="mail.from" label={t('settings.form.alerts.from')} yamlKey="alerts.mail.from" mono />
        <FormField {form} path="mail.username" label={t('settings.form.alerts.username')} yamlKey="alerts.mail.username" />
        <FormSecret {form} path="mail.password_file" label={t('settings.form.alerts.passwordFile')} yamlKey="alerts.mail.password_file" />
      </div>
      <FormList {form} path="mail.to" label={t('settings.form.alerts.to')} yamlKey="alerts.mail.to" addLabel={t('settings.form.alerts.addAddress')} mono={false} />
    </FormGroup>
    <FormGroup title={t('settings.form.alerts.procedures')} summary={procSummary} errors={form.errorsUnder('procedures')} open={asked('procedures')} testid="settings-group:procedures">
      <SettingsProcedures {form} />
    </FormGroup>
    <p class="muted small" data-testid="settings-alerts-rules-note">
      {t('settings.form.alerts.rules')}
      {#if first}<a href={href(`/c/${enc(first.id)}/alerts`, { view: 'rules' })} data-testid="settings-alerts-rules-link">{t('settings.form.alerts.rulesGo')} ↗</a>{:else}{t('settings.form.alerts.rulesGo')}{/if}.
      {t('settings.form.alerts.rulesEvents')}
    </p>
  {/snippet}
</SettingsFormPane>

<style>
  .back {
    justify-self: start;
  }
  .adding,
  .blocks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 18rem), 1fr));
    gap: var(--s3);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .uses {
    margin: 0;
    padding-left: var(--s4);
  }
  .warn-note {
    margin: var(--s1) 0 var(--s2);
    padding: var(--s1) var(--s2);
    border-left: 3px solid var(--warn);
    background: color-mix(in srgb, var(--warn) 10%, transparent);
  }
</style>
