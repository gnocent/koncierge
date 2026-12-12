package security

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
)

// SCRAMSecret is what a cluster keeps of a SCRAM password: its salt and the salted
// password (RFC 5802 Hi), for a mechanism and a number of iterations. It is a secret,
// not a mere digest: a client can sign in with the salted password alone. It is kept
// only while a request waits for its approval, and is in no answer and no trail.
type SCRAMSecret struct {
	Mechanism      string `json:"mechanism"`
	Iterations     int32  `json:"iterations"`
	Salt           []byte `json:"salt"`
	SaltedPassword []byte `json:"salted_password"`
}

// DeriveSCRAM salts a password as Kafka does for its credentials: a random salt of 24
// bytes and PBKDF2 over the hash of the mechanism (SCRAM-SHA-256 or SCRAM-SHA-512).
func DeriveSCRAM(mechanism, password string, iterations int32) (SCRAMSecret, error) {
	s := SCRAMSecret{Mechanism: mechanism, Iterations: iterations, Salt: make([]byte, 24)}
	if _, err := rand.Read(s.Salt); err != nil {
		return SCRAMSecret{}, err
	}
	var err error
	switch mechanism {
	case "SCRAM-SHA-256":
		s.SaltedPassword, err = pbkdf2.Key(sha256.New, password, s.Salt, int(iterations), sha256.Size)
	case "SCRAM-SHA-512":
		s.SaltedPassword, err = pbkdf2.Key(sha512.New, password, s.Salt, int(iterations), sha512.Size)
	default:
		err = fmt.Errorf("unknown SCRAM mechanism %q", mechanism)
	}
	if err != nil {
		return SCRAMSecret{}, err
	}
	return s, nil
}
