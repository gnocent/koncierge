#!/usr/bin/env bash
# Builds koncierge, starts it with a temporary configuration (local
# authentication, simulated clusters only: no Kafka needed) for the Playwright
# tests, then waits. Everything stops with this script. The bootstrap password
# of the `admin` account comes from KONCIERGE_BOOTSTRAP_PASSWORD (set by
# playwright.config.ts) and also opens the reader `lecteur`, and `alice`, who has no
# global role: operator of `banc`, reader of `demo` and `atelier`, and nothing on the
# others (roles.spec.ts). The cluster `demo`
# starts 15 minutes in the past and replays its scenario in 30 s: the machine
# kafka-b is lost, then returns. The assistant's panel talks to the scripted
# endpoint of fake-llm.mjs, which also writes the comments on the alerts, and an
# alert is confirmed (diagnosed, commented) at the first reading that sees it.
# `atelier` is the only one open to actions, and to changes of its security
# (actions.security: security-actions.spec.ts), so
# that what the tests write there reaches no other spec; it is also the only one
# that declares a Schema Registry, the simulated one (schemas.spec.ts), and Kafka
# Connect, the simulated one too (connect.spec.ts): its task that failed is a problem
# of `atelier` for good, and an alert of it. `wide` has a group
# that reads 2,000 topics, open to actions for their previews only: nothing is
# run there. `dense` has 96 brokers, where the map turns dense (map-dense.spec.ts):
# like `demo` it starts in the past and replays its scenario in 30 s. Two teams own part of the small clusters (teams-catalog.spec.ts): sales
# (orders, clickstream) and payments, by their topics, groups and principals; the
# others own nothing. `agents` is the only cluster that reads the (simulated) agents of
# metrics of its brokers and of its machines (internals.spec.ts): the agent of broker 3 and
# the node_exporter of kafka-c are silent, broker 2 exports no CPU, the threads of broker 4
# are saturated and a file system of kafka-b is nearly full; it replays 15 minutes in 30 s
# so that its curves have a past. `offsets` is the only one that plays the stream of __consumer_offsets (offsets.spec.ts):
# the rebalances and the commits of its groups are exact; it is the scenario of `demo`, replayed
# the same way, where the stopped group `analytics` starts again. KONCIERGE_E2E_DATA
# opens a kept history instead of an empty one; `large` runs the preset
# KONCIERGE_E2E_SIM, or reads the real cluster of KONCIERGE_E2E_BOOTSTRAP. `saturation` is `agents` without
# the replay, whose disks have three days of history (web/e2e/seed): they fill, the projection says in how
# many days (saturation.spec.ts). `thresholds` is `agents` without the replay, with two
# thresholds of the operators (alerts.rules, rules.spec.ts): the CPU of the broker whose threads are
# saturated (broker 4), and the nearly full file system of kafka-b. Six more never come to hold (a duration of a
# day), so that they are only drawn on the curves: on one broker, on groups and on topics by their match.
# It is open to actions for the previews of its ceilings only (placement-cap.spec.ts): the CPU of broker 4 is
# over 40 %, so a ceiling there leaves it out of the destinations; nothing is run there.
# `mute` is `small` whose broker 7 says nothing to the collection from the fifth second on (broker-mute.spec.ts): the
# collection sets it aside and shows it stale. It is open to actions for their previews only: nothing is run there.
# `timeline` is `small` with a topic of 1,200 partitions (wide.events), which has a day of readings
# of its ends written by web/e2e/seed: its axis of time opens on a day of 1,200 partitions (timeline.spec.ts).
# `partial` is `small` whose reading, complete for ten seconds, lacks four topics (16 partitions) for good while another broker still
# holds them (reading-incomplete.spec.ts): the problem reading_incomplete; it is open to actions for their previews only.
# `noposition` is `small` with a topic written to (commandes.validees.v3) that a group reads without ever committing a position, replayed
# so that the grace of five minutes passes in seconds (group-no-position.spec.ts): the problem group_no_position.
# `meta` is the preset meta (small and three topics of a payments domain) whose journal web/e2e/seed writes in advance, as a
# collection that reads the log of metadata would have: eighteen minutes of events, some of them exact (ts_lo = ts_hi), a flap
# of the ISR of 4.1 s, a gap of the log of 2 min 32 and the events bounded around it. No reader runs: nothing is read from a
# controller. It is open to no action.
# The masking (masking.spec.ts) hides fields of the topics `masked.*` only, whichever the cluster: the specs
# that read other topics see nothing changed. `dpo` is the one account exempted, an operator like `admin`.
# `approvals` is `small` open to actions and to its security, that submits the destructive and the security actions to the
# agreement of a second operator (actions.approval, approvals.spec.ts): `auteur` and `approbateur` are its two operators
# (and nothing elsewhere), `lecteur` reads it, `admin` operates it too. A topic deleted there is not: a request is made.
# `streams` is the preset streams (streams.spec.ts): three Kafka Streams applications deduced from its groups and its internal topics
# (orders-enricher, certain, of two sub-topologies and three stores; fraud-scoring-stream; legacy-billing-sync, probable, whose group is
# empty) and a second group, orders-enricher-canary, that reads the repartition of the first. It replays 15 minutes in 30 s so that a
# date in the past has its readings.
# `topics30` is the preset topics30 (topics-c2.spec.ts): one topic for each verdict of the effective retention, one of 96 partitions, an empty one,
# the technical topics (Streams, Connect, MirrorMaker 2, others) and long names; replayed over 15 minutes in 30 s, open to actions (no approval).
# `drift` is the preset drift (checks.spec.ts): `small` whose brokers differ, broker 7 keeps its logs 3 days, broker 2 runs 16 I/O threads and broker 11
# announces a listener more (EXTERNAL): the checks broker_config_differs and listeners_differ find them. It is open to no action.
# `manual` is the preset manual (manual-assign.spec.ts): consumers that assign their partitions themselves (ledger-sink active,
# nightly-export stopped, fraud-feed with a partition that no longer commits, legacy-loader never judged), replayed over 15 minutes
# in 30 s so that the stopped one is past its threshold; it reads the stream of __consumer_offsets and is open to actions for their
# previews only (nothing is run there). `manualnoflux` is the same without the stream: the groups are judged on the captures.
# `storm` is the preset storm (rebalance.spec.ts): stock-reservations, whose member leaves and comes back every 2 minutes (48 s per
# rebalance), and fraud-scorer-v2, of the consumer protocol (KIP-848), whose epoch climbs; billing and the others are calm. It replays
# 15 minutes in 30 s so that the hour holds their rebalances, and reads the stream of __consumer_offsets.
# `rewind` is the preset rewind (rewind.spec.ts), over the stream of __consumer_offsets, with short captures (3 s of offsets, 5 s of
# topology) so that its journal fills in a minute: 20 s after the start the positions of commandes-notifications are put back by
# 200,000 messages on its 6 partitions from outside Koncierge, 25 s after audit-archivage commits a million messages past its end;
# `relance`, without members, is the group the spec resets through Koncierge (open to actions: the audit entry the journal links to).
# `verdicts` is the preset verdicts (verdict.spec.ts): eight groups, one for each verdict of a group, over the stream of
# __consumer_offsets; it replays 15 minutes in 30 s, which is what the stuck one needs (its verdict comes after the window of 5 minutes of
# the advances). It is open to no action.
# `relais` is `small` open to actions, that submits the messages (the replays onto it among them) to the agreement of a second
# operator, with no Schema Registry: the target of the replays between clusters (replay-cross.spec.ts). `croise` is an operator
# of `atelier` and of `relais` (and nothing elsewhere), `solo` of `atelier` alone, `admin` of both and the one who decides.
# `gestes` and `gestes-accord` are the preset gestes (gestes-groupe-v29.spec.ts): billing-sink, three members on three machines, that no
# longer commits the 19th partition of orders; the first is open to actions, the second submits the offsets to the agreement of a second
# operator (`auteur`, `approbateur`).
# `lent` is `small` whose reads are slow (sim_fetch_delay: 150 ms for each fetch of 500 records): a reading of every partition with a filter that finds little
# lasts seconds, so that its progress by partition and « Arrêter et garder » are seen end to end (messages-progress-v29.spec.ts).
# `closed` is a real Kafka cluster at the closed address 127.0.0.1:1: it is never read, and says why by the problem of its collection;
# it declares no environment (environment.spec.ts reads it so). `flotte`, `perdu` and `nom-long` are the clusters of the home screen of the fleet (below); `alice` has a role on none of them.
# `cleanup` is the preset cleanup (menage.spec.ts), replayed over 40 days: the topics and the groups that no longer serve, one case for each reason of the screen; `tidy` has nothing to clean after 10 days.
# `banc`, `atelier` and `demo` declare an environment (production, preproduction, development); the others declare none (environment.spec.ts).
# The settings screen (settings.spec.ts): `supa` and `supb` are the two super administrators (auth.super_admins), readers like `lecteur` and
# nothing else, so that no other account sees the entry of the settings; server.secrets_dir is an empty folder of the temporary directory;
# the assistant writes an inline key (api_key, which the scripted model ignores), so that the file keeps that section out of the database
# and the screen shows it read only. At the first start the other sections are imported as version 1: what the spec saves there is
# undone by it (a rollback to the version it found). The teams, the masking and the thresholds of the alerts are put in force when saved, so
# the spec saves only changes that no other spec reads, and the rollback that undoes them is put in force at once as well.
set -euo pipefail
# The ports, deduced from one base (KONCIERGE_E2E_PORT_BASE, 18094 by default) so that several worktrees run the suite at the same
# time; e2e/ports.ts holds the same offsets. The port of the scripted model is said once: the configuration below and fake-llm.mjs
# (FAKE_LLM_PORT) both read it. Far from the ports of the other projects' scripts, which a shared port let answer in place of the
# fake model.
port_base=${KONCIERGE_E2E_PORT_BASE:-18094}
case $port_base in '' | *[!0-9]*) echo "serve.sh: KONCIERGE_E2E_PORT_BASE must be an integer, got \"$port_base\"" >&2; exit 1 ;; esac
[ "$port_base" -ge 1024 ] && [ "$port_base" -le 65433 ] || { echo "serve.sh: KONCIERGE_E2E_PORT_BASE must be between 1024 and 65433" >&2; exit 1; }
server_port=$port_base
llm_port=$((port_base + 102))
# The diagnosis of the alerts is worded in the language of the server (assistant.language): English, which the specs read, except for the
# catalogue of the screens, which is looked at as a French reader sees it.
assistant_language=en
[ -n "${KONCIERGE_CATALOGUE:-}" ] && assistant_language=fr
cd "$(dirname "$0")/../.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
: "${KONCIERGE_BOOTSTRAP_PASSWORD:?KONCIERGE_BOOTSTRAP_PASSWORD must be set}"
work=$(mktemp -d "${TMPDIR:-/tmp}/koncierge-e2e.XXXXXX")
# The temporary configuration and history go with the script, the servers too.
# The trap is lifted first: bash 5.3 crashes (SIGSEGV) when the kill 0 signals it back into its own trap.
trap 'trap - EXIT INT TERM; rm -rf "$work"; kill 0' EXIT INT TERM
# The binary is built into the temporary directory, not bin/: two runs of one worktree would write the same file.
bin="$work/koncierge"
make build BIN="$bin"
# The key of the masking method hash (masking-hash.spec.ts): a file of 32 bytes at least, in the temporary directory.
printf '0123456789abcdef0123456789abcdef\n' > "$work/hash.key"
# The folder of the secrets of the settings (server.secrets_dir): empty, a file of the settings that is new must be under it.
mkdir -p "$work/secrets"
source="sim: ${KONCIERGE_E2E_SIM:-large}"
[ -z "${KONCIERGE_E2E_BOOTSTRAP:-}" ] || source="bootstrap: [$KONCIERGE_E2E_BOOTSTRAP]"
cat > "$work/koncierge.yaml" <<EOF
server:
  listen: 127.0.0.1:$server_port
  data_dir: ${KONCIERGE_E2E_DATA:-$work/data}
  secrets_dir: $work/secrets
