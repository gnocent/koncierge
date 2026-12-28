<script lang="ts">
  // The editor of a rule (figure 2): the sentence that says it in words, the fields, what will be written. A rule that exists is read from
  // the section `alerts` as it is written (so that nothing it holds that the form does not know is lost); a new one starts from a form given by
  // the screen that opens it (the group, the curve, a model).
  import { untrack } from 'svelte';
  import EventFields from './EventFields.svelte';
  import RuleFields from './RuleFields.svelte';
  import RuleReplay from './RuleReplay.svelte';
  import Blocks from '../Blocks.svelte';
  import { api, type ClusterRulesView, type RuleCatalog } from '../../lib/api';
  import { clusters } from '../../lib/clusters.svelte';
  import { quoted, timeOfDay } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { ruleSentence } from '../../lib/rules';
  import { checkRule, emptyForm, formToRule, MODELS, ruleToForm, specOfApi, startFromModel, termsOf, writtenText, type Model, type FieldProblem, type RuleForm } from '../../lib/ruleEdit';
  import { checkEvent, emptyEventForm, eventSpecOfApi, eventToForm, formToEvent, type EventForm } from '../../lib/eventEdit';
  import { eventsOf, failureWords, readAlerts, rulesOf, withKey, writeAlerts, type AlertsDoc, type Outcome } from '../../lib/ruleSave';
  import RuleSaved from './RuleSaved.svelte';
  import { inRepair, settingsApi } from '../../lib/settings';

  let {
    cluster,
    view,
    edit = '',
    start,
    from = '',
    onclose,
    onsaved,
  }: {
    cluster: string;
    view: ClusterRulesView;
    /** The name of the rule to change; empty for a new one. */
    edit?: string;
    /** A new rule: the form it starts from. */
    start?: RuleForm;
    /** What the new rule starts from, in words (a group, a topic). */
    from?: string;
    onclose: () => void;
    /** A version was written: the view is read again. */
    onsaved?: () => void;
  } = $props();

  // The name of the rule being changed: set by a creation, so that the next save changes it.
  // svelte-ignore state_referenced_locally
  let current = $state(edit);
  let busy = $state(false);
  let outcome = $state<Outcome | null>(null);
  let confirming = $state(false);
  let deleted = $state(false);
  let deletedName = $state('');
  let copied = $state(false);
  // Where nobody can write, even a super administrator: the section kept by the file, the repair mode.
  let locked = $state<Outcome | null>(null);
  let catalog = $state.raw<RuleCatalog | null>(null);
  // The brokers of the cluster, to offer as blocks; null while unknown (the rule keeps the brokers it names all the same).
  let brokerIds = $state.raw<number[] | null>(null);
  let form = $state<RuleForm | null>(null);
  // A rule is on a measure (`form`) or on events (`eventForm`): the block « Événements » of « Sur quoi » says which. One that exists keeps its kind.
  let kind = $state<'threshold' | 'event'>('threshold');
  let eventForm = $state<EventForm | null>(null);
  let doc = $state.raw<AlertsDoc | null>(null);
  let failure = $state('');
  let gone = $state(false);
  let showWritten = $state(false);
  // What the server refused in the draft, by field: said at the field like the checks of the form.
  let refused = $state<FieldProblem[]>([]);
  // Changes the fields when a model is picked: the fields are made again from it.
  let generation = $state(0);
  const readOnly = $derived(!view.can_write);
  const clusterIds = $derived(clusters.list.map((c) => c.id));

  // What the server refused is cleared when the rule changes.
  $effect(() => {
    if (form || eventForm) {
      JSON.stringify([form, eventForm]);
      refused = [];
    }
  });

  const asNew = (f: RuleForm): RuleForm => ({ ...f, clusters: f.clusters.length ? f.clusters : [cluster] });

  // Read once, when the editor opens: the view is read again every few seconds, and that must not make the form again.
  $effect(() => {
    let alive = true;
    untrack(() => load(() => alive));
    return () => {
      alive = false;
    };
  });

  async function load(isAlive: () => boolean) {
    const name = edit;
    const initial = start;
    {
      try {
        const [cat, d, over, ids] = await Promise.all([
          api.ruleCatalog(),
          view.can_write ? readAlerts() : Promise.resolve(null),
          view.can_write ? settingsApi.overview() : Promise.resolve(null),
          api.clusterBrokerIds(cluster).catch(() => null),
        ]);
        if (!isAlive()) return;
        catalog = cat;
        brokerIds = ids;
        doc = d;
        locked = d?.section.read_only ? { kind: 'file' } : over && inRepair(over) ? { kind: 'repair' } : null;
        if (name) {
          const written = d ? rulesOf(d).find((r) => r.name === name) : undefined;
          const writtenEvent = d ? eventsOf(d).find((r) => r.name === name) : undefined;
          const shown = (view.items ?? []).find((r) => r.name === name);
          const spec = written ?? (shown && shown.kind !== 'event' && !writtenEvent ? specOfApi(shown) : undefined);
          const eventSpec = writtenEvent ?? (!spec && shown && shown.kind === 'event' ? eventSpecOfApi(shown) : undefined);
          if (!spec && !eventSpec) {
            gone = true;
            return;
          }
          if (eventSpec) {
            kind = 'event';
            eventForm = eventToForm(eventSpec);
          } else if (spec) form = ruleToForm(spec);
        } else {
          form = asNew(initial ?? emptyForm());
        }
        generation++;
      } catch (e) {
        if (isAlive()) failure = failureWords(e);
      }
    }
  }

  // The other rules, to refuse a name twice: the section when it is read, else the rules of this cluster.
  const others = $derived((doc ? [...rulesOf(doc), ...eventsOf(doc)].map((r) => r.name) : (view.items ?? []).map((r) => r.name)).filter((n) => n !== current));
  const canSave = $derived(!readOnly && !locked && !!doc);
  const problems = $derived(kind === 'event' ? (eventForm && catalog ? checkEvent(eventForm, others, catalog.environments, clusterIds) : []) : form && catalog ? checkRule(form, catalog, others) : []);
  const label = (name: string) => tk(`rules.metric.${name}`, {}, name);
  const sentence = $derived.by(() => {
    if (kind === 'event') return eventForm ? eventSentence(eventForm) : '';
    if (!form || !catalog) return '';
    const cond = ruleSentence({ ...termsOf(form, catalog), metric: label(form.metric) });
    const objects = form.brokers.length
      ? t('rules.ed.sentence.objects.brokers', { list: form.brokers.join(', ') })
      : form.match
        ? t('rules.ed.sentence.objects.match', { match: form.match }) + (form.except ? t('rules.ed.sentence.objects.except', { except: form.except }) : '')
        : '';
    const where = !form.clusters.length
      ? t('rules.ed.sentence.where.all')
      : form.clusters.length === 1 && form.clusters[0] === cluster
        ? t('rules.ed.sentence.where.this')
        : t('rules.ed.sentence.where.list', { list: form.clusters.join(', ') });
    const sev = t(`events.severity.${form.severity || 'warn'}` as never);
    const off = form.offIn.length ? t('rules.ed.sentence.off', { list: form.offIn.map((e) => t(`home.environment.${e === 'undeclared' ? 'none' : e}` as never)).join(', ') }) : '';
    return t('rules.ed.sentence', { cond, objects, where, off, sev });
  });
  // The rule on events in words: « Prévenir une fois quand un topic est supprimé ou créé… ».
  const whereOf = (clusters: string[]) =>
    !clusters.length ? t('rules.ed.sentence.where.all') : clusters.length === 1 && clusters[0] === cluster ? t('rules.ed.sentence.where.this') : t('rules.ed.sentence.where.list', { list: clusters.join(', ') });
  function eventSentence(f: EventForm): string {
    if (!f.types.length) return t('rules.ev.sentence.empty', { where: whereOf(f.clusters), sev: t(`events.severity.${f.severity || 'warn'}` as never) });
    const what = f.types.map((x) => quoted(t(`event.${x}` as never))).join(t('rules.ev.or'));
    const objects = f.match ? t('rules.ev.sentence.match', { match: f.match }) + (f.except ? t('rules.ed.sentence.objects.except', { except: f.except }) : '') : f.except ? t('rules.ev.sentence.except', { except: f.except }) : '';
    const off = f.offIn.length ? t('rules.ed.sentence.off', { list: f.offIn.map((e) => t(`home.environment.${e === 'undeclared' ? 'none' : e}` as never)).join(', ') }) : '';
    return t('rules.ev.sentence', { what, objects, where: whereOf(f.clusters), off, sev: t(`events.severity.${f.severity || 'warn'}` as never) });
  }
  // The clusters a rule can be replayed on: those it covers that the reader sees (all of them for a rule of every cluster), this one first.
  const replayOptions = $derived.by(() => {
    const covered = (draft?.clusters as string[] | undefined)?.length ? (draft!.clusters as string[]).filter((c) => clusterIds.includes(c)) : clusterIds;
    return [cluster, ...covered.filter((c) => c !== cluster)];
  });
  const written = $derived(kind === 'event' ? (eventForm ? writtenText(formToEvent(eventForm)) : '') : form ? writtenText(formToRule(form)) : '');
  const keptKeys = $derived(kind === 'event' ? (eventForm ? Object.keys(eventForm.extra) : []) : form ? Object.keys(form.extra) : []);
  const draft = $derived(kind === 'event' ? (eventForm ? formToEvent(eventForm) : undefined) : form ? formToRule(form) : undefined);
  const formName = $derived(kind === 'event' ? (eventForm?.name ?? '') : (form?.name ?? ''));

  // Writes the rules of the section with this one added, changed or taken out, from the version that was read: a save that someone else preceded is a conflict.
  async function write(next: 'save' | 'delete') {
    if (!draft || !doc || busy) return;
    busy = true;
    outcome = null;
    const spec = draft;
    const ev = kind === 'event';
    const list: { name: string }[] = ev ? eventsOf(doc) : rulesOf(doc);
    const found = list.some((r) => r.name === current);
    const name = next === 'delete' ? current : formName;
    const rules = next === 'delete' ? list.filter((r) => r.name !== current) : found ? list.map((r) => (r.name === current ? spec : r)) : [...list, spec];
    const comment = t(next === 'delete' ? 'rules.ed.comment.delete' : found ? 'rules.ed.comment.change' : 'rules.ed.comment.add', { name });
    outcome = await writeAlerts(doc, withKey(doc, ev ? 'events' : 'rules', rules), comment);
    if (outcome.kind === 'refused' && outcome.field) refused = [{ field: outcome.field, code: outcome.code ?? '' }];
    if (outcome.kind === 'saved' || outcome.kind === 'not_applied') {
      try {
        doc = await readAlerts();
      } catch {
        /* the next save reads it again */
      }
      current = next === 'delete' ? '' : formName;
      deleted = next === 'delete';
      if (deleted) deletedName = name;
      confirming = false;
      onsaved?.();
    }
    busy = false;
  }
  // A conflict: the section is read again, and what was typed is saved on it the next time.
  async function take() {
    try {
      doc = await readAlerts();
      outcome = null;
    } catch (e) {
      outcome = { kind: 'error', why: failureWords(e) };
    }
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(written);
      copied = true;
    } catch {
      showWritten = true;
    }
  }

  function model(m: Model | 'empty') {
    kind = 'threshold';
    form = asNew(m === 'empty' ? emptyForm() : startFromModel(m));
    generation++;
  }
  // « Événements » picked on a new rule: the name, the clusters, the severity and the environments are kept; the rest is a rule on events, with no type yet.
  function toEvents() {
    const f = form;
    eventForm = { ...emptyEventForm(), name: f?.name ?? '', severity: f?.severity ?? '', clusters: f?.clusters.length ? [...f.clusters] : [cluster], offIn: f ? [...f.offIn] : [] };
    kind = 'event';
    generation++;
  }
  // One of the four measures picked on a new rule on events: back to a rule on a measure, with what the two have in common kept.
  function toMeasure(scope: 'broker' | 'host' | 'group' | 'topic') {
    const e = eventForm;
    const first = catalog?.metrics.find((m) => m.scope === scope);
    form = asNew({ ...emptyForm(), name: e?.name ?? '', severity: e?.severity ?? '', clusters: e ? [...e.clusters] : [], offIn: e ? [...e.offIn] : [], metric: first?.name ?? '' });
    kind = 'threshold';
    generation++;
  }
