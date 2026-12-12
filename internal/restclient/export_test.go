package restclient

import "time"

// SetCertSeenEvery changes how rarely an address is noted by OnCert, and gives the function that puts it back.
func SetCertSeenEvery(d time.Duration) (restore func()) {
	was := certSeenEvery
	certSeenEvery = d
	return func() { certSeenEvery = was }
}
