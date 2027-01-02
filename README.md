<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo.svg" width="96" alt="">
  </picture>
</p>

<h1 align="center">Koncierge</h1>
<h3 align="center">The SRE assistant for Kafka</h3>

<p align="center"><a href="README_fr.md">Version française</a></p>

<p align="center">
  <a href="https://github.com/gnocent/koncierge/releases"><img src="https://img.shields.io/github/v/release/gnocent/koncierge?include_prereleases" alt="Release"></a>
  <img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="License Apache 2.0">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/Kafka-3.9%20%7C%204.x-231F20?logo=apachekafka&logoColor=white" alt="Kafka 3.9 and 4.x">
</p>

<p align="center"><b>A Kafka cluster is alive. Koncierge shows it that way.</b></p>

<p align="center">A single binary that is at once the collector, the history store and the monitoring and management tool of your Kafka clusters.<br>It also feeds your observability and plugs into your tools, even without its interface.</p>

<p align="center"><img src="docs/assets/home.png" alt="The cluster fleet: the health of every cluster at a glance, and the points that need attention"></p>

<p align="center"><img src="docs/assets/flux.gif" alt="A lag followed to its cause: every flow of the cluster, one topic singled out by a click, its partitions by rack, then the consumers that cannot keep up"><br><i>A lag, followed to its cause in three clicks: every flow, one topic, its partitions, the consumers that cannot keep up.</i></p>

## Why Koncierge

- **Alive.** Animated flows, the infrastructure drawn, treemaps and heatmaps; every view replays up to 15 days.
- **Kafka know-how built in.** Problems spotted without rules to write, with their evidence and the action ready to run.
- **An AI assistant.** Your questions in plain words, typed or spoken; it answers with the figures and builds your dashboards.
- **It explains itself.** A button lights each main screen zone by zone and says what to look at, aloud if you like.
- **Self-contained and open.** Its own collection and its own store, no prior observability needed; OTLP, Elasticsearch and Prometheus export, REST API, MCP, webhooks, LDAP and OpenID Connect.
- **Easy to install.** A single binary, nothing else to deploy; it also runs on a closed, air-gapped network.

## A glimpse

<p align="center"><img src="docs/assets/physical.png" alt="The physical view of a cluster: racks, brokers, disks and their risks"><br><i>A cluster as it stands: racks, hosts, brokers and disks, the risks first.</i></p>

<p align="center"><img src="docs/assets/writes.png" alt="Slow writes: in each broker, where the time of a write goes, and the broker whose copies the others wait for"><br><i>Slow writes: where the time goes, which broker makes the others wait, and what to check first.</i></p>

<p align="center"><img src="docs/assets/topic.png" alt="The description of a topic: its producers, its partitions rack by rack and broker by broker, the consumer groups that read it and how late they are"><br><i>A topic in one drawing: who writes, where each partition lies, who reads and how late.</i></p>

<p align="center"><img src="docs/assets/security.png" alt="The rights by team: the accounts of each team facing the topics of each team, one ribbon to write, one to read, and what any account may read"><br><i>Who may touch whose topics: the rights by team, by account or by certificate, and what any account can read.</i></p>

<p align="center"><img src="docs/assets/explain.gif" width="760" alt="The Explain button: the screen darkens, one zone lights at a time, a bubble says what it is and what to look at"><br><i>New to Kafka, or to the screen? It explains itself, one zone at a time. <a href="https://github.com/gnocent/koncierge/releases/download/v0.62.0/koncierge-tour-en.mp4">The guided tour on video</a>, two minutes, read by a synthetic voice.</i></p>

<p align="center"><img src="docs/assets/dashboard-menu.gif" width="760" alt="The add menu of the dashboard: an object, a measure, the drawing previewed, then the block placed"><br><i>A dashboard of your own: twenty-eight drawings, added from a menu or asked of the assistant.</i></p>

<p align="center"><img src="docs/assets/assistant.gif" width="760" alt="The assistant answers with the cluster's figures and a chart, then adds the blocks asked for to the dashboard"><br><i>The assistant: a question, an answer in figures, or blocks added to your dashboard.</i></p>

<p align="center"><img src="docs/assets/wizard.png" width="760" alt="The add-a-cluster assistant: every broker tested, rack by rack"><br><i>Add a cluster step by step: every broker tested, rack by rack.</i></p>

## Try it in one minute

No Kafka needed: a simulated cluster ships with the binary.

1. Download the archive for your system from the [releases](https://github.com/gnocent/koncierge/releases) (Linux and macOS, amd64 and arm64; Windows, amd64).
2. Start it:

```bash
printf 'auth:\n  mode: none\n' > koncierge.yaml
./koncierge serve -config koncierge.yaml
```

3. Open <http://127.0.0.1:8090>: the home offers the simulated cluster in one click, or the assistant to plug in yours.

Docker lab, full demo, deployment: [Install](docs/en/2-install/README.md).

## Documentation

| | |
|---|---|
| [Understand](docs/en/1-understand/README.md) | how it works, what it does, scale, limits |
| [Install](docs/en/2-install/README.md) | requirements, first run, add a cluster, deploy |
| [Configure](docs/en/3-configure/README.md) | settings, alerts, security, masking, schemas, Connect, metrics |
| [Use](docs/en/4-use/README.md) | the five menus, one page per screen, the dashboard, the assistant |
| [Journeys](docs/en/5-journeys/README.md) | by profile and by situation: where to look, what to do |
| [Reference](docs/en/reference/README.md) | REST API, MCP tools, full configuration |

## Status

Version 0.63, a beta: checked by its tests on a simulator and Docker labs, never yet on a production cluster
([limits](docs/en/1-understand/limits.md)). Your feedback: [discussions](https://github.com/gnocent/koncierge/discussions) and [issues](https://github.com/gnocent/koncierge/issues).

## Disclaimer

- **At your own risk.** No warranty of any kind (sections 7 and 8 of the [license](LICENSE)); the author is not liable for any damage to your clusters or your data.
- **Actions are off by default.** Nothing changes a cluster unless you set `actions.enabled`.
- **No commitment** to fixes, features or any delay.
- **Built with AI**, steered and checked by the author: [security and trust](docs/en/1-understand/security-and-trust.md).

## Support and license

Koncierge is free; you can [support it](https://github.com/sponsors/gnocent). Copyright © 2026 GNocent, [Apache 2.0 license](LICENSE). Contribute: [develop](docs/en/develop.md).
