package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The values of the topics that the bench does not seed: a JSON shaped by the name of the topic, drawn from the hash of
// the message alone, whose size with the key runs around the average that the topic is made with.

// maxValue bounds a value: a topic of scanned documents would otherwise cost hundreds of MB a read.
const maxValue = 16 << 10

type field struct {
	name string
	v    any
}

// object is a JSON object written in the order of its fields, which is the order of the columns of a reading.
type object []field

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		v, err := json.Marshal(f.v)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "%q:%s", f.name, v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func obj(pairs ...any) object {
	o := make(object, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		o = append(o, field{pairs[i].(string), pairs[i+1]})
	}
	return o
}

// draw gives the successive choices of one message.
type draw uint64

func (d *draw) n(n int) int {
	*d += 0x9e3779b97f4a7c15
	z := uint64(*d)
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return int((z ^ z>>31) % uint64(n))
}

func (d *draw) of(words ...string) string { return words[d.n(len(words))] }
func (d *draw) money(max int) float64     { return float64(100+d.n(max*100)) / 100 }
func (d *draw) id(prefix string) string   { return fmt.Sprintf("%s-%06d", prefix, d.n(1_000_000)) }
func (d *draw) mail() string {
	return d.of("camille", "noa", "sacha", "lou", "alix", "eden") + "." + d.of("martel", "verdier", "lacombe", "roussel", "brunet") + "@example.com"
}
func (d *draw) city() string { return d.of("Lyon", "Nantes", "Lille", "Rennes", "Dijon", "Toulouse") }

// shape is a value before it is brought to its size: its fields, the last ones being the first to go when the average
// of the topic is small, then what grows it: a list of items, or a text of sentences written in the object at into.
type shape struct {
	fields object
	list   string
	text   bool
	item   func() any
	into   string // the field of the object that takes the list or the text, "" for the value itself
	odd    string // the field that one message in 40 lacks
}

// sentence gives the sentences of the body of a notification.
func sentence(d *draw) func() any {
	return func() any {
		switch d.n(5) {
		case 0:
			return fmt.Sprintf("Votre commande %s est enregistrée. ", d.id("ORD"))
		case 1:
			return fmt.Sprintf("Le colis %s est attendu à %s avant %d h. ", d.id("SHP"), d.city(), 10+d.n(9))
		case 2:
			return fmt.Sprintf("La facture %s de %.2f EUR est disponible dans votre espace. ", d.id("INV"), d.money(400))
		case 3:
			return fmt.Sprintf("Vous avez %d jours pour retourner un article. ", 14+d.n(17))
		}
		return fmt.Sprintf("Votre solde de fidélité est de %d points. ", d.n(5000))
	}
}

