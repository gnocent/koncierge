package source

import (
	"errors"
	"fmt"
	"net"
	"strings"
)

// brokerDownFormat is the one text of Topology.Errors for a broker that is down: the producer (BrokerDown) and the
// reader (IsBrokerDown) share it, so that a reading that fails for another cause is never taken for a stop.
const brokerDownFormat = "broker %d (%s:%d) is not available"

// BrokerDown is the error of a reading for a broker that does not answer.
func BrokerDown(id int32, host string, port int32) string {
	return fmt.Sprintf(brokerDownFormat, id, host, port)
}

// IsBrokerDown says whether an error of Topology.Errors is BrokerDown's, for this broker.
func IsBrokerDown(e string, id int32) bool {
	return strings.HasPrefix(e, fmt.Sprintf("broker %d (", id)) && strings.HasSuffix(e, ") is not available")
}

// Unreachable says whether err is the failure of a connection that was not made to a broker (franz-go wraps the dial's
// *net.OpError): a stop, not an answer of Kafka and not a reading that went wrong.
func Unreachable(err error) bool {
	var oe *net.OpError
	return errors.As(err, &oe) && oe.Op == "dial"
}
