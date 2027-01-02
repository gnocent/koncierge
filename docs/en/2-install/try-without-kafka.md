# Try it without Kafka

This page answers: how do I see Koncierge working with no cluster at all?

A simulated cluster needs nothing else. Go 1.27 is enough, because the interface is already built into the repository:

```bash
make build
```

Save this as `koncierge.yaml`:

```yaml
auth:
  mode: none
clusters:
  - id: demo
    name: Demo
    sim: demo
    sim_replay: 15m
    sim_speed: 30
```

```bash
bin/koncierge serve -config koncierge.yaml
```

Open <http://127.0.0.1:8090>. This cluster replays 15 minutes in 30 seconds: a host is lost, then returns.

With `auth.mode: none` everyone is an operator, so Koncierge refuses to listen outside the machine
([first run](first-run.md)).

## Other simulated presets

Replace `sim: demo` with another preset:

- `small`: a small cluster, the one of the example configuration.
- `large`: 25,000 topics and 100,000 partitions.
- `showcase2`, `showcase3`, `showcase5`: 2, 3 and 5 racks, with twelve hours of incidents when `sim_replay: 12h`.
- `wide`: 2,000 topics read by one group. `dense`: 96 brokers on 3 racks.
- `kafka4`: a Kafka 4.x cluster with the four group types, features, ELR and certificates.
- `certificates`: accounts that Kafka names by their certificate, one of which no listener gives ([security](../4-use/organization/accounts-by-certificate.md)).
- `streams`: three Kafka Streams applications, one lagging, one stopped.
- `retention`: topics and groups made to show the retention corridor.
- `agents`: agents of metrics that are not all well.

The scripts of the `recette/` folder start ready-made demos on simulated data (neither Kafka nor Docker).

See also: [first run](first-run.md), [what it does](../1-understand/what-it-does.md), [add a cluster](add-a-cluster.md).
