package security

// The levels at which Kafka looks for a quota, in the order of its precedence (Kafka 3.9 documentation, "Quota
// Configuration": "the order of precedence ... is /config/users/<user>/clients/<client-id>, /config/users/<user>/clients/<default>,
// /config/users/<user>, /config/users/<default>/clients/<client-id>, /config/users/<default>/clients/<default>,
// /config/users/<default>, /config/clients/<client-id>, /config/clients/<default>"). The first level that sets a limit wins,
// limit by limit: a level that sets producer_byte_rate only says nothing of consumer_byte_rate.
const (
	LevelUserClient               = "user_client"
	LevelUserClientDefault        = "user_client_default"
	LevelUser                     = "user"
	LevelUserDefaultClient        = "user_default_client"
	LevelUserDefaultClientDefault = "user_default_client_default"
	LevelUserDefault              = "user_default"
	LevelClient                   = "client"
	LevelClientDefault            = "client_default"
)

// QuotaValue is the limit that applies, with where it comes from: Level is the entry of the precedence that set it and Entity
// that entry as the cluster holds it; Default says that the entry is a default (the user is <default>, or there is no user and
// the client is <default>), not a value set for this account or this client.
type QuotaValue struct {
	Value   float64       `json:"value"`
	Level   string        `json:"level"`
	Entity  []QuotaEntity `json:"entity"`
	Default bool          `json:"default"`
}

// quotaLevel is one rung of the precedence: what the entry names for the user and for the client. A part is absent (""
// with has false), a name, or the default (the entity with an empty name).
type quotaLevel struct {
	name        string
	user        part
	client      part
	defaultOnly bool // the entry is a default for the subject asked
}

type part int

const (
	absent part = iota
	named
	dflt
)

var quotaLevels = []quotaLevel{
	{LevelUserClient, named, named, false},
	{LevelUserClientDefault, named, dflt, false},
	{LevelUser, named, absent, false},
	{LevelUserDefaultClient, dflt, named, true},
	{LevelUserDefaultClientDefault, dflt, dflt, true},
	{LevelUserDefault, dflt, absent, true},
	{LevelClient, absent, named, false},
	{LevelClientDefault, absent, dflt, true},
}

// EffectiveQuotas gives, for each limit that applies to the user, the value that Kafka retains and where it comes from.
// client is the client-id of the connection; nil asks for what applies whatever the client-id (the entries that name a
// client-id are then left out, and so are the entries of <default> client that a named client would not escape: those count,
// since they apply to every client of the user). Quotas on an IP address are another matter and never count.
func EffectiveQuotas(quotas []Quota, user string, client *string) map[string]QuotaValue {
	out := map[string]QuotaValue{}
	for _, lv := range quotaLevels {
		if lv.client == named && client == nil {
			continue
		}
		for _, q := range quotas {
			if !lv.matches(q.Entity, user, client) {
				continue
			}
			for key, v := range q.Values {
				if _, done := out[key]; !done {
					out[key] = QuotaValue{Value: v, Level: lv.name, Entity: q.Entity, Default: lv.defaultOnly}
				}
			}
		}
	}
	return out
}

// matches says whether an entity is exactly the entry of this level for this user and client.
func (lv quotaLevel) matches(entity []QuotaEntity, user string, client *string) bool {
	var gotUser, gotClient part
	var userName, clientName string
	for _, e := range entity {
		p := named
		if e.Name == "" {
			p = dflt
		}
		switch e.Type {
		case QuotaUser:
			gotUser, userName = p, e.Name
		case QuotaClientID:
			gotClient, clientName = p, e.Name
		default:
			return false // an address: not a quota of an account
		}
	}
	if gotUser != lv.user || gotClient != lv.client {
		return false
	}
	return (lv.user != named || userName == user) && (lv.client != named || client != nil && clientName == *client)
}
