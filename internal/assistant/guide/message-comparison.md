# Comparing messages: forms, keys, saved readings
tags: forms, structure, shape, compare messages, keys, key sample, saved readings, saved=, topic_detail forms, topic_detail keys, topic_detail readings

topic_detail forms: the structure (fields with their genre, shapes, where the shape changed) of the last reading of messages that the caller made on the page of the topic, kept in memory; examined false when none was kept. Nothing is read from the brokers. A field is named only where a schema declares it (a record field of Avro, a field of Protobuf), the others are numbered fields; a path that a masking rule covers is of the genre masked. No value and no size is given.
topic_detail keys: always examined false. The keys of a window of time are counted by a person from the page of the topic; the assistant never starts that reading and keeps no result of it.
topic_detail readings: the saved readings of the caller on the topic (name, scope, link). The link carries saved=<id> and opens the reading without reading anything. Never their filters or their address; the readings of other people are not listed (their names are free text).
Everything is closed while the masking rules are not in force (repair mode).
