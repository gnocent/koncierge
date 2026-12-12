package source

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/kafkaclient"
)

// A broker that is stopped answers franz-go with a refused connection: the error of its reading is told as BrokerDown, which the
// verdicts of "ready to restart?" know as a stop. Any other failure of the broker stays a reading that went wrong.
func TestARealStoppedBrokerIsTold(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.RequestRetries(0), kgo.RetryTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, derr := cl.Request(ctx, kmsg.NewPtrApiVersionsRequest())
	if derr == nil {
		t.Fatal("nothing listens: the request must fail")
	}
	if !Unreachable(derr) {
		t.Fatalf("a refused connection is not told as unreachable: %v", derr)
	}
	host, port, _ := net.SplitHostPort(addr)
	_ = host
	brokers := []Broker{{ID: 2, Host: "h", Port: 9092}}
	_, _, errs := reduceLogDirs([]kafkaclient.LogDir{{Broker: 2, Err: derr}}, brokers...)
	if len(errs) != 1 || !IsBrokerDown(errs[0], 2) || IsBrokerDown(errs[0], 3) {
		t.Fatalf("the stop is not told as the readers know it (%s): %v", port, errs)
	}
	_, _, other := reduceLogDirs([]kafkaclient.LogDir{{Broker: 2, Err: context.Canceled}}, brokers...)
	if len(other) != 1 || IsBrokerDown(other[0], 2) {
		t.Fatalf("another failure is taken for a stop: %v", other)
	}
}

// The reading of the broker configurations tells a refused connection as a stop too, and another failure as a refusal.
func TestConfigReadErrorsTellAStop(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cl, err := kgo.NewClient(kgo.SeedBrokers(addr), kgo.RequestRetries(0), kgo.RetryTimeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	_, derr := cl.Request(context.Background(), kmsg.NewPtrApiVersionsRequest())
	if derr == nil || !Unreachable(derr) {
		t.Fatalf("a refused connection is expected: %v", derr)
	}
	brokers := []Broker{{ID: 2, Host: "h", Port: 9092}, {ID: 3, Host: "g", Port: 9092}}
	errs := configReadErrors(map[string]error{"2": derr, "3": context.Canceled}, brokers)
	if len(errs) != 2 || !IsBrokerDown(errs[0], 2) || IsBrokerDown(errs[1], 3) {
		t.Fatalf("%v", errs)
	}
}
