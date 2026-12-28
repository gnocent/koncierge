<script lang="ts">
  import Around from '../../../components/frame/Around.svelte';
  import { href } from '../../../lib/router.svelte';
  // The column of History: the figures of the intervention opened and the ways out, then the whole report, unfolded on demand.
  import type { ComponentProps, Snippet } from 'svelte';
  import AnnotationForm from '../../../components/AnnotationForm.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { faultOf, momentOf, newDraft, noteBody, refusalOf, type NoteDraft } from '../../../lib/annotations';
  import type { OperationDetail } from '../../../lib/api';
  import { addAnnotation } from '../../../lib/api/chronicle';
  import { ApiError } from '../../../lib/api/http';
  import { count, span, when } from '../../../lib/groupSay';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { local, localMoment } from '../../../lib/localDate';
  import { calledOff, detailState, type Row } from './rows';

  let { cluster, row, detail, failed, asked, now, operates, hrefs, onredo, full }: {
    cluster: string;
    row: Row;
    /** Of the operation of the row, once read. */
    detail: OperationDetail | undefined;
    /** Its reading failed. */
    failed: boolean;
    /** The address names the object. */
    asked: boolean;
    now: number;
    operates: boolean;
    hrefs: { compare: string; events: string; job?: string };
    onredo: () => void;
    /** The whole report: it follows the address, so opening it names the object there. */
    full: { show: () => void; body: Snippet };
  } = $props();

  type Props = ComponentProps<typeof ObjectDetail>;
  const at = (ms: number) => when(ms / 1000, now / 1000);
  const line = (key: string, value: string | undefined, more: Partial<Props['rows'][number]> = {}): Props['rows'] => (value === undefined || value === '' ? [] : [{ label: t(`opb.d.${key}` as Key), value, ...more }]);

  // A job or a restart named by the address shows its piece at once; an operation says its lines first.
  let unfolded = $state<{ id: string; open: boolean } | null>(null);
  const open = $derived(unfolded?.id === row.id ? unfolded.open : asked && row.origin !== 'declared');
  function unfold() {
    unfolded = { id: row.id, open: !open };
    if (unfolded.open && !asked) full.show();
  }

  const rows = $derived.by<Props['rows']>(() => {
    const report = row.op && detail?.operation.id === row.op.id ? detail.report : undefined;
    const course = row.op && detail?.operation.id === row.op.id ? detail.course : undefined;
    const lasted = span(((row.to ?? now) - row.from) / 1000);
    const units = row.total === undefined ? undefined : t('opb.d.of.done', { done: count(row.done ?? 0), of: count(row.total) });
    const head = [...line('start', at(row.from)), ...line('duration', lasted)];
    if (row.origin === 'job') return [...head, ...line('partitions', units), ...line('denied', row.failed ? count(row.failed) : undefined, { tone: 'bad' }), ...line('state', row.state.words), ...line('by', row.by, { whole: true })];
    if (row.origin === 'seen') return [...head, ...line('brokers', row.brokers.join(', ')), ...line('state', row.state.words, { tone: row.state.level, whole: true }), ...line('by', t('opb.d.unknown'))];
    if (row.cancelled) {
      const facts = calledOff(row.op!).flatMap((f) => line(f.key, f.key === 'state' ? row.state.words : f.at ? at(f.at) : f.text, { whole: true }));
      return [...facts, ...line('by', row.by, { whole: true }), ...line('note', row.note, { whole: true })];
    }
    // Not kept is said of a detail read, never of one still awaited or lost.
    const state = detailState(detail, row.op!.id, failed);
    const unread = state === 'read' ? undefined : t(state === 'failed' ? 'opb.d.unread' : 'opb.d.reading');
    const offline = course?.points.length ? Math.max(...course.points.map((p) => p[3])) : undefined;
    const held = report?.expected?.length ?? detail?.held?.length;
    const gone = report?.not_preferred;
    return [
      ...head,
      ...line('units', units),
      ...line('two', course?.most === undefined ? (unread ?? t('opb.d.notkept')) : t('opb.d.atmost', { n: count(course.most) })),
      ...line('offline', offline === undefined ? (unread ?? t('opb.d.notkept')) : offline ? t('opb.d.atmost', { n: count(offline) }) : t('opb.d.none'), offline === undefined ? {} : { tone: offline ? 'bad' : 'ok' }),
      ...line('expected', held === undefined ? undefined : tn('opb.h.held', held)),
      ...line('leaders', gone === undefined ? undefined : gone ? count(gone) : t('opb.d.allback'), gone === undefined ? {} : { tone: gone ? 'warn' : 'ok' }),
      ...line('closer', row.op?.closer ?? (report ? t(`operation.endedBy.${report.ended_by}` as Key) : undefined), { whole: true }),
      ...line('by', row.by, { whole: true }),
      ...line('note', row.note, { whole: true }),
    ];
  });

  // A restart cannot be declared after the fact: what is known of it is written as an annotation, its bounds filled.
  let draft = $state<NoteDraft | null>(null);
  let shown = $state(false);
  let says = $state('');
  let busy = $state(false);
  $effect(() => {
    void row.id;
    draft = null;
    says = '';
  });
  function annotate() {
    says = '';
    shown = false;
    const one = row.brokers.length === 1;
    draft = draft ? null : { ...newDraft(one ? { kind: 'broker', name: String(row.brokers[0]) } : undefined), when: 'date', date: local(row.from), ...(row.to ? { span: 'until', until: local(row.to) } : {}) };
  }
  async function post() {
    shown = true;
    const parse = (v: string) => localMoment(v).ms;
    const m = momentOf(draft!, Date.now(), parse);
    if (faultOf(draft!, Date.now(), parse) !== null || 'fault' in m || busy) return;
    busy = true;
    try {
      await addAnnotation(cluster, noteBody(draft!, m.from, m.to));
      draft = null;
      says = t('note.posted');
    } catch (e) {
      const r = e instanceof ApiError ? refusalOf(e.status, e.message) : { key: 'note.failed' };
      says = t(r.key as Key, r.n === undefined ? undefined : { n: r.n });
    } finally {
      busy = false;
    }
  }

  const links = $derived<Props['links']>([
    ...(row.op ? [{ href: hrefs.compare, more: t('xway.beforeAfter') }] : []),
    ...(hrefs.job ? [{ href: hrefs.job }] : []),
    { href: hrefs.events, more: t('xway.moment') },
  ]);
  // One broker alone: the box of its links.
  const boxed = $derived(row.brokers.length === 1 ? ({ kind: 'broker', ids: [row.brokers[0]] } as const) : undefined);
  const actions = $derived<NonNullable<Props['actions']>>([
    { text: t(open ? 'opb.d.full.close' : 'opb.d.full'), onclick: unfold, testid: 'operations-past-full' },
    ...(row.op && operates ? [{ text: t('opb.d.same'), onclick: onredo, testid: 'operations-past-same' }] : []),
    ...(row.seen && operates ? [{ text: t('opb.d.annotate'), onclick: annotate, testid: 'operations-past-annotate' }] : []),
  ]);
</script>

{#snippet box()}<Around {cluster} target={{ kind: 'broker', ids: [...boxed!.ids] }} keep={href} at={undefined} />{/snippet}

<section data-testid="operations-past-detail" data-id={row.id}>
  <ObjectDetail icon={row.origin === 'job' ? 'reassign' : row.origin === 'seen' ? 'broker' : 'operations'} title={row.short} {rows} {links} {actions} around={boxed ? box : undefined}>
    {#snippet after()}
      {#if draft}
        <div data-testid="note-panel">
          <AnnotationForm {draft} onchange={(d) => (draft = d)} {shown} />
          <p class="row">
            <button class="go" onclick={post} disabled={busy} data-testid="note-save">{t('note.save')}</button>
            <button class="sec-b" onclick={annotate} data-testid="note-cancel">{t('note.cancel')}</button>
          </p>
        </div>
      {/if}
      {#if says}<p role="status" data-testid="note-says">{says}</p>{/if}
    {/snippet}
  </ObjectDetail>
  {#if open && asked}{@render full.body()}{/if}
</section>

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .row {
    display: flex;
    gap: var(--s2);
  }
</style>