func shapeOf(topic string, offset int64, at time.Time, d *draw) shape {
	name := strings.TrimPrefix(topic, "par1.") // the copy that MirrorMaker 2 makes
	family, _, _ := strings.Cut(name, ".")
	ts := at.UnixMilli() // a date written in a value is that of its message
	switch {
	case name == "audit.user-actions.v1":
		return userAction(at, d)
	case family == "payments":
		return shape{odd: "risk", list: "steps", fields: obj("payment_id", d.id("PAY"), "amount", d.money(900), "status", d.of("authorized", "captured", "declined", "authorized"),
			"method", d.of("card", "transfer", "wallet"), "risk", obj("score", d.n(100), "rule", d.of("velocity", "geo", "none")),
			"card", obj("brand", d.of("visa", "mastercard", "cb"), "last4", fmt.Sprintf("%04d", d.n(10000))),
			"order_id", d.id("ORD"), "currency", "EUR", "merchant", d.of("boutique-web", "boutique-app", "magasin-12"), "country", d.of("FR", "BE", "NL", "ES")),
			item: func() any {
				return obj("step", d.of("received", "checked", "3ds", "authorized", "notified"), "node", fmt.Sprintf("pay-%02d", 1+d.n(12)), "ms", d.n(400))
			}}
	case family == "orders":
		return shape{odd: "shipping", list: "items", fields: obj("order_id", d.id("ORD"), "status", d.of(orderStatus...), "total", d.money(600),
			"customer_id", d.id("CUS"), "shipping", obj("city", d.city(), "method", d.of("standard", "express", "relais")),
			"channel", d.of("web", "app", "store"), "currency", "EUR", "promo", d.of("none", "none", "NOEL10", "BIENVENUE"), "warehouse", d.of("lyon-1", "lille-2")),
			item: func() any {
				return obj("sku", d.id("SKU"), "qty", 1+d.n(4), "price", d.money(90))
			}}
	case family == "shipments":
		return shape{list: "checkpoints", fields: obj("shipment_id", d.id("SHP"), "status", d.of("picked", "in_transit", "out_for_delivery", "delivered"),
			"carrier", d.of("colis-nord", "express-rhone", "velo-ville"), "eta_min", d.n(2880), "position", obj("lat", float64(43000+d.n(7000))/1000, "lon", float64(d.n(6000))/1000),
			"order_id", d.id("ORD"), "weight_kg", d.money(30), "hub", d.city()),
			item: func() any {
				return obj("hub", d.city(), "event", d.of("arrived", "sorted", "departed"), "min_ago", d.n(3000))
			}}
	case family == "inventory":
		return shape{list: "movements", fields: obj("sku", d.id("SKU"), "on_hand", d.n(500), "reserved", d.n(40), "warehouse", d.of("lyon-1", "lille-2", "nantes-3"),
			"location", obj("aisle", d.n(30), "shelf", d.n(8)), "reorder_at", 20+d.n(50), "unit", d.of("piece", "carton"), "supplier", d.of("Atelier Mistral", "Comptoir Loire")),
			item: func() any {
				return obj("type", d.of("in", "out", "count"), "qty", 1+d.n(20))
			}}
	case family == "customers":
		return shape{list: "recent_orders", fields: obj("customer_id", d.id("CUS"), "email", d.mail(), "segment", d.of("new", "regular", "vip"),
			"loyalty", obj("tier", d.of("bronze", "silver", "gold"), "points", d.n(5000)), "address", obj("city", d.city(), "country", "FR"),
			"language", d.of("fr", "en", "nl"), "newsletter", d.n(2) == 0, "orders_count", d.n(60), "status", d.of("active", "active", "dormant")),
			item: func() any {
				return obj("order_id", d.id("ORD"), "total", d.money(300), "status", d.of(orderStatus...))
			}}
	case family == "notifications":
		return shape{text: true, list: "body", item: sentence(d), fields: obj("notification_id", d.id("NTF"), "template", d.of("order_confirmed", "parcel_shipped", "password_reset", "invoice_ready"),
			"status", d.of("queued", "sent", "sent", "bounced"), "to", d.mail(), "meta", obj("priority", d.of("normal", "high"), "attempt", 1+d.n(3)),
			"lang", d.of("fr", "en"), "subject", d.of("Votre commande est confirmée", "Votre colis est parti", "Votre facture est disponible"), "sender", "no-reply@example.com")}
	case strings.HasPrefix(name, "web.clickstream"):
		return shape{list: "events", fields: obj("session", d.id("s"), "page", d.of(demoPaths...), "action", d.of("view", "click", "add_to_cart", "search"),
			"duration_ms", d.n(30000), "device", obj("type", d.of("mobile", "desktop", "tablet"), "browser", d.of("firefox", "chrome", "safari")),
			"visitor", d.id("v"), "referrer", d.of("direct", "search", "newsletter"), "country", d.of("FR", "BE", "CH")),
			item: func() any {
				return obj("page", d.of(demoPaths...), "ms", d.n(9000))
			}}
	case family == "audit":
		return shape{list: "changes", fields: obj("event_id", d.id("AUD"), "action", d.of("login", "update_profile", "change_password", "export", "delete_address"),
			"result", d.of("ok", "ok", "ok", "denied"), "actor", d.id("USR"), "context", obj("app", d.of("portal", "backoffice", "mobile"), "ip", fmt.Sprintf("192.0.2.%d", d.n(250))),
			"resource", d.id("RES"), "role", d.of("customer", "agent", "admin"), "duration_ms", d.n(900)),
			item: func() any {
				return obj("field", d.of("email", "phone", "address", "language", "consent"), "old", d.id("v"), "new", d.id("v"))
			}}
	case family == "cdc":
		parts := strings.SplitN(name+"..", ".", 4)
		id, status, amount := d.n(100_000), d.of("open", "pending", "closed"), d.money(2000)
		op := d.of("u", "u", "u", "u", "c")
		var before any
		if op == "u" {
			before = obj("id", id, "status", d.of("open", "pending"), "amount", amount)
		}
		return shape{into: "after", list: "history", fields: obj("op", op, "ts_ms", ts,
			"after", obj("id", id, "status", status, "amount", amount, "version", 1+d.n(9), "updated_by", d.of("batch", "portal", "api"), "site", d.city()),
			"source", obj("db", parts[1], "table", parts[2], "lsn", 4_000_000+offset), "before", before),
			item: func() any {
				return obj("status", d.of("open", "pending", "closed"), "by", d.of("batch", "portal", "api"), "min_ago", d.n(5000))
			}}
	case family == "metrics":
		return shape{list: "samples", fields: obj("metric", d.of("orders_count", "revenue_eur", "basket_avg", "error_ratio"), "value", d.money(10000),
			"window", "1h", "dimensions", obj("region", d.of("eu", "us", "ap"), "channel", d.of("web", "app", "store")),
			"count", d.n(5000), "min", d.money(10), "max", d.money(900), "unit", d.of("count", "eur", "ratio")),
			item: func() any { return obj("minute", d.n(60), "value", d.money(500)) }}
	case family == "heartbeats":
		return shape{fields: obj("from", "par1", "to", "ams1", "ts_ms", ts)}
	case family == "crm":
		return shape{list: "contacts", fields: obj("account_id", d.id("ACC"), "company", d.of("Atelier Mistral", "Comptoir Loire", "Maison Cormoran", "Fonderie Alizé"),
			"segment", d.of("pme", "eti", "grand_compte"), "annual_eur", d.money(90000), "owner", obj("team", d.of("nord", "sud", "ouest"), "id", d.id("REP")),
			"city", d.city(), "stage", d.of("prospect", "client", "renewal"), "health", d.n(100)),
			item: func() any {
				return obj("role", d.of("achats", "technique", "finance"), "email", d.mail())
			}}
	case family == "billing":
		return shape{list: "lines", fields: obj("invoice_id", d.id("INV"), "status", d.of("issued", "paid", "overdue"), "total", d.money(4000), "vat", d.money(800),
			"customer_id", d.id("CUS"), "period", obj("month", 1+d.n(12), "year", 2026), "currency", "EUR", "due_days", d.of("15", "30", "45")),
			item: func() any {
				return obj("label", d.of("Abonnement", "Consommation", "Assistance", "Remise"), "qty", 1+d.n(12), "amount", d.money(300))
			}}
	}
	return shape{list: "details", fields: obj("id", d.id("EVT"), "status", d.of("new", "done", "failed", "done"), "kind", d.of("create", "update", "delete"),
		"duration_ms", d.n(5000), "context", obj("region", d.of("eu", "us", "ap"), "attempt", 1+d.n(3)), "version", 1+d.n(5), "priority", d.of("low", "normal", "high")),
		item: func() any {
			return obj("name", d.of("step", "check", "load", "publish"), "ms", d.n(800))
		}}
}

