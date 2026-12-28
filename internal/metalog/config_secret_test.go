package metalog_test

import (
	"testing"

	"koncierge/internal/metalog"
	"koncierge/internal/metalog/metalogtest"
)

// The log does not say which settings are sensitive: the value of a name that holds a secret is emptied as it is read.
func TestASecretOfTheLogIsNeverKept(t *testing.T) {
	w := "witness-secret"
	for key, kept := range map[string]bool{
		"ssl.keystore.password": false, "listener.name.x.scram-sha-256.sasl.jaas.config": false, "ssl.keystore.key": false,
		"ssl.keystore.certificate.chain": false, "ssl.truststore.certificates": true, "delegation.token.secret.key": false,
		"log.retention.ms": true,
	} {
		var counts metalog.Counts
		var got []metalog.Change
		if _, err := metalog.Decode(metalogtest.Batch(0, 1, 0, metalogtest.ConfigRecord(4, "1", key, &w)), &counts, func(c metalog.Change) { got = append(got, c) }); err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ConfigValue == nil || (*got[0].ConfigValue == w) != kept {
			t.Errorf("%s: %+v", key, got)
		}
	}
}
