<script lang="ts" module>
  import { t } from '../lib/i18n';

  /** A link of the team to what it does about a problem (alerts.procedures): a kind of problem or none (all of them), a label, an address. */
  export interface Procedure {
    kind?: string;
    label: string;
    url: string;
  }

  // internal/config/procedures.go: ValidateProcedures.
  const MAX = 50;
  const LABEL = 80;

  /** The errors of the list, by path of the draft: the same checks as the server, so that a form says them before the diff. */
  export function checkProcedures(list: Procedure[] | undefined): Record<string, string> {
    const e: Record<string, string> = {};
    if (!list) return e;
    if (list.length > MAX) e.procedures = t('settings.form.alerts.err.procedureMany');
    const seen = new Set<string>();
    list.forEach((p, i) => {
      const label = (p.label ?? '').trim();
      if (!label || [...(p.label ?? '')].length > LABEL) e[`procedures[${i}].label`] = t('settings.form.alerts.err.procedureLabel');
      let ok = false;
      try {
        const u = new URL(p.url ?? '');
        ok = (u.protocol === 'http:' || u.protocol === 'https:') && u.hostname !== '' && (p.url ?? '').length <= 2048;
      } catch {
        ok = false;
      }
      if (!ok) e[`procedures[${i}].url`] = t('settings.form.alerts.err.procedureUrl');
      else if (seen.has(`${p.kind ?? ''}\n${p.url}`)) e[`procedures[${i}].url`] = t('settings.form.alerts.err.procedureTwice');
      seen.add(`${p.kind ?? ''}\n${p.url}`);
    });
    return e;
  }
</script>

<script lang="ts">
  // The links of the team under "what to do" (alerts.procedures): for each, the kind of problem it is for (none: all of them), a label and
  // an address. They are read by the box without a restart. Written with the other settings of the alerts, by the same form.
  import { api } from '../lib/api';
  import type { SettingsForm } from '../lib/settingsForm.svelte';
  import FormField from './form/FormField.svelte';
  import NamePicker from './NamePicker.svelte';

  let { form }: { form: SettingsForm } = $props();

  let kinds = $state<string[]>([]);
  $effect(() => {
    const ctl = new AbortController();
    api.remedyCatalog(undefined, ctl.signal).then(
      (c) => (kinds = c.items.map((i) => i.kind).sort()),
      () => {},
    );
    return () => ctl.abort();
  });

  const lines = $derived(form.list('procedures') as Procedure[]);
</script>

<p class="hint" data-testid="settings-procedures-hint">{t('settings.form.alerts.proceduresHint')}</p>
<div class="rows" data-testid="settings-procedures">
  {#each lines as line, i (i)}
    <div class="row" data-testid="settings-procedure" data-index={i}>
      <div class="two">
        <FormField {form} path={`procedures[${i}].label`} label={t('settings.form.alerts.procedureLabel')} maxlength={80} />
        <FormField {form} path={`procedures[${i}].url`} label={t('settings.form.alerts.procedureUrl')} mono placeholder="https://" />
      </div>
      <NamePicker
        title={`${t('settings.form.alerts.procedureKind')} : ${line.kind || t('settings.form.alerts.procedureKindAll')}`}
        names={kinds}
        picked={line.kind ? [line.kind] : []}
        onchange={(v) => form.set(`procedures[${i}].kind`, v[0] ?? '')}
        single
        name={`procedure-kind-${i}`}
      />
      <button type="button" onclick={() => form.remove('procedures', i)} data-testid="settings-procedure-remove">{t('settings.form.remove')}</button>
    </div>
  {/each}
</div>
<button type="button" onclick={() => form.insert('procedures', { label: '', url: '' })} data-testid="settings-procedure-add">{t('settings.form.alerts.addProcedure')}</button>

<style>
  .hint {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .rows {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s2);
  }
  .row {
    display: grid;
    gap: var(--s1);
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .row button {
    justify-self: start;
  }
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 16rem), 1fr));
    gap: var(--s2);
  }
</style>