var demoPaths = []string{"/", "/catalog", "/product", "/cart", "/checkout", "/help"}

// userAction is a journal of what people did: each action has its own fields, so that no shape holds most of the messages.
func userAction(at time.Time, d *draw) shape {
	of := func(action string, list string, item func() any, pairs ...any) shape {
		head := obj("event_id", d.id("AUD"), "action", action, "actor", d.id("USR"))
		return shape{fields: append(head, obj(pairs...)...), list: list, item: item}
	}
	ip := func() string { return fmt.Sprintf("192.0.2.%d", d.n(250)) }
	switch d.n(10) {
	case 0:
		return of("login", "factors", func() any {
			return obj("kind", d.of("password", "totp", "passkey", "sms"), "ok", d.n(9) > 0, "ms", d.n(900))
		},
			"method", d.of("password", "sso", "passkey"), "device", obj("type", d.of("mobile", "desktop", "tablet"), "os", d.of("linux", "android", "ios"), "trusted", d.n(2) == 0),
			"position", obj("city", d.city(), "country", "FR", "ip", ip()))
	case 1:
		return of("profile.update", "changes", func() any {
			return obj("field", d.of("email", "phone", "address", "language"), "before", d.id("v"), "after", d.id("v"))
		}, "before", obj("email", d.mail(), "city", d.city(), "newsletter", d.n(2) == 0), "after", obj("email", d.mail(), "city", d.city(), "newsletter", d.n(2) == 0))
	case 2:
		return of("data.export", "columns", func() any {
			return obj("name", d.of("order_id", "total", "email", "city", "created_at"), "masked", d.n(3) == 0)
		},
			"format", d.of("csv", "json", "xlsx"), "filters", obj("from", at.AddDate(0, -1, 0).Format(time.DateOnly), "status", []string{d.of(orderStatus...), d.of(orderStatus...)}), "rows", d.n(100000), "file_bytes", d.n(9_000_000))
	case 3:
		return of("access.denied", "trace", func() any {
			return obj("rule", d.of("role", "network", "hours", "quota"), "result", d.of("pass", "pass", "fail"), "us", d.n(400))
		}, "rule", d.of("admin-only", "office-network", "four-eyes"), "reason", d.of("missing role", "unknown network", "outside opening hours"), "resource", obj("type", "invoice", "id", d.id("INV")))
	case 4:
		return of("api.call", "upstream", func() any {
			return obj("service", d.of("billing", "orders", "search", "mailer"), "status", 200+d.n(2)*4, "ms", d.n(300))
		}, "route", d.of("GET /v2/orders/{id}", "POST /v2/refunds", "PATCH /v2/customers/{id}"), "headers", obj("user-agent", d.of("portal/4.2", "mobile/9.0", "curl/8.5"), "x-request-id", d.id("req"), "accept-language", d.of("fr-FR", "en-GB")),
			"status", 200+d.n(4)*100+d.n(2), "duration_ms", d.n(2500))
	case 5:
		return of("consent.change", "purposes", func() any {
			return obj("purpose", d.of("marketing", "analytics", "partners", "profiling"), "granted", d.n(2) == 0, "version", 1+d.n(5))
		}, "channel", d.of("banner", "account", "support"), "legal_basis", d.of("consent", "contract"), "expires", at.AddDate(1, 0, 0).Format(time.DateOnly))
	case 6:
		return of("order.refund", "lines", func() any { return obj("sku", d.id("SKU"), "qty", 1+d.n(3), "amount", d.money(80)) },
			"order_id", d.id("ORD"), "amount", d.money(500), "currency", "EUR", "approved_by", obj("id", d.id("USR"), "role", d.of("agent", "lead")), "note", nil)
	case 7:
		return of("role.change", "grants", func() any {
			return obj("scope", d.of("orders", "invoices", "customers", "settings"), "rights", []string{"read", d.of("write", "export", "delete")})
		}, "target", d.id("USR"), "added", []string{d.of("agent", "admin", "auditor")}, "removed", []string{}, "ticket", d.id("SUP"))
	case 8:
		return of("password.reset", "attempts", func() any { return obj("at_s", d.n(600), "ip", ip(), "ok", d.n(4) > 0) },
			"via", d.of("email", "sms"), "link", obj("sent_to", d.mail(), "ttl_s", 900, "used", d.n(5) > 0))
	}
	return of("session.end", "pages", func() any { return obj("path", d.of(demoPaths...), "seconds", d.n(600)) },
		"cause", d.of("logout", "timeout", "revoked"), "duration_s", d.n(14400), "requests", d.n(900))
}

