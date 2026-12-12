package fake

import (
	"net/http"

	"koncierge/internal/restclient"
)

// SimURL is the address that a simulated registry is joined at: nothing listens
// there, the requests are served in the process by Transport.
const SimURL = "http://schema-registry.sim"

// The schemas of Demo, minified as a client registers them.
const (
	avroString = `{"type":"string"}`

	orderV1 = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"}]}`
	orderV2 = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"}]}`

	money = `syntax = "proto3";
package common;

message Money {
  string currency = 1;
  int64 units = 2;
  int32 nanos = 3;
}
`
	payment = `syntax = "proto3";
package shop.payments;

import "common/money.proto";

message Payment {
  string id = 1;
  string order_id = 2;
  common.Money amount = 3;
  string method = 4;
}
`
	click = `{"$schema":"http://json-schema.org/draft-07/schema#","title":"Click","type":"object","properties":{"session":{"type":"string"},"page":{"type":"string"},"ts":{"type":"integer"}},"required":["session","page"]}`
	audit = `{"type":"record","name":"AuditEntry","namespace":"shop.audit","fields":[{"name":"actor","type":"string"},{"name":"action","type":"string"},{"name":"at","type":"long"}]}`
	hot   = `{"type":"record","name":"HotEvent","namespace":"shop.hot","fields":[{"name":"id","type":"string"},{"name":"kind","type":"string"}]}`
)

// Demo is a registry with the subjects of a simulated cluster, named after the
// topics of its presets (<topic>-key and <topic>-value): Avro, among which orders
// has two versions, the second adding a field with a default; Protobuf, where
// payments refers to another subject; JSON Schema; and a subject, audit-log,
// that has a level of its own.
func Demo() *Registry {
	r := New()
	r.Add("orders-key", Avro, avroString)
	r.Add("orders-value", Avro, orderV1)
	r.Add("orders-value", Avro, orderV2)
	r.Add("payments-key", Avro, avroString)
	_, v := r.Add("common-money", Protobuf, money)
	r.Add("payments-value", Protobuf, payment, Ref{Name: "common/money.proto", Subject: "common-money", Version: v})
	r.Add("clickstream-value", JSONSchema, click)
	r.Add("audit-log-value", Avro, audit)
	r.SetLevel("audit-log-value", "FULL")
	r.Add("hot-events-value", Avro, hot)
	return r
}

// Transport serves the requests of an http.Client to the registry without any
// network, whatever the address: for a simulated cluster.
func (r *Registry) Transport() http.RoundTripper { return restclient.InProcess(r) }
