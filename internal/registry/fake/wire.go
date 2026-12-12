package fake

import (
	"context"
	"encoding/json"
	"fmt"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
)

var (
	demoChannels = []string{"web", "app", "store"}
	demoMethods  = []string{"card", "transfer", "wallet"}
	demoPages    = []string{"/", "/catalog", "/cart", "/checkout", "/help"}
)

// DemoWire writes the values of three simulated topics as the serializers of
// the registry of Demo would: orders in Avro (the first version of the schema
// for one message in four, the second for the others), payments in Protobuf and
// clickstream in JSON Schema, each with the identifier that Demo gives its
// schema. The keys and the other topics are left to the simulator. It fits
// sim.Wire; the same hash gives the same message.
func DemoWire() func(topic string, h uint64, offset int64, key string) ([]byte, bool) {
	reg := Demo()
	client, err := registry.New(config.SchemaRegistry{URLs: []string{SimURL}}, reg.Transport())
	if err != nil {
		panic(err) // it fails for lack of an address only
	}
	dec := decode.New(client, nil)
	ordersV1, ordersV2 := reg.ID("orders-value", 1), reg.ID("orders-value", 2)
	payment, click := reg.ID("payments-value", 1), reg.ID("clickstream-value", 1)
	return func(topic string, h uint64, offset int64, key string) ([]byte, bool) {
		var id int
		var value map[string]any
		switch topic {
		case "orders":
			id = ordersV2
			value = map[string]any{"id": fmt.Sprintf("O%d", 100000+offset), "customer": key, "amount": float64(500+h%90000) / 100, "currency": "EUR"}
			if h%4 == 0 {
				id = ordersV1
			} else {
				value["channel"] = demoChannels[h/7%uint64(len(demoChannels))]
			}
		case "payments":
			id = payment
			value = map[string]any{"id": key, "order_id": fmt.Sprintf("O%d", 100000+h%3000), "method": demoMethods[h%uint64(len(demoMethods))],
				"amount": map[string]any{"currency": "EUR", "units": h % 500, "nanos": (h / 500 % 100) * 10_000_000}}
		case "clickstream":
			id = click
			value = map[string]any{"session": fmt.Sprintf("s-%d", h%5000), "page": demoPages[h%uint64(len(demoPages))], "ts": 1_790_000_000 + offset}
		default:
			return nil, false
		}
		js, err := json.Marshal(value)
		if err != nil {
			return nil, false
		}
		b, err := dec.Encode(context.Background(), id, js)
		return b, err == nil
	}
}
