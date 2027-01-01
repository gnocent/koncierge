<script lang="ts">
  // Writing test messages into a topic: the sentence, the figures, then the messages as typed beside the way they would take. Nothing is
  // written here: while typing, the preview is a draft (the last reading and the registry), with no token to run it. « Voir l’aperçu » asks
  // the real one, read again on the cluster.
  import { untrack, type Snippet } from 'svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import Card from '../../../components/frame/Card.svelte';
  import Indicators from '../../../components/frame/Indicators.svelte';
  import { approvalSentence, errorText, noteText } from '../../../lib/actions';
  import { copyText } from '../../../lib/clipboard';
  import ProducePreview from '../../../components/ProducePreview.svelte';
  import { actionRun } from '../../../lib/actionRun.svelte';
  import { api, type ActionPlan, type ProducedOutcome, type ProducedPreview, type ProducedResult } from '../../../lib/api';
  import { clusters } from '../../../lib/clusters.svelte';
  import type { TopicLog } from '../../../lib/api/messages';
  import type { ClusterMap } from '../../../lib/api/home';
  import type { TopicDetail } from '../../../lib/api/topics';
  import { bytes, num, rate, timeOfDay } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { enc, href, router } from '../../../lib/router.svelte';
  import { MAX_BYTES, MAX_MESSAGES, fault, outcomeOf, produceBody, typedBytes, type Side } from '../../../lib/produce';
  import Say from '../Say.svelte';
  import Topics from '../Topics.svelte';
  import Boxes, { type BoxItem } from './Boxes.svelte';
  import Choices from './Choices.svelte';
  import { copiable } from '../read/detail';
  import { formOf, jsonOf, type Field } from './fields';
  import { encodingLacking, onLines, pasted, schemaUnsaid, sentValue } from './paste';
  import Form, { blank, type Typed } from './Form.svelte';
  import { groupsOf, LOG_MOST, placesOf, type WayGroup } from './frame';
  import { causesOf, leftToRead, readWhole, rereadIn, topline, valuesOf, type End } from './top';
  import Way from './Way.svelte';
  import See from '../../../components/frame/See.svelte';
  import { withoutContent } from './hidden';

  let { cluster, name, recent, onchoose, onadvice, ondetail, aside = $bindable() }: {
    cluster: string;
    name: string;
    recent: string[];
    onchoose: (name: string) => void;
    /** The phrase of « Que faire ? ». */
    onadvice?: (text: string) => void;
    /** The topic once read, for the photo of the screen. */
    ondetail?: (detail: TopicDetail) => void;
    /** What stands beside « Que faire ? ». */
    aside?: Snippet;
  } = $props();

  const STEPS = ['write', 'preview', 'send'] as const;
  // Carried only once written.
  const RESULT = { testid: 'produce-result' };

  let drafts = $state<Typed[]>([blank(0)]);
  let current = $state(0);
  let value = $state.raw<Side>({ format: 'text', schema: null });
  let key = $state.raw<Side>({ format: 'text', schema: null });
  let partition = $state<number | null>(null);
  // « Partir d’un message lu »: the address names it, and it is read once. The parameter leaves the address at once, so that coming
  // back to the screen reads, and logs, nothing again.
  const copy = /^(\d+)-(\d+)$/.exec(router.query.get('copy') ?? '');
  let copyFailed = $state('');
  untrack(() => {
    if (!copy || !name) return;
    router.set({ copy: null }, true);
    void startFrom(Number(copy[1]), Number(copy[2]));
  });
  async function startFrom(p: number, o: number) {
    try {
      const m = (await api.messages(cluster, name, { partition: p, offset: o, limit: 1 })).items?.find((x) => x.offset === o);
      // Never what was typed meanwhile, nor a value that is not the one written.
      if (touched) return;
      if (!m || !copiable(m)) return void (copyFailed = t(m ? 'mprod.copy.hidden' : 'mprod.copy.gone', { p, o: num(o) }));
      const headers = Object.entries(m.headers ?? {}).filter(([h]) => !h.toLowerCase().startsWith('koncierge'));
      drafts = [{ ...blank(0), key: m.key_null ? '' : m.key.text, value: m.value.text, headers: headers.map(([h, v]) => `${h}=${v}`).join('\n'), spread: true, needs: { value: m.value.schema, key: m.key_null ? undefined : m.key.schema } }];
    } catch (e) {
      copyFailed = errorText(e, 'message.produce');
    }
  }

  // The lines of the schema of the value, and the version that was read.
  let lines = $state.raw<{ fields: Field[] | null; version: number } | null>(null);
  // Why the registry did not say the schemas of the topic.
  let mute = $state('');
  let retried = $state(0);
  // A topic whose value or key has a schema is written by it, unless a format was chosen meanwhile.
  $effect(() => {
    const [c, n] = [cluster, name];
    void retried;
    mute = '';
    if (!n || !clusters.byId(c)?.schema_registry) return;
    const ctrl = new AbortController();
    api
      .topicSchemas(c, n, ctrl.signal)
      .then(({ items }) => {
        if (ctrl.signal.aborted) return;
        for (const i of items) {
          const format = i.type === 'AVRO' ? 'avro' : i.type === 'JSON' ? 'jsonschema' : i.type === 'PROTOBUF' ? 'protobuf' : null;
          if (!format) continue;
          const side: Side = { format, schema: { subject: i.subject, latest: true } };
          if (i.role === 'value' && untrack(() => value.format === 'text' && (!touched || !!copy))) value = side;
          if (i.role === 'key' && untrack(() => key.format === 'text' && (!touched || !!copy))) key = side;
        }
      })
      .catch((e) => !ctrl.signal.aborted && (mute = errorText(e, 'message.produce')));
    return () => ctrl.abort();
  });
  // A Protobuf schema holds messages: the first is taken while none is picked.
  function firstMessage(side: () => Side, put: (s: Side) => void) {
    $effect(() => {
      const { format, schema } = side();
      if (format !== 'protobuf' || !schema || schema.message) return;
      const ctrl = new AbortController();
      api
        .schemaVersion(cluster, schema.subject, schema.latest ? 'latest' : (schema.version ?? 'latest'), ctrl.signal)
        .then((v) => {
          const message = v.messages?.[0];
          if (message && !ctrl.signal.aborted) put({ format, schema: { ...schema, message } });
        })
        .catch(() => {});
      return () => ctrl.abort();
    });
  }
  firstMessage(() => value, (s) => (value = s));
  firstMessage(() => key, (s) => (key = s));
  const valueSchema = $derived(value.schema ? JSON.stringify(value.schema) : '');
  $effect(() => {
    const [c, asked] = [cluster, valueSchema];
    lines = null;
    if (!asked) return;
    const s = JSON.parse(asked) as NonNullable<Side['schema']>;
    const ctrl = new AbortController();
    api
      .schemaVersion(c, s.subject, s.latest ? 'latest' : (s.version ?? 'latest'), ctrl.signal)
      .then((v) => {
        if (ctrl.signal.aborted) return;
        const form = formOf(v.type, v.schema);
        lines = { fields: 'fields' in form ? form.fields : null, version: v.version };
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const encoded = $derived(value.format !== 'text' && value.format !== 'json');
  // New lines are filled from the values being written, for every message; a message that comes whole, when it comes.
  let filled: Field[] | null = null;
  $effect(() => {
    const fields = lines?.fields;
    if (!fields) return;
    const all = fields !== filled;
    // Read first, whatever `all` says: a message pasted once the lines are there is filled too.
    const spread = drafts.some((d) => d.spread);
    if (!all && !spread) return;
    filled = fields;
    drafts = untrack(() => drafts).map((d) => (all || d.spread ? onLines(fields, d) : d));
  });

  let detail = $state.raw<TopicDetail | null>(null);
  let map = $state.raw<ClusterMap | null>(null);
  let log = $state.raw<TopicLog | null>(null);
  $effect(() => {
    const [c, n] = [cluster, name];
    detail = map = null;
    if (!n) return;
    const ctrl = new AbortController();
    api.topic(c, n, undefined, ctrl.signal).then((r) => !ctrl.signal.aborted && ((detail = r), ondetail?.(r))).catch(() => {});
    api.map(c, undefined, ctrl.signal).then((r) => !ctrl.signal.aborted && (map = r)).catch(() => {});
    return () => ctrl.abort();
  });
  // Where the consumer groups stand on the partitions aimed at, or on the first ones while none is.
  const asked = $derived((partition !== null ? [partition] : (detail?.partitions ?? []).slice(0, LOG_MOST).map((p) => p.id)).join(','));
  $effect(() => {
    const [c, n, ids] = [cluster, name, asked];
    log = null;
    if (!n || !ids) return;
    const ctrl = new AbortController();
    api.topicLogOf(c, n, ids.split(',').map(Number), undefined, ctrl.signal).then((r) => !ctrl.signal.aborted && (log = r)).catch(() => {});
    return () => ctrl.abort();
  });

  const partitions = $derived(placesOf(detail, map));
  const groups = $derived(groupsOf(log));

  const words = { t, tn };
  const touched = $derived(drafts.some((d) => !!(d.key || d.value || d.headers)));
  // The messages as they leave.
  const leaving = $derived(drafts.map((d) => sentValue(lines?.fields ?? null, d)));
  const faults = $derived(leaving.map((d) => !!(d.key || d.value || d.headers) && fault(d, value, key) !== null));
  const lacking = $derived(encodingLacking(drafts, value, key));
  const unsaid = $derived(schemaUnsaid(value, key));
  const lackingWhy = $derived.by(() => {
    if (!lacking) return '';
    const s = lacking.schema;
    const said = t(`mprod.need.${lacking.role}`, { schema: s.subject ? `${s.subject}${s.version ? ` v${s.version}` : ''}` : `#${s.id}` });
    return mute ? `${said} ${t('mprod.registry.mute', { why: mute })}` : said;
  });
  const emptyAt = $derived(drafts.length > 1 && touched ? drafts.findIndex((d) => !(d.key || d.value || d.headers)) + 1 : 0);
  // What Kafka answered, with the messages and the preview they were written from. While it stands, the form asks for nothing: the
  // preview that was written cannot be confirmed again.
  let outcome = $state.raw<{ result: ProducedOutcome; sent: Typed[]; plan: ProducedPreview; replayed?: boolean; entry?: number; at: string } | null>(null);
  // The messages of the last click: the answer may come after the form has moved.
  let clicked: Typed[] = [];
  // A new gesture makes the last preview forgotten, so that the same text asks for its own.
  let fresh = $state(0);
  // Past the ceiling nothing is asked: the server would refuse it.
  const over = $derived(drafts.reduce((n, d) => n + typedBytes(d), 0) > MAX_BYTES);
  const body = $derived(!outcome && name && touched && !mute && !over && !lacking && !unsaid && leaving.every((d) => fault(d, value, key) === null) ? produceBody(name, leaving, partition, value, key) : null);
  const asking = $derived(body ? JSON.stringify(body) : '');

  // The preview of what is typed, a moment after the last key: what a partition depends on is kept, to say it only while it holds.
  const DRAFT_AFTER = 600;
  const aimedOn = $derived(JSON.stringify([partition, key, drafts.map((d) => d.key)]));
  let draft = $state.raw<{ asked: string; on: string; plan: ActionPlan | null; failure: string } | null>(null);
  $effect(() => {
    const [c, asked] = [cluster, asking];
    if (!asked) return;
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      const on = untrack(() => aimedOn);
      api
        .actionPlan(c, { ...JSON.parse(asked), draft: true })
        .then((plan) => !ctrl.signal.aborted && (draft = { asked, on, plan, failure: '' }))
        .catch((e) => !ctrl.signal.aborted && (draft = { asked, on, plan: null, failure: errorText(e, 'message.produce') }));
    }, DRAFT_AFTER);
    return () => (clearTimeout(timer), ctrl.abort());
  });
  const act = actionRun({
    get cluster() { return cluster; },
    get request() { return body; },
    form: true,
    reload: false,
    live: false,
    previewFirst: false,
    notify: false,
    get fresh() { return fresh; },
    secrets: [],
    leave: () => {},
    ondone: (result, done, replayed, entry) => {
      const r = outcomeOf(result);
      if (r) outcome = { result: r, sent: clicked, plan: done?.after as ProducedPreview, replayed, entry, at: timeOfDay(Date.now(), true) };
    },
  });
  // Back at the entry, the preview asked stays known; a change of the form takes it away by itself.
  let editing = $state(false);
  // « Continuer » only shows what the write does: the write is the button of the step that follows.
  let sending = $state(false);
  // The two buttons stand at the same place: a second click of the same gesture does not write.
  const ARM_AFTER = 600;
  let armed = $state(false);
  const step = $derived(outcome || act.sent ? 'done' : !editing && act.shown && !act.shown.blockers.length ? (sending ? 'send' : 'preview') : 'draft');
  $effect(() => {
    armed = false;
    if (step !== 'send') return;
    const timer = setTimeout(() => (armed = true), ARM_AFTER);
    return () => clearTimeout(timer);
  });
  // The cluster moved: the new preview is looked at before anything.
  $effect(() => {
    if (act.moved) sending = false;
  });
  const plan = $derived(outcome ? null : (act.shown ?? (draft && asking && draft.asked === asking ? draft.plan : null)));
  const after = $derived(outcome?.plan ?? ((act.shown?.after ?? (draft && asking && draft.on === aimedOn ? draft.plan?.after : undefined)) as ProducedPreview | undefined));
  const past = $derived(!!router.query.get('at'));
  function preview() {
    editing = sending = false;
    void act.submit();
  }

  const told = $derived(causesOf(plan?.blockers ?? [], (i) => (drafts[i]?.asText ? null : (lines?.fields?.map((f) => f.path) ?? null)), drafts.length, (n) => noteText('blocker', n, { cluster }), words));
  const refusals = $derived(drafts.map((_, i) => Object.keys(told.causes[i] ?? {}).length || (faults[i] ? 1 : 0)));
  const blocked = $derived(refusals.some(Boolean));
  const stopped = $derived(
    (act.changed ? t('mprod.top.clusterChanged') : '') || lackingWhy || (over ? t('action.error.produce_batch_bytes') : '') || act.failure || told.rest.join(' · ') || (draft && asking && draft.asked === asking ? draft.failure : ''),
  );

  const answers = $derived<ProducedResult[]>(outcome?.result.messages ?? []);
  const end = $derived<End | undefined>(
    act.unknown
      ? { kind: 'lost' }
      : outcome
        ? { kind: 'written', written: outcome.result.written, refused: outcome.result.refused, unknown: outcome.result.unknown, at: outcome.at }
        : act.sent
          ? { kind: 'sent' }
          : undefined,
  );
  const advice = $derived(
    act.unknown || outcome?.result.unknown
      ? t('mprod.advice.readFirst')
      : outcome
        ? t(outcome.result.refused ? 'mprod.advice.retry' : 'mprod.advice.done')
        : act.sent
          ? t('mprod.advice.sent')
          : lackingWhy
            ? lackingWhy
          : blocked || stopped
            ? t('mprod.advice.refused')
            : step === 'send'
              ? act.submits ? t('mprod.advice.ask') : t('mprod.advice.send', { cluster: act.name })
              : t(step === 'preview' ? 'mprod.advice.preview' : 'mprod.advice.write'),
  );
  $effect(() => onadvice?.(advice));


  // Where the way starts, told by the form: the line of the key, and the top of its card.
  let keyY = $state(0);
  let top = $state(0);
  // The partition of a key is the server's to say: until a preview, only a chosen partition is known.
  const aimed = $derived(
    outcome ? outcome.sent.map((_, i) => answers[i]?.partition ?? outcome!.plan?.messages[i]?.partition ?? null) : drafts.map((_, i) => after?.messages[i]?.partition ?? partition),
  );
  // At the preview, one box for each message: low ones past a handful.
  const shownDrafts = $derived(outcome?.sent ?? drafts);
  const boxH = $derived(shownDrafts.length > 5 ? 40 : 92);
  const boxGap = $derived(shownDrafts.length > 5 ? 4 : 12);
  let barH = $state(0);
  const from = $derived(
    aimed.flatMap((p, i) => (p === null || p < 0 ? [] : [{ partition: p, y: step !== 'draft' ? i * (boxH + boxGap) + boxH / 2 : i === current ? Math.max(0, keyY - top) : 14 + 16 * i }])),
  );
  // A partition is shown stopped or in doubt only when none of the messages that aim at it is written there.
  const partitionsIn = (state: ProducedResult['state']) => {
    const written = new Set(answers.flatMap((r, i) => (r.state === 'written' ? [aimed[i]] : [])));
    return answers.flatMap((r, i) => (r.state === state && aimed[i] !== null && !written.has(aimed[i]) ? [aimed[i]!] : []));
  };
  const stop = $derived(outcome ? partitionsIn('refused') : aimed.flatMap((p, i) => (p !== null && p >= 0 && refusals[i] ? [p] : [])));
  const unsure = $derived(outcome ? partitionsIn('unknown') : []);

  // Once written: where the consumer groups stand, and the end of the partitions of the messages left without an answer.
  let now = $state.raw<TopicLog | null>(null);
  let readAt = $state(0);
  let ends = $state.raw<Record<number, number>>({});
  // Some coordinator did not answer: nobody, or a count, cannot be told.
  const missing = $derived(!!(now?.groups_incomplete || log?.groups_incomplete));
  // Only the first partitions are asked while none is aimed at.
  const capped = $derived(partition === null && (detail?.partitions?.length ?? 0) > LOG_MOST ? LOG_MOST : 0);
  $effect(() => {
    if (!outcome) return void ((now = null), (readAt = 0), (ends = {}));
    const ids = [...new Set(outcome.result.messages.flatMap((r) => (r.state === 'written' && r.partition !== undefined ? [r.partition] : [])))];
    const ctrl = new AbortController();
    const [c, n] = [cluster, name];
    const done = outcome.result.messages.filter((r) => r.state === 'written');
    let timer: ReturnType<typeof setTimeout> | undefined;
    // The reading left to make, and whether it waits for the page to come back.
    let left: number | null = null;
    let parked = false;
    const seen = () => {
      if (document.visibilityState !== 'visible') {
        clearTimeout(timer);
        parked = left !== null;
      } else if (parked) {
        parked = false;
        void readPositions(left!);
      }
    };
    const readPositions = async (made: number) => {
      left = null;
      const r = await api.topicLogOf(c, n, ids, undefined, ctrl.signal).catch(() => null);
      if (ctrl.signal.aborted) return;
      if (r) (now = r), (readAt = Date.now());
      const all = !!r && !!untrack(() => groups)?.every((g) => readWhole(r, g.name, done));
      left = leftToRead(made, all);
      const wait = rereadIn(made, all, document.visibilityState === 'visible');
      parked = wait === null && left !== null;
      if (wait !== null) timer = setTimeout(() => readPositions(made + 1), wait);
    };
    if (ids.length) {
      document.addEventListener('visibilitychange', seen);
      void readPositions(0);
    }
    if (outcome.result.unknown)
      api
        .topicLog(cluster, name, undefined, ctrl.signal)
        .then((l) => !ctrl.signal.aborted && (ends = Object.fromEntries(l.partitions.filter((p) => p.end !== undefined).map((p) => [p.partition, p.end as number]))))
        .catch(() => {});
    return () => (ctrl.abort(), clearTimeout(timer), document.removeEventListener('visibilitychange', seen));
  });
  // « Read » only for a consumer group whose committed offset is past every message written.
  const readers = $derived(
    groups?.map((g) => {
      const done = answers.filter((r) => r.state === 'written');
      const read = now && done.length > 0 ? readWhole(now, g.name, done) : undefined;
      return { ...g, read };
    }) ?? null,
  );

  const messagesAt = (q: Record<string, string | number | undefined>) => href(`/c/${enc(cluster)}/messages`, { topic: name, ...q });
  const endOf = (p: number | undefined) => messagesAt({ partition: p, around: p === undefined || ends[p] === undefined ? undefined : Math.max(0, ends[p] - 1) });
  const written = $derived(answers.filter((r) => r.state === 'written'));
  const readWritten = $derived(written.length === 1 ? messagesAt({ partition: written[0].partition, around: written[0].offset }) : messagesAt({}));
  const firstUnknown = $derived(answers.find((r) => r.state === 'unknown'));
  const journal = $derived(href(`/c/${enc(cluster)}/journal`, { entry: outcome?.entry }));

  const boxes = $derived.by((): BoxItem[] =>
    shownDrafts.map((d, i) => {
      const key = d.key || t('mprod.box.message', { n: i + 1 });
      const p = aimed[i];
      const place = p !== null && p >= 0 ? `p${p}` : '';
      const r = outcome ? answers.find((x) => x.index === i) : undefined;
      if (!r) {
        const m = after?.messages[i];
        const sub = !m ? '' : m.conformity === 'conform' && m.value_schema ? t('mprod.box.conform', { size: bytes(m.bytes), v: m.value_schema.version }) : bytes(m.bytes);
        return { key, sub, place, state: 'ok', testid: `produce-checked-${i}` };
      }
      const row = { testid: `produce-result-row-${i}` };
      if (r.state === 'written') return { key, sub: t('mprod.box.written'), place: `${place}, offset ${num(r.offset)}`, state: r.state, ...row, href: messagesAt({ partition: r.partition, around: r.offset }), link: t('produce.result.read') };
      if (r.state === 'refused') return { key, sub: t('mprod.box.refused', { error: r.error ?? '' }), place, state: r.state, ...row };
      return { key, sub: t('mprod.box.unknown'), place, state: r.state, ...row, href: endOf(r.partition), link: r.partition === undefined ? t('produce.result.checkTopic') : t('mprod.box.readEnd') };
    }),
  );

  /** The form again, with the messages that Kafka refused: never those without an answer, which it may have written. */
  function retry() {
    if (!outcome) return;
    const again = outcome.sent.filter((_, i) => answers.find((r) => r.index === i)?.state === 'refused');
    restart(again.length ? again : [blank(0)]);
  }
  function restart(next: Typed[]) {
    drafts = next;
    current = 0;
    outcome = null;
    editing = sending = false;
    fresh++;
  }
  let pasting = $state(false);
  let text = $state('');
  let pasteSaid = $state('');
  function paste() {
    // An untouched message gives its place.
    const kept = drafts.filter((d) => d.key || d.value || d.headers);
    const got = pasted(text, MAX_MESSAGES - kept.length);
    if ('fault' in got) return void (pasteSaid = got.line ? t('mprod.paste.badLine', { n: got.line }) : t('mprod.paste.empty'));
    const first = Math.max(0, ...drafts.map((d) => d.id)) + 1;
    drafts = [...kept, ...got.values.map((value, i) => ({ ...blank(first + i), value, spread: true }))];
    current = Math.min(kept.length, drafts.length - 1);
    pasteSaid = got.more ? tn('mprod.paste.more', got.more, { n: num(got.more), max: MAX_MESSAGES }) : '';
    pasting = false;
    text = '';
  }
  function write() {
    clicked = $state.snapshot(drafts) as Typed[];
    void act.run();
  }

  const go = $derived.by((): { label: string; off: boolean; on: () => void; testid: string } => {
    const sent = act.sent;
    if (sent) return { label: t('mprod.act.request'), off: false, on: () => router.go(`/c/${enc(cluster)}/approvals?approval=${sent.approval.id}`), testid: 'produce-request' };
    if (outcome) {
      const refused = outcome.result.refused;
      return refused
        ? { label: tn('mprod.act.retry', refused), off: false, on: retry, testid: 'produce-retry' }
        : { label: t('mprod.act.again'), off: false, on: () => restart([blank(0)]), testid: 'produce-new' };
    }
    // A run without an answer, or a plan that is over: no button writes, only the two ways of the alert.
    if (act.unknown || act.finished) return { label: t('mprod.act.preview'), off: true, on: preview, testid: 'action-preview-button' };
    if (step === 'send') {
      const label = act.busy === 'run' ? t(act.submits ? 'approval.submitting' : 'action.running') : act.submits ? t('mprod.act.ask') : tn('mprod.act.write', drafts.length);
      return { label, off: !armed || past || !act.ready || !!act.changed, on: write, testid: 'action-confirm' };
    }
    if (step === 'preview') return { label: t('mprod.act.continue'), off: past || !!act.busy || !!act.changed, on: () => (sending = true), testid: 'produce-continue' };
    return { label: t('mprod.act.preview'), off: past || !body || blocked || !!act.busy || !!act.changed, on: preview, testid: 'action-preview-button' };
  });

  // The call that the button sends, and the table of the preview: both folded.
  let shownToo = $state<'' | 'api' | 'table'>('');
  let copied = $state('');
  // The call as copied is whole; as shown, its content is hidden until this text is asked for.
  let revealed = $state('');
  // Back at the entry or on to the write, the content is hidden again: showing it is asked for each time.
  $effect(() => {
    if (step !== 'preview') revealed = '';
  });

  const figures = $derived(
    topline({
      step,
      end,
      touched: touched || !!outcome,
      refusals,
      schema: value.schema && lines ? { subject: value.schema.subject, version: lines.version } : null,
      fields: lines?.fields?.length ?? null,
      checked: !!plan || !!outcome,
      stopped,
      // A registry that does not answer, at the reading of the topic or at the preview.
      mute: mute || (plan?.blockers ?? []).filter((n) => n.code === 'schema_unavailable').map((n) => noteText('blocker', n, { cluster })).join(' · '),
      aimed,
      total: detail ? partitions.length : null,
      place: (p) => partitions.find((x) => x.id === p) ?? { broker: null, rack: null },
      readers: groups?.length ?? null,
      readersMissing: missing,
      readersCapped: capped,
      empty: emptyAt,
      bytes: after?.bytes ?? shownDrafts.reduce((n, d) => n + typedBytes(d), 0),
      encoded: !!after && (!!plan || !!outcome),
      max: MAX_BYTES,
      words,
    }),
  );

  // The first field of the message shown that takes a value of a list.
  const choice = $derived.by(() => {
    if (drafts[Math.min(current, drafts.length - 1)]?.asText) return null;
    for (const n of plan?.blockers ?? []) {
      if ((n.index ?? 0) !== Math.min(current, drafts.length - 1) || n.part === 'key') continue;
      for (const f of n.fields ?? []) {
        const values = valuesOf(f.expected);
        const line = lines?.fields?.find((l) => l.path === f.path);
        if (values.length && line) return { path: f.path, values };
      }
    }
    return null;
  });
  function pick(path: string, v: string) {
    drafts = drafts.map((d, i) => {
      if (i !== Math.min(current, drafts.length - 1)) return d;
      const values = { ...d.values, [path]: v };
      return { ...d, values, value: jsonOf(lines?.fields ?? [], values) };
    });
  }
  const dropped = $derived(refusals.filter(Boolean).length);
  function drop() {
    drafts = drafts.filter((_, i) => !refusals[i]);
    current = 0;
  }
  // Only a cluster declared as production says that the message is read as a real one.
  const real = $derived(clusters.byId(cluster)?.environment === 'production' ? (groups?.length ?? 0) : 0);
  $effect(() => {
    aside = side;
    return () => (aside = undefined);
  });

  let open = $state('');
  const pieces = $derived([
    { id: 'messages', lead: t('mprod.say.produce'), icon: 'messages' as const, title: tn('mprod.say.messages', drafts.length), sub: t('mprod.say.ceiling', { max: MAX_MESSAGES, size: bytes(MAX_BYTES) }) },
    { id: 'topic', lead: t('mprod.say.into'), icon: 'cylinder' as const, title: name || t('mprod.say.aTopic'), sub: !name ? t('mprod.say.toPick') : detail?.summary.rate === undefined ? '' : `${rate(detail.summary.rate)} msg/s`, cut: 'name' as const },
    {
      id: 'partition',
      lead: t('mprod.say.on'),
      icon: 'cible' as const,
      title: partition === null ? t('mprod.say.ofKey') : t('mprod.say.partition', { p: partition }),
      sub: partitions.length ? t('mprod.say.among', { n: partitions.length }) : '',
    },
    { id: 'format', lead: t('mprod.say.as'), icon: 'schema' as const, title: t(`produce.format.${value.format}`), sub: encoded && lines ? t('mprod.say.schema', { v: lines.version }) : t('mprod.say.value') },
  ]);

  function choose(n: string) {
    open = '';
    onchoose(n);
  }
</script>

<Say
  {pieces}
  cost={['', '']}
  go={go.label}
  off={go.off || (!!mute && !outcome && !act.sent)}
  why={past ? t('mprod.act.pastDate') : outcome || act.sent ? undefined : lackingWhy || (unsaid ? t(`mprod.why.schema.${unsaid}`) : emptyAt ? t('mprod.why.empty', { n: emptyAt }) : refusals.some(Boolean) ? t('mprod.why.fix', { n: refusals.findIndex(Boolean) + 1 }) : undefined)}
  testid={go.testid}
  bind:open
  ongo={go.on}
>
  {#snippet panel(id)}
    {#if id === 'topic'}
      <Topics {cluster} {recent} chosen={name} panel onchoose={choose} />
    {:else}
      <Choices id={id as 'messages' | 'partition' | 'format'} {cluster} topic={name} registry={!!clusters.byId(cluster)?.schema_registry} {partitions} bind:drafts bind:current bind:partition bind:value bind:key />
    {/if}
  {/snippet}
</Say>

{#snippet steps()}
  {@const at = step === 'done' ? 3 : step === 'send' ? 2 : step === 'preview' ? 1 : 0}
  <ol class="steps" data-testid="produce-steps">
    {#each STEPS as s, i (s)}
      <li class:on={i === at} class:done={i < at} aria-current={i === at ? 'step' : undefined} data-testid={`produce-step-${s}`}><i>{i < at ? '✓' : i + 1}</i>{t(s === 'send' && (act.submits || act.sent) ? 'mprod.step.ask' : `mprod.step.${s}`)}</li>
    {/each}
  </ol>
{/snippet}

{#snippet why(icon: 'certificate' | 'note' | 'messages', title: string, sub: string)}
  <p><CurveIcon name={icon} size={24} /><span><b>{title}</b><small>{sub}</small></span></p>
{/snippet}

{#snippet checked()}
  <div class="checked" data-testid={outcome ? RESULT.testid : undefined} data-status={outcome?.result.status}>
    <div class="over" bind:clientHeight={barH}>
      {@render steps()}
      <span class="tools">
        {#if step === 'preview'}
          {#if act.call}<button type="button" class="btn" aria-expanded={shownToo === 'api'} onclick={() => ((shownToo = shownToo === 'api' ? '' : 'api'), (revealed = ''))} data-testid="action-api-toggle">{t('mprod.act.api')}</button>{/if}
          <button type="button" class="btn" aria-expanded={shownToo === 'table'} onclick={() => (shownToo = shownToo === 'table' ? '' : 'table')} data-testid="produce-table-toggle">{t('mprod.act.table')}</button>
          <button type="button" class="btn" onclick={() => (editing = true)} data-testid="produce-back">{t('mprod.act.back')}</button>
        {:else if step === 'send'}
          <button type="button" class="btn" disabled={act.busy === 'run'} onclick={() => (sending = false)} data-testid="produce-back">{t('mprod.act.backPreview')}</button>
        {:else if written.length}
          <a class="btn" href={readWritten}>{tn(outcome?.result.status === 'partial' ? 'mprod.act.readWritten' : 'mprod.act.readThese', written.length)}</a>
        {/if}
      </span>
    </div>
    <div class="body">
    {#if act.sent}
      <div class="said" role="status" data-testid="approval-sent">
        <p>
          <span data-testid="approval-sent-text">{t('approval.sent.text', { id: act.sent.approval.id })}</span>
          <a href={href(`/c/${enc(cluster)}/approvals`, { approval: act.sent.approval.id })} data-testid="approval-sent-link">{t('approval.sent.link')}</a>
        </p>
      </div>
    {/if}
    {#if !act.sent}<Boxes items={boxes} height={boxH} />{/if}
    {#if outcome}
      {#if outcome.replayed !== undefined}<p class="note" data-testid="produce-result-which">{outcome.replayed ? t('produce.result.replayed') : t('produce.result.first')}</p>{/if}
      {#if outcome.result.status === 'partial'}
        <div class="said warn" role="status" data-testid="produce-partial">
          <p>{tn('mprod.done.partialWhy', outcome.result.written, { n: num(outcome.result.written) })}</p>
          {#if outcome.result.unknown}<p data-testid="produce-partial-unknown">{tn('produce.result.unknownWhy', outcome.result.unknown)}</p>{/if}
        </div>
      {:else}
        <p class="note" role="status" data-testid="produce-written">{tn('produce.result.written', outcome.result.written, { topic: name })}</p>
      {/if}
    {/if}
    {#if step !== 'done'}
      {#each act.shown?.warnings ?? [] as n, i (i)}<p class="note" data-testid={`produce-warning-${n.code}`}>{noteText('warning', n, { cluster })}</p>{/each}
    {/if}
    {#if step === 'send'}
      {#if act.submits}
        <div class="said">
          <p data-testid="approval-note">{approvalSentence(act.name, act.families)}</p>
          <label>{t('approval.reason')}<input type="text" maxlength="200" autocomplete="off" bind:value={act.reason} data-testid="approval-reason" /></label>
        </div>
      {:else}
        <div class="said" data-testid="produce-before">
          {@render why('certificate', t('mprod.why.account'), t('mprod.why.accountSub'))}
          {@render why('note', t('mprod.why.journal'), t('mprod.why.journalSub'))}
          {@render why('messages', t('mprod.why.header'), t('mprod.why.headerSub'))}
        </div>
      {/if}
      <p class="note" data-testid="action-hint">{act.changed ? t('action.clusterChanged.hint') : act.hint}</p>
    {/if}
    {#if step === 'preview' && shownToo === 'api' && act.call}
      <div class="said" data-testid="action-api">
        <p class="mono" data-testid="action-api-request"><b>POST</b> {act.call.path}</p>
        <pre class="mono" data-testid="action-api-body">{revealed === act.call.text ? act.call.text : withoutContent(act.call.text, (n) => t(n === 1 ? 'mprod.call.hidden.one' : 'mprod.call.hidden.other', { n }))}</pre>
        <p>
          <button type="button" class="btn" onclick={async () => act.call && (await copyText(act.call.text)) && (copied = act.call.text)} data-testid="action-api-copy">{copied === act.call.text ? t('secret.copied') : t('secret.copy')}</button>
          <button type="button" class="btn" aria-pressed={revealed === act.call.text} onclick={() => act.call && (revealed = revealed === act.call.text ? '' : act.call.text)} data-testid="action-api-reveal">{revealed === act.call.text ? t('mprod.call.hide') : t('mprod.call.show')}</button>
        </p>
        <p><span class="note" data-testid="action-api-note">{t('action.api.note')}</span></p>
      </div>
    {:else if step === 'preview' && shownToo === 'table' && after}
      <ProducePreview {cluster} {after} blockers={act.shown?.blockers ?? []} />
    {/if}
    </div>
  </div>
{/snippet}

{#snippet alerts()}
  <!-- A lost answer stays said whatever the screen has become: Kafka may have written. -->
  {#if act.unknown}
    <div class="alert warn" role="alert" data-testid="action-unknown">
      <p><b>{t('action.unknown.title')}</b> {t('action.unknown.text')}</p>
      {#if act.unknown.audit}<p data-testid="action-unknown-audit">{t('action.unknown.audit', { id: act.unknown.audit })} <span class="mono">produce_result_unknown</span></p>{/if}
      <p class="tools">
        <button type="button" class="btn" onclick={act.reread} disabled={act.busy !== null} data-testid="action-unknown-read">{act.busy === 'run' ? t('action.running') : t('action.unknown.read')}</button>
        <button type="button" class="btn" onclick={() => ((sending = false), act.startAgain())} disabled={act.busy !== null} data-testid="action-unknown-again">{t('action.unknown.again')}</button>
      </p>
    </div>
  {:else if act.finished}
    <div class="alert warn" role="alert" data-testid="action-finished">
      <p><b>{t('action.finished.title')}</b> {t('action.finished.text')}</p>
      <p data-testid="action-finished-which">{act.finished.replayed ? t('action.finished.replayed') : t('action.finished.first')}</p>
      <p class="tools"><button type="button" class="btn" onclick={preview} disabled={act.busy !== null} data-testid="action-finished-again">{t('action.finished.again')}</button></p>
    </div>
  {/if}
  {#if act.changed}
    <p class="alert bad" role="alert" data-testid="action-cluster-changed">
      <b>{act.changed.expected && act.changed.received ? t('action.clusterChanged', { cluster: act.name, expected: act.changed.expected, received: act.changed.received }) : t('action.clusterChanged.noIds', { cluster: act.name })}</b>
      <span class="mono">cluster_changed</span>
    </p>
  {/if}
  {#if act.moved}<p class="alert warn" role="status" data-testid="action-stale" data-kind={act.moved}>{t(act.moved === 'blocked' ? 'action.stale.blocked' : 'action.stale')}</p>{/if}
  {#if act.kafka}
    <div class="alert bad" role="alert" data-testid="action-kafka-refused">
      <p><b>{t('action.refused.title')}</b> <span class="mono" data-testid="action-kafka-code">{act.kafka.code}</span></p>
      <p>{act.kafka.text}</p>
      <p data-testid="action-kafka-state">{act.kafka.written ? t('action.refused.partial', { written: String(act.kafka.written), total: String(act.kafka.total) }) : act.kafka.nothing}</p>
    </div>
  {/if}
  {#if act.failure}<p class="alert warn" role="alert" data-testid="action-error">{act.failure}</p>{/if}
{/snippet}

{#snippet side()}
  <div class="side">
    {#if outcome}
      {#if firstUnknown}<p><a href={endOf(firstUnknown.partition)}>{firstUnknown.partition === undefined ? t('produce.result.checkTopic') : t('mprod.act.readEnd', { p: firstUnknown.partition })}</a></p>{/if}
      {#if written.length}<p><a href={readWritten}>{tn(outcome.result.status === 'partial' ? 'mprod.act.readWritten' : 'mprod.act.readThese', written.length)}</a></p>{/if}
      {#if readAt}<p data-testid="produce-read-at">{t('mprod.done.readAt', { at: timeOfDay(readAt, true) })}</p>{/if}
      <p><a href={journal} data-testid="produce-journal">{t('mprod.done.journal')}</a></p>
    {/if}
    {#if choice && !outcome}
      <div class="values" data-testid="produce-values">
        <h4><CurveIcon name="schema" size={18} />{choice.path}</h4>
        <p>{t('mprod.top.oneOf')}</p>
        <p>{#each choice.values as v (v)}<button type="button" class="btn" onclick={() => pick(choice.path, v)}>{v}</button>{/each}</p>
      </div>
    {/if}
    {#if value.schema && lines}
      <p><See href={href(`/c/${enc(cluster)}/schemas`, { subject: value.schema.subject })} more={`v${lines.version}`} testid="produce-schema-link" /></p>
    {/if}
    {#if !outcome && !act.sent}<p><a class="act" href={messagesAt({})} data-testid="produce-from-read">{t('mprod.copy.from')}</a></p>{/if}
    {#if lacking && !outcome}<p><button type="button" class="btn" onclick={() => (open = 'format')} data-testid="produce-choose-schema">{t('mprod.need.choose')}</button></p>{/if}
    {#if missing}<p data-testid="produce-groups-silent">{t('mprod.way.silent')}</p>{/if}
    {#if capped}<p data-testid="produce-groups-capped">{tn('mprod.way.firstOnly', capped, { n: num(capped) })}</p>{/if}
    {#if real}<p data-testid="produce-real">{tn(missing || capped ? 'mprod.way.realAtLeast' : 'mprod.way.real', real)}</p>{/if}
  </div>
{/snippet}

{#if name}
  <Indicators items={figures.items} verdict={figures.verdict} testid="produce-top" />
{/if}

<Card testid="messages-produce" plein>
  <div class="whole">
  {#if !name}
    <div class="pick" data-testid="messages-pick"><Topics {cluster} {recent} onchoose={choose} /></div>
  {:else}
    {#if act.unknown || act.finished || act.changed || act.moved || act.kafka || act.failure}<div class="alerts">{@render alerts()}</div>{/if}
    <div class="paper">
      <div class="typed">
        {#if step !== 'draft'}
          {@render checked()}
        {:else if pasting}
          <div class="paste">
            <label>{t('mprod.paste.label', { max: MAX_MESSAGES })}<textarea bind:value={text} spellcheck="false" data-testid="produce-paste-text"></textarea></label>
            {#if pasteSaid}<p class="note" role="alert" data-testid="produce-paste-said">{pasteSaid}</p>{/if}
            <p class="tools">
              <button type="button" class="btn" disabled={!text.trim()} onclick={paste} data-testid="produce-paste-add">{t('mprod.paste.add')}</button>
              <button type="button" class="btn" onclick={() => ((pasting = false), (pasteSaid = ''))} data-testid="produce-paste-cancel">{t('mprod.paste.cancel')}</button>
            </p>
          </div>
        {:else}
        <Form bind:drafts bind:current busy={act.busy === 'run' || !!mute} fields={lines?.fields ?? null} {value} {key} bar={steps} causes={told.causes} checked={!!plan} {dropped} ondrop={drop} onanchor={(y, at) => ((keyY = y), (top = at))} onpaste={() => ((pasting = true), (pasteSaid = ''))} />
        {#if pasteSaid}<p class="note" role="status" data-testid="produce-paste-said">{pasteSaid}</p>{/if}
        {#if mute}<p class="note" role="status" data-testid="produce-registry-mute">{t('mprod.registry.mute', { why: mute })} <button type="button" class="btn" onclick={() => retried++} data-testid="produce-registry-retry">{t('mprod.registry.retry')}</button></p>{/if}
        {#if copyFailed}<p class="note" role="alert" data-testid="produce-copy-failed">{copyFailed}</p>{/if}
        {/if}
      </div>
      <div class="to" style:--top={`${step !== 'draft' ? barH + 8 : top}px`}>
        {#if detail}
          <Way {partitions} {from} {stop} {unsure} groups={readers} {missing} {capped} phase={outcome ? 'written' : step === 'draft' ? 'draft' : 'ready'} would={blocked && !outcome} />
        {:else}
          <p class="muted loading"><CurveIcon name="cylinder" size={18} />{t('mprod.way.notTold')}</p>
        {/if}
      </div>
    </div>
  {/if}
  </div>
</Card>

<style>
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .side p {
    margin: 0;
  }
  .pick {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: var(--s3);
  }
  /* The card holds a block: the paper takes its height, and nothing goes under it. */
  .whole {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .paper {
    container-type: inline-size;
    display: grid;
    grid-template-columns: minmax(0, 41fr) minmax(0, 59fr);
    grid-template-rows: minmax(0, 1fr);
    flex: 1;
    min-height: 0;
    padding: var(--s2) var(--s3) var(--s3);
  }
  .typed {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .typed > :global(:first-child) {
    flex: 1;
    min-height: 0;
  }
  .paste,
  .paste label {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .paste label,
  .paste textarea {
    flex: 1;
    min-height: 120px;
  }
  .paste p {
    margin: 0;
  }
  .to {
    box-sizing: border-box;
    min-width: 0;
    min-height: 0;
    display: grid;
    grid-template-rows: var(--top) minmax(0, 1fr);
    /* Its empty first row lies over the buttons of the bar. */
    pointer-events: none;
  }
  .to > :global(*) {
    grid-row: 2;
    pointer-events: auto;
  }
  /* The steps and the gestures run over the whole paper: the way starts under them, level with the card of the message. */
  @container (min-width: 800px) {
    .typed :global(.form > .bar),
    .over {
      width: calc(100cqw - 2 * var(--s3));
    }
  }
  .checked {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    height: 100%;
    min-height: 0;
  }
  .body {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--s2);
    min-height: 0;
    overflow: auto;
  }
  .over {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
  }
  .tools {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .note {
    margin: 0;
    color: var(--muted);
  }
  .said,
  .alert {
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
  }
  .said p {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin: var(--s1) 0;
  }
  .said small {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
  }
  .said label {
    display: grid;
    gap: var(--s1);
  }
  .said pre {
    max-height: 240px;
    overflow: auto;
  }
  .warn {
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 8%, var(--surface));
  }
  .bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 8%, var(--surface));
  }
  .alerts {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s2) var(--s3) 0;
  }
  .alerts p {
    margin: var(--s1) 0;
  }
  .values p {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .values h4 {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
  }
  .loading {
    display: flex;
    justify-content: center;
    gap: var(--s2);
    margin: var(--s4) 0;
  }
  .steps {
    display: flex;
    align-items: center;
    gap: var(--s3);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .steps li {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    height: 30px;
    padding: 0 var(--s3) 0 var(--s1);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    color: var(--muted);
    white-space: nowrap;
  }
  .steps li.on {
    border: 2px solid var(--accent);
    color: var(--accent);
    font-weight: 600;
  }
  .steps i {
    width: 20px;
    height: 20px;
    border-radius: 50%;
    background: var(--layer);
    font-style: normal;
    font-size: var(--t1);
    line-height: 20px;
    text-align: center;
  }
  .steps li.done i {
    background: color-mix(in srgb, var(--ok) 18%, var(--surface));
  }
  .steps li.on i {
    background: var(--accent);
    color: var(--accent-ink, #fff);
  }
  @media (max-width: 800px) {
    .whole {
      height: auto;
    }
    .paper {
      display: block;
      overflow: visible;
    }
    .to {
      grid-template-rows: var(--s3) minmax(0, 1fr);
      height: 420px;
    }
  }
</style>
