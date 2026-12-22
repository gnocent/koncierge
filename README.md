*(Version française : [README_fr.md](README_fr.md))*

<h1 align="center">Koncierge</h1>
<h3 align="center">The SRE assistant for Kafka</h3>

<p align="center">
  <a href="https://github.com/gnocent/koncierge/releases"><img src="https://img.shields.io/github/v/release/gnocent/koncierge?include_prereleases" alt="Release"></a>
  <img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License Apache 2.0">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/Kafka-3.9%20%7C%204.x-231F20?logo=apachekafka&logoColor=white" alt="Kafka 3.9 and 4.x">
</p>

<p align="center"><b>Koncierge watches your Kafka clusters, tells you what to focus on, explains why and lets you act.<br>
One binary, nothing else to install.</b></p>

<p align="center"><img src="docs/assets/home.png" alt="The cluster fleet: the health of four clusters at a glance, and the points that need attention"></p>

A Kafka cluster is alive. Messages arrive, cross the brokers, pile up or drain away; consumer groups fall behind and catch up,
partitions change leader, disks fill up. Koncierge shows it that way, and it knows what deserves your attention.

<p align="center"><img src="docs/assets/flux.gif" alt="The flow of messages, from producers to topics and on to consumer groups, animated at the real rate"></p>

<p align="center"><i>The path of the messages, animated at the real rate: ribbons sized by the rate and coloured by what is wrong, from a
family of topics down to a partition.</i></p>

## Why Koncierge

- **Alive and embodied.** Flows animated at the real rate, the infrastructure drawn where it lives, treemaps, heatmaps over time
  and sparklines beside every number. Every view replays the last 15 days.
- **Kafka know-how built in.** It spots what matters without hundreds of rules to write: partitions at risk, a group about to
  lose messages, a disk full this week, a rack whose loss would hurt. Each problem comes with its proofs, an explanation and the
  action to take, which you run from the same screen with a preview, a confirmation and a trace.
- **An AI assistant inside.** Give it access to an LLM and ask in plain words, typed or dictated (a local speech-to-text
  model, [dictation](docs/en/4-use/voice-dictation.md)): it answers with the cluster's own figures and
  opens the right screen.
- **Open.** REST API, MCP access for your own assistants, export of metrics and events to OTLP and Elasticsearch, alerts by
  webhook (Teams, Mattermost; secret headers, TLS) or mail, a Prometheus `/metrics` page that can carry the state of Kafka behind a token,
  and sign-in with local accounts, LDAP or [OpenID Connect](docs/en/3-configure/oidc-sign-in.md).
- **One binary.** Collection, local storage, web interface and API: nothing else to install.
- **No telemetry.** No update check, nothing loaded from a third party: [security and trust](docs/en/1-understand/security-and-trust.md).

Made for those who run Kafka: administrators, SREs and power users.

## A look inside