auth:
  mode: local
  super_admins: [supa, supb]
alerts:
  min_duration: 1ns
  shipped:
    - {name: produce_failures, for: 5s}
    - {name: fetch_failures, for: 5s}
    - {name: file_descriptors, for: 5s}
  rules:
    - {name: cpu-hot, metric: broker.process_cpu, op: ">", value: 0.4, severity: severe, clusters: [thresholds]}
    - {name: fs-90, metric: host.fs_used_ratio, op: ">", value: 0.9, clusters: [thresholds]}
    - {name: threads-b4, metric: broker.request_handler_idle, op: "<", value: 0.05, for: 24h, severity: severe, brokers: [4], clusters: [thresholds]}
    - {name: queue-b1, metric: broker.request_queue_size, op: ">", value: 40, for: 24h, brokers: [1], clusters: [thresholds]}
    - {name: late-click, metric: group.lag_seconds, op: ">", value: 600, for: 24h, severity: severe, match: "^click", clusters: [thresholds]}
    - {name: backlog-bill, metric: group.lag_messages, op: ">", value: 100000, for: 24h, match: "^bill", clusters: [thresholds]}
    - {name: rate-orders, metric: topic.produced, op: ">", value: 5000, for: 90m, match: "^orders$", clusters: [thresholds]}
    - {name: size-orders, metric: topic.bytes, op: ">", value: 2000000000, for: 24h, severity: info, match: "^orders$", clusters: [thresholds]}
    - {name: chute-production, metric: topic.produced, vs: 1d, op: "<", value: -50, floor: 10, for: 1m, severity: severe, match: '^prod\.', clusters: [kafka4-replay]}
    - {name: pic-trafic, metric: topic.produced, vs: 1h, op: ">", value: 100, for: 5m, match: '^web\.', clusters: [kafka4-replay]}
    # The rules of the section Rules (rules-section.spec.ts), on kafka4-replay too: one that never rings (on the delay of the groups: a line far
    # above the rates of the topics would flatten the curves that rules.spec.ts reads), one that rings every time the noise of
    # web.pages passes 118 msg/s near its daily peak of 120 (dozens of times over 72 h, never the 100 of "very sensitive": that mention is
    # tried on a simulated answer), one with a duration of 3 min, and one on a metric that keeps no series (not replayable).
    - {name: retard-inatteignable, metric: group.lag_seconds, op: ">", value: 1000000000, for: 5m, clusters: [kafka4-replay]}
    - {name: web-bruyant, metric: topic.produced, op: ">", value: 118, severity: info, match: '^web\.pages$', clusters: [kafka4-replay]}
    - {name: creux-web, metric: topic.produced, op: "<", value: 41, for: 3m, severity: info, match: '^web\.pages$', clusters: [kafka4-replay]}
    - {name: reseau-entrant-des-machines-kafka-par-rapport-aux-heures-ouvrees-du-site-principal, metric: host.net_receive_bytes, op: ">", value: 1000000000, for: 15m, severity: info, clusters: [kafka4-replay]}
  # One rule of events, on offsets only (events.spec.ts): the machine kafka-b it loses in its replay is a batch of broker_left,
  # told 60 s after the first. No channel is set (alerts.spec.ts waits for the banner that says so): the line carries the rule only.
  events:
    - {name: machine-perdue, types: [broker_left], severity: warn, clusters: [offsets]}
    # kafka4-replay: the preset deletes prod.referentiel at 44 h of its replay and makes it again half an hour later.
    - {name: topics-prod-recrees, types: [topic_deleted, topic_created], match: '^prod\.', severity: severe, clusters: [kafka4-replay]}
