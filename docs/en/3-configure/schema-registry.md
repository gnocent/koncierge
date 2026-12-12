# Schema Registry

This page answers: how do I connect a schema registry, and what can Koncierge do with it?

A cluster declares its registry in `schema_registry:` (see the reference file): one or several addresses, tried in turn, 10 s per call; HTTP or HTTPS (CA, client certificate); basic authentication or a token, secrets read from files. Koncierge speaks the Confluent API in the default context; it works with compatible registries such as Karapace. Apicurio's own API and Glue are not supported. Without the section nothing changes.

## Reading

- **Schemas screen**: subjects (filter, pages of 500), versions, type (Avro, Protobuf, JSON Schema), references, compatibility level (subject and global). Two versions are compared line by line.
- **Topic page**: the subjects `<topic>-key` and `<topic>-value`. A schema under another name is found from the Schemas screen.
- **Messages decoded**: reading, live tail and search decode the registry wire format and show JSON with subject, version and id. Avro comes out as natural JSON, Protobuf as `protojson`. A message that cannot be decoded stays in hexadecimal with the reason.
- The screen never waits more than 3 s for a schema; a failure is remembered for 30 s; a schema is cached by id. Decoding follows `messages.readers`, and the [masking](masking.md) applies after it.
- A key or value is cut at 64 KiB for display, after masking; filters search the whole message.

## Testing a schema

Asks the registry whether a pasted schema is compatible with a subject at the level that applies, registering nothing. A reader can do it.

## Writing

These actions need `actions.enabled` and the operator role, go through preview and confirmation, and belong to the `ecosystem` approval family. They write to the registry only.

- **Change a compatibility level**, of a subject or the global one. Existing versions are left alone.
- **Register a version**: the preview is the registry's compatibility test; an incompatibility blocks with the registry's reasons. At transitive levels the preview tests the last version only and says so.
- **Delete** a version or a subject, in two steps as the registry does. The soft deletion hides versions. The permanent deletion cannot be undone, asks to type the name again and is a `destructive` action. A deletion is refused while another schema refers to it.
- A subject in `READONLY` refuses writes; the subject's mode wins over the global one.

A preview goes stale (409) if a version or level changed since. A write goes to one address only; if the answer is not heard, the error says the state is unknown and Koncierge reads again.

## Producing an encoded message

In "Produce a message", name a schema for the value and optionally the key: a subject and a version or "latest". The typed JSON is encoded as the Confluent serializer does. Avro supports the usual logical types (dates, timestamps, decimals, uuid), Protobuf the standard JSON mapping, JSON Schema is checked before anything is written. A message that does not conform blocks the preview and names the field at fault. The journal keeps the id, subject, version and size, never the content. If the broker does not answer within 30 s the action is reported failed though the message may have been written: look at the topic before trying again.

## Compatibility notes

Confluent Schema Registry and Karapace were played the same way. Karapace has no `READONLY` mode and no version route, so `koncierge check` does not show its version. Apicurio and Redpanda's registry were not tried.

## See also

- [Kafka Connect](kafka-connect.md)
- [Security and approvals](security-and-approvals.md)
- [Masking](masking.md)