**The two-minute tour**: [watch the video](https://github.com/gnocent/koncierge/releases/download/v0.42.0/koncierge-demo.mp4), shot on the simulated demo.

**One cluster, as it stands.** Racks, hosts, brokers, disks and partitions, with the risks first.

<p align="center"><img src="docs/assets/physical.png" alt="The physical view of a cluster: racks, brokers, disks and their risks"></p>

**Five menus, five questions.**

| Menu | It answers |
|---|---|
| Physical view | Where do the machines, brokers and replicas stand, and what is at risk? |
| Data | What is stored: families of topics, topics, messages, schemas? |
| Consumption | Who reads what, how far behind, and through which flows? |
| Operations | What is wrong, what happened, what is under way? |
| Organization | Who owns what, who may do what? |

**One drawing over time, for every object.** For a topic: what it takes in and what its consumer groups read, with the lag as the
gap between the two; who reads it, partition by partition, and how full it is. The same drawing exists for a consumer group, a broker,
a rack and a machine.

<p align="center"><img src="docs/assets/topic-fil.png" alt="The first view of a topic: produced and read rates over time with the lag between them, its consumer groups, its partitions and its size"></p>

**A dashboard of your own.** Say what you want to watch, by keyboard or by voice, then move and resize the blocks by hand, or add and change a block from a menu. Fifteen
drawings, among them the topics as a treemap, the racks and their brokers, the thread of a topic and the days left before a disk is full;
each change can be undone. [My dashboard](docs/en/4-use/dashboard.md) says how.

<p align="center"><img src="docs/assets/dashboard-menu.gif" width="760" alt="The add menu of the dashboard: a topic, a measure and a window, the drawing previewed live, then the block placed"></p>

**Ask the assistant.** A question in plain words, typed or [spoken hands-free](docs/en/4-use/voice-dictation.md), an answer with the cluster's figures and a chart, or a whole dashboard built for you.

<p align="center"><img src="docs/assets/assistant.gif" width="760" alt="The assistant answers a question with the cluster's figures and a chart, then builds a whole dashboard"></p>

**What no longer serves, what has drifted.** [Cleanup](docs/en/4-use/operations/cleanup.md) lists the topics and consumer groups with no sign
of life and files their deletion for approval; [Checks](docs/en/4-use/operations/config-checks.md) shows the settings that differ from the rest of the cluster.

Website: <https://koncierge.dev>

## Try it in one minute

No Kafka needed: a simulated cluster comes with the binary.

1. **Get the binary**: download the archive for your system from the [releases page](https://github.com/gnocent/koncierge/releases) (Linux, macOS, Windows;
   amd64 and arm64), or build it with Go 1.27 (`make build`, the interface is already built).
2. **Write a configuration and start it:**

```bash
cat > koncierge.yaml <<'YAML'
auth:
  mode: none
clusters:
  - id: demo
    name: Demo
    sim: demo
    sim_replay: 15m
    sim_speed: 30
YAML
./koncierge serve -config koncierge.yaml      # bin/koncierge after make build, koncierge.exe on Windows
```

The mode `none` is accepted here only because the server listens on `127.0.0.1`, its default address: anywhere else, Koncierge
refuses to start without authentication.

Open <http://127.0.0.1:8090>. For the full tour — four simulated clusters and fifteen days of incidents — run
`recette/demo-video.sh` (Node.js is needed to build the interface).

**On real brokers**: the [Docker lab](docs/en/2-install/lab.md) starts three Kafka brokers on your machine and lets you
cause four incidents on purpose (a group that stalls, a broker that goes down, a disk that fills, a topic that sits on two
brokers out of three), each with its way back, to compare what Koncierge shows. `lab/scenario.sh up-all` also runs Koncierge
itself in a container: nothing to install but Docker.

## Documentation

| | |
|---|---|
| [Understand](docs/en/1-understand/README.md) | how it works, what it does, scale, limits |
| [Install](docs/en/2-install/README.md) | requirements, first run, add a cluster, connect, deploy |
| [Configure](docs/en/3-configure/README.md) | settings, alerts, security, masking, schemas, Connect, metrics |
| [Use](docs/en/4-use/README.md) | the five menus, one sheet per screen, the assistant, time travel |
| [Journeys](docs/en/5-journeys/README.md) | by profile and by situation: where to look, what to do |
| [Reference](docs/en/reference/README.md) | REST API, MCP tools, full configuration |

## Status

Version 0.57, a beta, checked by its test suites (Go and interface) on a simulator and on Docker labs; the last full pass on the
bench of 12 brokers dates from version 0.34, the last run of the whole interface suite from version 0.54. It has not run on a production cluster yet:
[limits](docs/en/1-understand/limits.md) says what remains to be seen, and the [releases](https://github.com/gnocent/koncierge/releases)
say what each version brought.

## What's next

- An assistant that adds a cluster step by step: a welcome without cluster, the addresses, the security broker by broker, the rights, the metrics, the name, then the addition with an automatic restart.
- One short video per use case, shot on the lab.

Small, frequent versions. Feedback is welcome: [discussions](https://github.com/gnocent/koncierge/discussions) for opinions and
questions, [issues](https://github.com/gnocent/koncierge/issues) for bugs.

## Disclaimer

Koncierge is a beta. Despite the care taken — a preview, a confirmation and a trace for every action, approvals, safeguards
that refuse to act on a reading they cannot confirm — it has never run on a production cluster.

- **Use it at your own risk.** It comes with no warranty of any kind (sections 7 and 8 of the [license](LICENSE)): the
  author is not liable for any harm to your clusters or your data.
- **Actions are off by default.** Nothing changes a cluster unless you set `actions.enabled`. Try them first on a cluster you
  can afford to break.
- **No commitment.** No promise of security fixes, bug fixes or new features, nor of any delay.
- **Built with AI.** The author wrote the specification and the framing, steered the work and checked the result; the code
  itself was written by AI, and not every line has been reviewed by a human. How it is checked, and what the tests do not
  cover: [security and trust](docs/en/1-understand/security-and-trust.md).

## Support the project

Koncierge is free. Keeping it alive and making it grow has a cost, AI included. If it helps you, you can
[sponsor it](https://github.com/sponsors/gnocent).

## License

Copyright © 2026 GNocent. Released under the [Apache License 2.0](LICENSE). Contributing: [develop](docs/en/develop.md).

The interface embeds two fonts under the SIL OFL 1.1: Bai Jamjuree (`web/public/licenses/LICENSE-Bai-Jamjuree.txt`) and IBM Plex Sans (`web/public/licenses/LICENSE-IBM-Plex-Sans.txt`).