masking:
  hash_key_file: $work/hash.key
  rules:
    - {name: pci-card, topics: ['masked.*'], fields: [value.card.pan], method: last-4, category: PCI}
    - {name: pii-email, topics: ['masked.*'], fields: [value.customer.email], method: email, category: PII}
    - {name: pii-key, topics: ['masked.*'], fields: [key], method: last-4, category: PII}
    - {name: pii-user, topics: ['masked.*'], fields: [headers.x-user-id], method: last-4, category: PII}
    - {name: pii-billing, topics: ['masked.*'], fields: [value.payment.instrument.card.holder.billing_address.line1], method: first-1, category: PII}
    - {name: pci-watch, topics: ['masked.*'], fields: [value.merchant.id], method: none, category: PCI}
    - {name: pii-email-hash, topics: ['hashed.*'], fields: [value.customer.email], method: hash, category: PII}
    # The only rule on an internal topic (messages-decoded.spec.ts): it hides the key of __consumer_offsets, so that "value_as=kafka" is refused to every account but "dpo".
    - {name: internal-offsets-key, topics: ['__consumer_offsets'], fields: [key], method: last-4, category: PII}
  exempt:
    users: [dpo]
assistant:
  mcp: true
  url: http://127.0.0.1:$llm_port/v1
  model: fake
  label: Modèle A
  api_key: e2e-inline-key
  alert_comments: 200
  language: $assistant_language
  models:
    - name: fake-b
      label: Modèle B
