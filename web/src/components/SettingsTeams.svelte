<script lang="ts">
  // The form of the teams: one rule per team, in the order that counts (the first team that matches owns the object). It is the proof of
  // the base of the forms (form/ and lib/settingsForm.svelte.ts): the other sections stand on the same bricks.
  import FormField from './form/FormField.svelte';
  import FormList from './form/FormList.svelte';
  import FormRules from './form/FormRules.svelte';
  import SettingsFormPane from './SettingsFormPane.svelte';
  import Teams from '../pages/settings/Teams.svelte';
  import { t } from '../lib/i18n';
  import { router } from '../lib/router.svelte';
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

  interface Team {
    name?: string;
    topics?: string[];
    groups?: string[];
    principals?: string[];
    webhook?: { url?: string };
    mail?: { to?: string[] };
  }

  // internal/config/config_alerts.go: validateTeams. The patterns are checked by the server (Go's regular expressions are not the browser's).
  const MAX_NAME = 64;

  function validate(value: unknown): Record<string, string> {
    const errors: Record<string, string> = {};
    const teams = (Array.isArray(value) ? value : []) as Team[];
    const seen = new Set<string>();
    teams.forEach((tm, i) => {
      const name = tm.name ?? '';
      if (name === '') errors[`[${i}].name`] = t('settings.form.teams.err.nameRequired');
      else if (name !== name.trim() || name === '-' || /\p{Cc}/u.test(name)) errors[`[${i}].name`] = t('settings.form.teams.err.nameForm');
      else if ([...name].length > MAX_NAME) errors[`[${i}].name`] = t('settings.form.teams.err.nameLong', { n: MAX_NAME });
      else if (seen.has(name)) errors[`[${i}].name`] = t('settings.form.teams.err.nameDup');
      seen.add(name);
      if ((tm.topics?.length ?? 0) + (tm.groups?.length ?? 0) + (tm.principals?.length ?? 0) === 0) errors[`[${i}]`] = t('settings.form.teams.err.nothing');
      for (const list of ['topics', 'groups', 'principals'] as const) {
        tm[list]?.forEach((p, j) => {
          if (p === '') errors[`[${i}].${list}[${j}]`] = t('settings.form.teams.err.emptyPattern');
        });
      }
      const url = tm.webhook?.url ?? '';
      if (url !== '' && !/^https?:\/\//.test(url)) errors[`[${i}].webhook.url`] = t('settings.form.teams.err.webhook');
      tm.mail?.to?.forEach((to, j) => {
        if (to.trim() === '' || /[\r\n]/.test(to)) errors[`[${i}].mail.to[${j}]`] = t('settings.form.teams.err.mail');
      });
    });
    return errors;
  }

  const form = formOf('teams', { known: ['[].name', '[].topics', '[].groups', '[].principals', '[].webhook.url', '[].mail.to'], empty: () => [], validate });

  const readOnly = $derived(info.read_only || locked);
  const open = () => router.set({ edit: '1' });
  function add() {
    form.insert('', { name: '' });
    open();
  }

  const one = (list?: string[]) => (list?.length ? list.join(', ') : '—');
  const summary = (item: unknown) => {
    const tm = item as Team;
    return `${t('settings.form.teams.topics')} ${one(tm.topics)} · ${t('settings.form.teams.groups')} ${one(tm.groups)}`;
  };
</script>

<SettingsFormPane {form} {info} {locked} {onchange} {onlost} {onsee}>
  {#snippet drawing()}
    <Teams teams={form.list('')} {readOnly} onedit={open} onadd={add} />
  {/snippet}
  {#snippet fields()}
    <button type="button" class="back" onclick={() => router.set({ edit: null })} data-testid="settings-draw-back">{t('settingsLimits.limits.draw')}</button>
    <FormRules
      {form}
      title={(item, i) => (item as Team).name || t('settings.form.teams.new', { n: i + 1 })}
      {summary}
      blank={() => ({ name: '' })}
      addLabel={t('settings.form.teams.add')}
      emptyTitle={t('settings.form.teams.empty')}
      emptyBody={t('settings.form.teams.emptyBody')}
    >
      {#snippet rule(at)}
        <div class="two">
          <FormField {form} path="{at}.name" label={t('settings.form.teams.name')} yamlKey="teams[].name" hint={t('settings.form.teams.nameHint', { n: MAX_NAME })} />
          <FormField {form} path="{at}.webhook.url" label={t('settings.form.teams.webhook')} yamlKey="teams[].webhook.url" hint={t('settings.form.teams.webhookHint')} mono placeholder="https://" />
        </div>
        <FormList {form} path="{at}.topics" label={t('settings.form.teams.topics')} yamlKey="teams[].topics" hint={t('settings.form.teams.topicsHint')} addLabel={t('settings.form.teams.addPattern')} />
        <FormList {form} path="{at}.groups" label={t('settings.form.teams.groupsLabel')} yamlKey="teams[].groups" addLabel={t('settings.form.teams.addPattern')} />
        <FormList {form} path="{at}.principals" label={t('settings.form.teams.principals')} yamlKey="teams[].principals" hint={t('settings.form.teams.principalsHint')} addLabel={t('settings.form.teams.addPattern')} />
        <FormList {form} path="{at}.mail.to" label={t('settings.form.teams.mail')} yamlKey="teams[].mail.to" hint={t('settings.form.teams.mailHint')} addLabel={t('settings.form.teams.addMail')} mono={false} />
      {/snippet}
    </FormRules>
    <p class="muted small">{t('settings.form.teams.order')}</p>
  {/snippet}
</SettingsFormPane>

<style>
  .back {
    justify-self: start;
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
</style>