</script>

<section class="panel zone ed" aria-label={current ? t('rules.ed.titleEdit', { name: current }) : t('rules.ed.titleNew')} data-testid="rule-editor" data-mode={current ? 'edit' : 'new'}>
  <header>
    <h2>{current ? t('rules.ed.titleEdit', { name: current }) : t('rules.ed.titleNew')}</h2>
    {#if from}<span class="from" data-testid="rule-from">{from}</span>{/if}
    <span class="spacer"></span>
    {#if !current && !readOnly && !deleted}
      <span class="muted small">{t('rules.ed.from')}</span>
      <Blocks
        label={t('rules.ed.from')}
        bare
        name="rule-model"
        choices={[...MODELS, 'empty' as const].map((m) => ({ value: m, text: t(`rules.ed.model.${m}` as never) }))}
        onchange={model}
      />
    {/if}
    <button type="button" class="back" onclick={onclose} data-testid="rule-back">← {t('rules.ed.back')}</button>
  </header>
  {#if failure}
    <p class="banner warn">{t('common.error', { msg: failure })}</p>
  {:else if gone}
    <p class="banner warn" data-testid="rule-gone">{t('rules.ed.gone', { name: edit })}</p>
  {:else if !(form || eventForm) || !catalog}
    <p class="muted">{t('rules.ed.loading')}</p>
  {:else}
    {#if deleted}
      <p data-testid="rule-deleted">{t('rules.ed.deleted', { name: deletedName })}</p>
      {#if outcome}<RuleSaved {outcome} />{/if}
    {:else}
    {#if readOnly}<p class="muted small" data-testid="rule-readonly">{t('rules.ed.readOnly')}</p>{/if}
    {#if locked}<RuleSaved outcome={locked} />{/if}
    <p class="sentence" data-testid="rule-sentence">{sentence}</p>
    {#if view.silent_since}<p class="banner warn" data-testid="rule-silent">{t(kind === 'event' ? 'rules.rpe.silent' : 'rules.rp.silent', { cluster, since: timeOfDay(view.silent_since) })}</p>{/if}
    <div class="cols">
      <div class="left">
        {#key generation}
          {#if kind === 'event' && eventForm}
            <EventFields bind:form={eventForm} {catalog} {problems} shown={refused} {readOnly} {cluster} {clusterIds} scopesOffered={!current && !readOnly} onscope={toMeasure} />
          {:else if form}
            <RuleFields bind:form {catalog} {problems} shown={refused} {readOnly} {cluster} {clusterIds} {brokerIds} eventsOffered={!current && !readOnly} onevents={toEvents} />
          {/if}
        {/key}
    {#if keptKeys.length}<p class="muted small" data-testid="rule-kept">{t('rules.ed.kept', { list: keptKeys.join(', ') })}</p>{/if}
    <div class="foot">
      {#if canSave}
        <button type="button" class="act pri" disabled={busy || problems.length > 0} onclick={() => write('save')} data-testid="rule-save">{busy ? t('rules.ed.saving') : t('rules.ed.save')}</button>
        <button type="button" class="act" onclick={onclose} data-testid="rule-cancel">{t('rules.ed.cancel')}</button>
        {#if current}
          {#if confirming}
            <span class="small" data-testid="rule-delete-ask">{t('rules.ed.deleteAsk', { name: current })}</span>
            <button type="button" class="act bad" disabled={busy} onclick={() => write('delete')} data-testid="rule-delete-confirm">{t('rules.ed.deleteConfirm')}</button>
            <button type="button" class="act" onclick={() => (confirming = false)}>{t('rules.ed.cancel')}</button>
          {:else}
            <button type="button" class="act" onclick={() => (confirming = true)} data-testid="rule-delete">{t('rules.ed.delete')}</button>
          {/if}
        {/if}
      {:else}
        <button type="button" class="act" onclick={copy} data-testid="rule-copy">{copied ? t('rules.ed.copied') : t('rules.ed.copy')}</button>
      {/if}
      <button type="button" class="act sm" onclick={() => (showWritten = !showWritten)} aria-expanded={showWritten} data-testid="rule-written-toggle">{t('rules.ed.written')}</button>
      {#if canSave}<span class="muted small what" data-testid="rule-what">{t(kind === 'event' ? 'rules.ev.what' : 'rules.ed.what')}</span>{/if}
    </div>
    {#if outcome}<RuleSaved {outcome} ontake={take} />{/if}
    {#if showWritten}<pre class="yaml" data-testid="rule-written">{written}</pre>{/if}
      </div>
      <RuleReplay {cluster} options={replayOptions} rule={draft ?? {}} valid={problems.length === 0} onrefused={(field, code) => (refused = [{ field, code }])} />
    </div>
    {/if}
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s3);
    margin-bottom: var(--s2);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .from {
    font-size: var(--t1);
    color: var(--muted);
  }
  .spacer {
    flex: 1;
  }
  .small {
    font-size: var(--t1);
  }
  .sentence {
    padding: var(--s2) var(--s3);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--accent) 9%, transparent);
    border: 1px solid var(--pick-border);
    margin: 0 0 var(--s2);
    line-height: 1.5;
  }
  .cols {
    display: grid;
    grid-template-columns: minmax(0, 1.05fr) minmax(0, 1fr);
    gap: var(--s3);
    align-items: start;
  }
  @media (max-width: 1100px) {
    .cols {
      grid-template-columns: 1fr;
    }
  }
  .what {
    flex: 1 1 20rem;
  }
  .foot {
    display: flex;
    gap: var(--s2);
    align-items: center;
    flex-wrap: wrap;
    margin-top: var(--s2);
  }
  pre.yaml {
    margin: var(--s1) 0 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--well, var(--layer));
    font-family: var(--mono);
    font-size: var(--t1);
    line-height: 1.5;
    overflow-x: auto;
  }
</style>