teams:
  - name: sales
    topics: ['^(orders|clickstream)$']
    groups: ['^(billing|analytics|clickstream)']
    principals: ['^User:(orders|clickstream)-']
  - name: payments
    topics: ['^payments$']
    groups: ['^payments-']
    principals: ['^User:payments-']
clusters:
  - id: banc
    name: Banc
    environment: production
    sim: small
  - id: demo
    name: Demo
    environment: development
    sim: demo
    sim_replay: 15m
    sim_speed: 30
  - id: large
    name: Large
    $source
  # A simulated registry with two contexts besides the default one (schemas-v34.spec.ts: the context of the schema of a reading).
  - id: contextes
    name: Contextes
    sim: small
    schema_registry: {sim: true, sim_contexts: true}
  - id: atelier
    name: Atelier
    environment: preproduction
    sim: small
    actions: {enabled: true, security: true, produce: true}
    # The ACLs are read at this pace for the journal (security-actions.spec.ts waits for the next reading).
    collect: {config_interval: 2s}
    schema_registry: {sim: true}
    # secret_settings: two names that say nothing, one a setting of the plugin of a source (topic.prefix) and one that no plugin defines
    # (connect-write.spec.ts: they are hidden on the screen and in the equivalent call, a neutral setting beside them is not).
    connect: [{name: main, sim: true, secret_settings: [topic.prefix, dialect.salt]}]
  - id: wide
    name: Wide
    sim: wide
    actions: {enabled: true}
  - id: drift
    name: Drift
    sim: drift
  - id: dense
    name: Dense
    sim: dense
    sim_replay: 15m
    sim_speed: 30
  - id: agents
    name: Agents
    sim: agents
    sim_replay: 15m
    sim_speed: 30
    metrics: {sim: true, source: jolokia}
    hosts: {sim: true}
  - id: offsets
    name: Offsets
    sim: demo
    sim_replay: 15m
    sim_speed: 30
    collect: {consumer_offsets: true}
  - id: saturation
    name: Saturation
    environment: qualification
    sim: agents
    metrics: {sim: true, source: jolokia}
    hosts: {sim: true}
  - id: timeline
    name: Timeline
    sim: timeline
  - id: thresholds
    name: Thresholds
    sim: thresholds
    metrics: {sim: true, source: jolokia}
    hosts: {sim: true}
    actions: {enabled: true}
  - id: mute
    name: Mute
    sim: mute
    actions: {enabled: true}
  # The v18: swapped is small whose cluster id changes at the tenth second (cluster-changed.spec.ts): the problem
  # cluster_changed, and the previews of actions refused with 409 (open to actions for that only: nothing is run there).
  - id: swapped
    name: Swapped
    sim: swapped
    actions: {enabled: true}
  # The v19: partial is small read in full for ten seconds, then without four topics and half of clickstream for good, with a
  # second opinion that still holds them (reading-incomplete.spec.ts): the problem reading_incomplete, and the placement previews
  # refused with 409 (open to actions for that only: nothing is run there).
  - id: partial
    name: Partial
    sim: partial
    actions: {enabled: true}
  # The v19: noposition is small with a topic written to that a group reads without ever committing a position, replayed like
  # the neighbours (group-no-position.spec.ts): the grace of five minutes passes in ten seconds, then the problem group_no_position.
  - id: noposition
    name: NoPosition
    sim: noposition
    sim_replay: 15m
    sim_speed: 30
  - id: meta
    name: Meta
    sim: meta
  # The v17: groups by type, share groups, ELR, features, certificates, rules.
  - id: kafka4
    name: Kafka4
    sim: kafka4
  # The same, open to actions for their buttons only (share-group.spec.ts): nothing is run there.
  - id: kafka4act
    name: Kafka4Act
    sim: kafka4
    actions: {enabled: true}
  # A group of the consumer protocol in the middle of a move of its assignment, and one at rest (members-target.spec.ts): the scene does not
  # depend on the date. It is one cluster more in the fleet. It is replayed so that the member behind has been so for more than the minute
  # after which it is told (group_member_lagging), without any test waiting for a real minute.
  - id: convergence
    name: Convergence
    sim: convergence
    sim_replay: 15m
    sim_speed: 30
  # A real cluster that can never be read, at a closed address: it never has a first reading (no-reading.spec.ts).
  - id: closed
    name: Closed
    bootstrap: [127.0.0.1:1]
  # The same preset with a past (rules.spec.ts): the relative rules need a day of history, which the shared kafka4 must not carry.
  - id: kafka4-replay
    name: Kafka4Replay
    sim: kafka4
    sim_replay: 72h
    sim_speed: 6000
  # Dedicated KRaft controllers that do not answer: one of three (warn), two of three (severe).
  - id: controllers-down
    name: ControllersDown
    sim: controllers-down
  - id: controllers-down2
    name: ControllersDown2
    sim: controllers-down2
  # One broker isolated (4) and one lost (9): the map shows both.
  - id: fenced
    name: Fenced
    sim: fenced
    sim_replay: 15m
    sim_speed: 30
  # The approvals: two operators of their own, see above.
  - id: approvals
    name: Approvals
    sim: small
    actions: {enabled: true, security: true, approval: [destructive, security]}
  # The gestures on a group (gestes-groupe-v29.spec.ts): the preset gestes, replayed so that the 19th partition of
  # billing-sink has stood still for minutes; open to actions. gestes-accord is the same, whose gestures on offsets wait for
  # a second operator (actions.approval: [offsets]): auteur and approbateur are its two operators.
  - id: gestes
    name: Gestes
    sim: gestes
    sim_replay: 15m
    sim_speed: 30
    collect: {consumer_offsets: true}
    actions: {enabled: true}
  - id: gestes-accord
    name: GestesAccord
    sim: gestes
    sim_replay: 15m
    sim_speed: 30
    collect: {consumer_offsets: true}
    actions: {enabled: true, approval: [offsets]}
  - id: streams
    name: Streams
    sim: streams
    sim_replay: 15m
    sim_speed: 30
  - id: manual
    name: Manual
    sim: manual
    sim_replay: 15m
    sim_speed: 30
    collect: {consumer_offsets: true}
    actions: {enabled: true}
  - id: manualnoflux
    name: ManualNoFlux
    sim: manual
    sim_replay: 15m
    sim_speed: 30
  - id: storm
    name: Storm
    sim: storm
    sim_replay: 15m
    sim_speed: 30
    collect: {consumer_offsets: true}
  - id: rewind
    name: Rewind
    sim: rewind
    collect: {consumer_offsets: true, offsets_interval: 3s, topology_interval: 5s}
    actions: {enabled: true}
  - id: verdicts
    name: Verdicts
    sim: verdicts
    sim_replay: 15m
    sim_speed: 30
    collect: {consumer_offsets: true}
  # The target of the replays between clusters: see above.
  - id: relais
    name: Relais
    sim: small
    actions: {enabled: true, produce: true, approval: [messages]}
  # The v29 (lot I1): refuse is small read by an account that may not describe the groups (Describe on Group is missing): the health of Koncierge
  # shows its metadata as refused, the right named, and not as a defect of the collection (koncierge-health.spec.ts). At the end of the list, with
  # no environment, so as not to move the clusters of the others. Open to actions for the rights of Koncierge only (koncierge-rights.spec.ts): a
  # gesture that the configuration closes is shut on purpose, and the page tells the gestures that lack a right only where they are open;
  # nothing is run there.
  - id: refuse
    name: Refuse
    sim: refuse
    actions: {enabled: true}
  # The home screen of the fleet (v29, lot A1, fleet.spec.ts and overview-a1.spec.ts). flotte is the preset fleet (a reassignment that
  # does not end, a limit of rate on three brokers, leaders away from their preferred replica, a group that catches up for hours), replayed
  # so that the ten minutes of the leaders pass; its Schema Registry is at an address of the scripted model, which answers 401. It is open to actions
  # for their previews only (the election of the leaders is offered by the problem): nothing is run there.
  - id: flotte
    name: Flotte
    environment: production
    sim: fleet
    sim_replay: 15m
    sim_speed: 30
    schema_registry: {urls: ['http://127.0.0.1:$llm_port/registry']}
    actions: {enabled: true}
  # A real cluster at a closed address whose history holds three captures of an earlier run (web/e2e/seed): unreachable, not never joined.
  - id: perdu
    name: Perdu
    environment: production
    bootstrap: [127.0.0.1:1]
  # A name of 110 characters, to see that nothing overflows; it declares no environment.
  - id: nom-long
    name: Un cluster dont le nom est beaucoup trop long pour tenir sur une ligne de l accueil, cent dix caracteres pile.
    sim: small
  # An identifier too long for its line at 1280 px (nav-v28.spec.ts: a cut identifier says itself whole in a bubble); nom-long is named by fleet.spec.ts.
  - id: identifiant-de-recette-pour-la-flotte-europe
    name: Identifiant long
    sim: small
  # Slow to answer a read: each fetch of 500 records takes 150 ms, so that a reading of every partition lasts seconds and its progress
  # and its stop are seen for real (messages-progress-v29.spec.ts).
  - id: lent
    name: Lent
    sim: small
    sim_fetch_delay: 150ms
  # The v30 (lot E1, connect-history-v30.spec.ts): a simulated Connect whose connectors have fifteen days of history (web/e2e/seed, -connect). At the end of
  # the list, with no environment, so as not to move the clusters of the others.
  - id: histoire
    name: Histoire
    sim: small
    actions: {enabled: true}
    connect: [{name: main, sim: true}]
  # The v30, lot B1: the groups that the screens of the lag show (a slope each, a healthy one, a burst, a sink of Connect, Streams, a name too
  # long, a group close to its retention, states of Kafka that are not Stable), read for 15 minutes in 30 s so that their speeds are measured
  # (retard-v30.spec.ts); the Connect is the simulated one, whose sink warehouse-sink has the group connect-warehouse-sink.
  - id: retard
    name: Retard
    sim: retard
    sim_replay: 15m
    sim_speed: 30
    connect: [{name: main, sim: true}]
  # The v30 (lot C2, topics-c2.spec.ts): the preset topics30, replayed so that the series of the starts and of the ends have their
  # fifteen minutes (the verdicts of the retention need them). Open to actions, no approval; its family connect gathers the
  # technical topics of Connect and MirrorMaker 2 only. At the end of the list, with no environment.
  - id: topics30
    name: Topics30
    sim: topics30
    sim_replay: 15m
    sim_speed: 30
    actions: {enabled: true}
    families: {rules: [{match: '^(connect|mm2)', name: connect}]}
  # The v30 (schemas-history-v30.spec.ts): small with a simulated registry that keeps its history in _schemas, dated over twenty
  # months; open to actions for the gestures that the spec makes (a version registered, a level set) and have an author.
  - id: schemas30
    name: Schemas30
    sim: small
    schema_registry: {sim: true, sim_history: true}
    actions: {enabled: true}
  # v59 (schemas-059.spec.ts): the topics of the video and twenty subjects named after them, four changed in the last week.
  - id: schemas59
    name: Schemas59
    sim: video-prod-par1
    schema_registry: {sim: true, sim_history: true, sim_subjects: 20}
  # The v31 (lot C3a, repartition-c3.spec.ts and purge-c3.spec.ts): the preset split31 (a topic for each verdict on the number of
  # partitions, a heavy partition, a concentrated topic, a refused group), with a day of the ends of its partitions written in its
  # history before the server starts (web/e2e/seed). Open to actions, no approval. At the end of the list, with no environment.
  - id: split31
    name: Split31
    sim: split31
    actions: {enabled: true}
    # The lag of the group of the profiles must be seen growing (a window of readings) for their verdict to come.
    collect: {offsets_interval: 1s}
  # The v31 (lot E3a, connect-pilot-v31.spec.ts): the simulated Connect, piloted from Koncierge (stop, offsets, bulk, causes). pilote does not
  # say who drives its connectors (the discreet line of every preview); pilote-depot says a repository does (the warning). Open to actions,
  # no approval; at the end of the list, with no environment.
  - id: pilote
    name: Pilote
    sim: small
    actions: {enabled: true}
    connect: [{name: main, sim: true}]
  - id: pilote-depot
    name: PiloteDepot
    sim: small
    actions: {enabled: true}
    connect: [{name: main, sim: true, managed: repository}]
  # The v31 (lot F2, operations-v31.spec.ts): the preset rolling, twelve brokers whose six machines restart one after the other from
  # thirty seconds after the start (45 s stopped, then the catch-up, a machine every 150 s); the automatic rebalance is off and the
  # topic ledger has a minimum equal to its factor. Open to actions for the election of the preferred leaders (no approval).
  - id: maintenance
    name: Maintenance
    sim: rolling
    actions: {enabled: true}
  # The v31 (lot B3, topologie-v31.spec.ts): the preset topologie, replayed 2 hours in 30 s (v33, so that the problem of the members
  # that share the partitions badly, which asks for 30 minutes without a break, is open) so that the speeds, the rates and the
  # commits of the stream exist: five subnets, an address of 37 members, a broker that leads 9 partitions of __consumer_offsets, a broker
  # set aside. At the end of the list.
  - id: topologie
    name: Topologie
    sim: topologie
    sim_replay: 2h
    sim_speed: 240
    collect: {consumer_offsets: true}
  # The v32 (lot B3b, topologie-suite-v32.spec.ts): the preset suite replayed over 24 hours (in about 15 s): nine groups that lose their
  # coordinator with broker 3, a static member gone, positions erased, a validation every four minutes, the assignor range with seven
  # rebalances.
  - id: suite
    name: Suite
    sim: suite
    sim_replay: 24h
    sim_speed: 6000
    collect: {consumer_offsets: true}
  # The v32 (lot A2b, broker-suite-v32.spec.ts): the preset jbod, six brokers with two log directories and the runs of the brokers told
  # (the 2 restarts five times, the 4 leaves cleanly, the 5 returns with a directory fewer). Open to actions for the form of the maintenance only: nothing is run. At the end of the list.
  - id: jbod
    name: Jbod
    sim: jbod
    actions: {enabled: true}
  # The v32 (lot C3b, topics-v32.spec.ts): the preset topics32 (messages dated in the future, topics silent for months, an empty one, a topic
  # that the account may not describe), with fifteen days of ends and sizes written before the server starts (web/e2e/seed). Open to actions,
  # no approval; at the end of the list.
  - id: topics32
    name: Topics32
    sim: topics32
    actions: {enabled: true}
  # The v32 (lot E3b, connect-suite-v32.spec.ts, block rebut): the preset cycle, whose topic dlq.shop takes 1 message a second, replayed over 30 minutes
  # (in 30 s) so that the series of its total exists; the simulated Connect, open to actions (the test makes the sinks). At the end of the list.
  - id: rebut
    name: Rebut
    sim: cycle
    sim_replay: 30m
    sim_speed: 60
    actions: {enabled: true}
    connect: [{name: main, sim: true}]
  # The v32 (lot D3b, alerts-v32.spec.ts): the preset racine, small, whose rack dc-b goes down 60 s after the start: the alert root rack_lost and
  # the alerts that coincide with it (lag, agents, Connect). At the end of the list.
  - id: racine
    name: Racine
    sim: racine
    metrics: {sim: true, source: jolokia}
    hosts: {sim: true}
  # The v33 (lot E4, streams-v33-*.spec.ts): the preset streams33, twelve topics and two applications of Kafka Streams replayed over 72 hours (a change of
  # topology at 12 h, an instance gone at 40 h, its state rebuilt ten minutes later; the eight days are proved in Go with the same dates). At the end of the list.
  - id: streams33
    name: Streams33
    sim: streams33
    sim_replay: 72h
    sim_speed: 6000
    actions: {enabled: true}
  # The v33 (lot B3c, clients-v33.spec.ts): the preset clients, small and four groups whose clients change (two names new, two gone and a
  # machine gone, names that change, a static holder), with ten days of readings of their clients written before the server starts
  # (web/e2e/seed, -clients). The server starts in the state at the end of that history (clients-end), not in the state of its first
  # day: nobody would be shown gone or back. At the end of the list.
  - id: clients
    name: Clients
    sim: clients-end
  # The v33 (lot R33, connect-restes-v33.spec.ts): two simulated Connect clusters, whose plugins differ (Elasticsearch 14.0.12 and 14.1.0, no S3 sink
  # at the second: connectfake.Distribution). At the end of the list.
  - id: parc
    name: Parc
    sim: small
    connect: [{name: main, sim: true}, {name: lyon, sim: true}]
  # The v33 (lot R33, step 38): a Connect cluster that declares its internal topics (the config one is a user topic: the badge shows the declaration).
  - id: ambigu
    name: Ambigu
    sim: topics30
    connect: [{name: main, sim: true}, {name: lyon, sim: true}]
  - id: declare
    name: Declare
    sim: topics30
    connect: [{name: main, sim: true, internal_topics: {config: journal.applicatif, offsets: absent-offsets, status: absent-status}}]
  # The v33 (lot R33, moves-v32.spec.ts): the preset fleet of flotte, replayed the same way, whose reassignment the spec cancels for real (the API, then the
  # form): the shared reassignments of flotte are left to the other specs. Open to actions. At the end of the list.
  - id: annule
    name: Annule
    sim: fleet
    sim_replay: 15m
    sim_speed: 30
    actions: {enabled: true}
  # The v33 (lot D4a, chronicle-curves.spec.ts): the preset meta (it holds payments.orders), replayed, with the cases of the chronicle written in its history by the seed (-chronicle). At the end of the list.
  - id: chronique
    name: Chronique
    sim: meta
    sim_replay: 15m
    sim_speed: 30
  # The v33 (lot F3a, upgrade-v33.spec.ts): the preset upgradepast (the climb of upgrade, slowed down: twelve brokers on 3.9, eleven restarted on 4.0, one
  # every 100 minutes from the first hour, the twelfth forgotten), replayed 25 hours in 23 s (the last restart, at 17.6 h, is over 16 s after the start, before the specs begin: no leader or ISR moves under demote-v33) so that the history of the versions exists. Open to actions with an approval of the destructive
  # gestures (the demotion of the leaders). The topic ledger has a minimum equal to its factor. At the end of the list.
  - id: upgrade
    name: Upgrade
    sim: upgradepast
    sim_replay: 25h
    sim_speed: 4000
    actions: {enabled: true, approval: [destructive]}
  # The same climb at its own pace (over 8 minutes of a replay of 15), for demote-v33.spec.ts alone: the removals of leaders, the moves and the plans it writes reach no reading of upgrade (upgrade-v33.spec.ts).
  - id: demote
    name: Demote
    sim: upgrade
    sim_replay: 15m
    sim_speed: 30
    actions: {enabled: true, approval: [destructive]}
  # The v50 (menage.spec.ts): the preset cleanup, replayed over 40 days in about 5 s so that the delay of 30 days can judge (what stops at
  # the first minute is idle for 40 days at the end of the replay, and the 90 days are not yet observed). Open to actions, with no approval: the preparation of a deletion is then refused (409 approval_not_required) and nothing is deleted.
  - id: cleanup
    name: Cleanup
    sim: cleanup
    sim_replay: 960h
    sim_speed: 200000
    actions: {enabled: true}
  # Nothing to clean: the demo, whose stopped group starts again at the twelfth minute, replayed over 10 days (the delay of 7 days is observed).
  - id: tidy
    name: Tidy
    sim: demo
    sim_replay: 240h
    sim_speed: 100000
  # The v57 (group-retard-057.spec.ts, group-membres-057.spec.ts): the Paris cluster of the demo video, replayed over 15 days in about 2 s, whose group
  # eta-predictor-consumer (8 members on 4 machines) reads half as fast on its machine 0 from 3 hours before the end of the replay. At the end of the list.
  - id: lente
    name: Lente
    sim: video-prod-par1
    sim_replay: 360h
    sim_speed: 200000
    retention: {aggregates: 480h, topology: 480h}
  # The preset cleanup-acl: cleanup, plus a topic deleted on the second day whose ACLs stay. Its deletions are asked to
  # a second operator: auteur and approbateur (no backquote here: the shell would run them).
  - id: menage-accord
    name: Menage accord
    sim: cleanup-acl
    sim_replay: 960h
    sim_speed: 200000
    actions: {enabled: true, security: true, approval: [destructive, security]}