// valueOf writes the value of a message: avg is the average size of a message of the topic, key included, and each
// message is within 40 % of it, as far as the fields allow.
func valueOf(topic string, h uint64, offset int64, at time.Time, keyLen int, avg int64) []byte {
	d := draw(h)
	target := min(int(float64(avg)*(0.6+float64(d.n(1001))*0.0008)), maxValue) - keyLen
	mean := min(int(avg), maxValue) - keyLen
	s := shapeOf(topic, offset, at, &d)
	size := func(v any) int { b, _ := json.Marshal(v); return len(b) }
	// The fields of a topic follow its average alone: its messages all have the same ones.
	for len(s.fields) > 2 && size(s.fields) > mean*9/10 {
		s.fields = s.fields[:len(s.fields)-1]
	}
	if s.odd != "" && h%40 == 0 {
		for i, f := range s.fields {
			if f.name == s.odd {
				s.fields = append(s.fields[:i:i], s.fields[i+1:]...)
				break
			}
		}
	}
	if s.item != nil {
		at := slices.IndexFunc(s.fields, func(f field) bool { return f.name == s.into }) // -1: the value itself
		first := s.item()
		n := size(s.fields) + len(s.list) + 4 + size(first)
		if n <= mean*11/10 {
			items := []any{first}
			for {
				next := s.item()
				add := size(next) + 1
				if s.text {
					add -= 3 // the quotes and the comma of a sentence are not written
				}
				if n+add/2 > target {
					break
				}
				items, n = append(items, next), n+add
			}
			grown := field{s.list, items}
			if s.text {
				var b strings.Builder
				for _, it := range items {
					b.WriteString(it.(string))
				}
				grown.v = strings.TrimSpace(b.String())
			}
			if at < 0 {
				s.fields = append(s.fields, grown)
			} else {
				s.fields[at].v = append(s.fields[at].v.(object), grown)
			}
		}
	}
	b, _ := json.Marshal(s.fields)
	return b
}