EOF

# Three days of readings of two disks that fill (broker 5 and the file system /data/broker-5 of
# kafka-b of saturation), written in its history before the server starts: the projection
# needs a day of them (saturation.spec.ts). The same program writes a day of the ends of the topic of
# 1,200 partitions of `timeline`, eighteen minutes of the journal of `meta` (ending now, before the first capture of the server), and fifteen days of the
# history of the connectors of `histoire`, and the first reading of the versions of `upgrade` (twelve brokers on 3.9 before the replay: its first reading does not wait for the pace of the machine).
go run ./web/e2e/seed -data "${KONCIERGE_E2E_DATA:-$work/data}" -cluster saturation -timeline timeline -meta meta -lost perdu -connect histoire -split split31 -topics32 topics32 -clients clients -chronicle chronique -upgrade upgrade

# The first pass of the alerts, which fills the memo of the home screen, comes 5 s after the start instead of 30 s: the replays of
# 15 minutes in 30 s (flotte) are seen twice, and the ten minutes of its gap of leaders pass (the variable is the tests' only).
export KONCIERGE_TEST_FIRST_PASS=5s

# All accounts at once: an existing account turns the bootstrap off.
export KONCIERGE_PASSWORD="$KONCIERGE_BOOTSTRAP_PASSWORD"
"$bin" user add admin -role operator -config "$work/koncierge.yaml" || true
"$bin" user add lecteur -role reader -config "$work/koncierge.yaml" || true
"$bin" user add dpo -role operator -config "$work/koncierge.yaml" || true
"$bin" user add alice -role none -cluster banc=operator,demo=reader,atelier=reader -config "$work/koncierge.yaml" || true
# The two super administrators of the settings screen (settings.spec.ts): they read the clusters, as `lecteur` does.
# The operator of one Connect cluster only (`pilote`): the comparison of the plugins has nothing to compare with (connect-restes-v33.spec.ts).
"$bin" user add dora -role none -cluster pilote=operator -config "$work/koncierge.yaml" || true
# dorine (connect-restes-v33.spec.ts): operator of pilote, reader of parc: the plugins of the Connect clusters are not hers on parc.
"$bin" user add dorine -role none -cluster pilote=operator,parc=reader -config "$work/koncierge.yaml" || true
"$bin" user add supa -role reader -config "$work/koncierge.yaml" || true
"$bin" user add supb -role reader -config "$work/koncierge.yaml" || true
# The two operators of `approvals`: the author of a request and the one who decides it.
"$bin" user add auteur -role none -cluster approvals=operator,gestes-accord=operator,menage-accord=operator -config "$work/koncierge.yaml" || true
"$bin" user add approbateur -role none -cluster approvals=operator,gestes-accord=operator,menage-accord=operator -config "$work/koncierge.yaml" || true
# The accounts of the replays between clusters: operator of the source and of the target, operator of the source only.
"$bin" user add croise -role none -cluster atelier=operator,relais=operator -config "$work/koncierge.yaml" || true
"$bin" user add solo -role none -cluster atelier=operator -config "$work/koncierge.yaml" || true
# The health of Koncierge (koncierge-*.spec.ts): `ecoute` reads two clusters whose sources are outside their limits (a mute broker, silent agents) and
# nothing else, so that its pastille is orange and says so; `sain` reads two clusters that are well, whose pastille is green.
"$bin" user add ecoute -role none -cluster mute=reader,agents=reader -config "$work/koncierge.yaml" || true
"$bin" user add sain -role none -cluster banc=reader,atelier=reader -config "$work/koncierge.yaml" || true

# The scripted LLM endpoint of the assistant's panel.
FAKE_LLM_PORT=$llm_port node web/e2e/fake-llm.mjs &
llm_pid=$!
# It must be up before the server starts: a port already taken kills it (EADDRINUSE), and the specs of the assistant would then
# talk to whatever answers there.
llm_up=
for _ in $(seq 1 40); do
  if [ "$(curl -s --max-time 2 "http://127.0.0.1:$llm_port/ready" || true)" = fake-llm ]; then
    # An orphan fake model can answer before ours dies of EADDRINUSE: leave it the time to die, and count the model up
    # only if our own process is still alive.
    sleep 1
    kill -0 "$llm_pid" 2> /dev/null && llm_up=1
    break
  fi
  kill -0 "$llm_pid" 2> /dev/null || break
  sleep 0.25
done
[ -n "$llm_up" ] || { echo "serve.sh: the fake model (fake-llm.mjs) does not answer on port $llm_port: is it already taken?" >&2; exit 1; }
"$bin" serve -config "$work/koncierge.yaml" > "$work/koncierge.log" 2>&1 &
for _ in $(seq 1 60); do curl -sf http://127.0.0.1:$server_port/healthz > /dev/null && break; sleep 0.5; done
echo "ready"
# Dies with the fake model too: the specs of the assistant need it.
wait -n
echo "serve.sh: a server stopped (the fake model or koncierge): see $work/koncierge.log" >&2
exit 1
