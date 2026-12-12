package kafkaclient

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
)

func featuresClient(t *testing.T, v *kversion.Versions) (*kfake.Cluster, *Client) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.MaxVersions(v))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return fc, cl
}

// A 4.4 cluster tells its six finalized features and the name of its metadata version.
func TestFeaturesOfAKafka44Cluster(t *testing.T) {
	t.Parallel()
	_, cl := featuresClient(t, kversion.V4_4_0())
	f, err := cl.Features(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int16{
		"metadata.version": 33, "eligible.leader.replicas.version": 1, "group.version": 1,
		"share.version": 2, "streams.version": 1, "transaction.version": 2,
	} {
		if got := f.Level(name); got != want {
			t.Errorf("%s at %d, want %d", name, got, want)
		}
	}
	if f.MetadataVersion != "4.4-IV2" {
		t.Errorf("metadata version %q, want 4.4-IV2", f.MetadataVersion)
	}
	if !f.AtLeast("eligible.leader.replicas.version", 1) || f.AtLeast("eligible.leader.replicas.version", 2) {
		t.Errorf("AtLeast: %+v", f.Levels)
	}
}

// A 3.9 cluster has no feature but metadata.version: what it does not list is at level 0, and
// nothing that a feature allows is assumed.
func TestFeaturesOfAKafka39ClusterAreTheMetadataVersionAlone(t *testing.T) {
	t.Parallel()
	_, cl := featuresClient(t, kversion.V3_9_0())
	f, err := cl.Features(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f.Level("metadata.version") != 21 || f.MetadataVersion != "3.9-IV0" {
		t.Errorf("metadata version %d %q, want 21 3.9-IV0", f.Level("metadata.version"), f.MetadataVersion)
	}
	for _, name := range []string{"eligible.leader.replicas.version", "group.version", "share.version", "streams.version", "transaction.version"} {
		if f.Level(name) != 0 || f.AtLeast(name, 1) {
			t.Errorf("%s at %d on a 3.9 cluster", name, f.Level(name))
		}
	}
}

// What the brokers answered at the bench: a feature that is not listed is at 0 (kraft.version at
// level 0 is never listed), a metadata.version that no table holds keeps its number alone, and an
// error code is an error.
func TestFeaturesOfWhatBrokersAnswer(t *testing.T) {
	t.Parallel()
	answer := func(levels map[string]int16) *kmsg.ApiVersionsResponse {
		av := kmsg.NewPtrApiVersionsResponse()
		av.Version = 5
		for name, lvl := range levels {
			ff := kmsg.NewApiVersionsResponseFinalizedFeature()
			ff.Name, ff.MinVersionLevel, ff.MaxVersionLevel = name, lvl, lvl
			av.FinalizedFeatures = append(av.FinalizedFeatures, ff)
		}
		return av
	}
	f, err := featuresOf(answer(map[string]int16{
		"metadata.version": 33, "eligible.leader.replicas.version": 1, "group.version": 1,
		"share.version": 2, "streams.version": 1, "transaction.version": 2,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if f.Level("kraft.version") != 0 || f.AtLeast("kraft.version", 1) {
		t.Errorf("kraft.version, not listed, at %d", f.Level("kraft.version"))
	}
	f, err = featuresOf(answer(map[string]int16{"metadata.version": 99}))
	if err != nil || f.Level("metadata.version") != 99 || f.MetadataVersion != "" {
		t.Errorf("a level that no table holds: %+v, %v", f, err)
	}
	if f, err = featuresOf(answer(nil)); err != nil || len(f.Levels) != 0 {
		t.Errorf("no finalized feature: %+v, %v", f, err)
	}
	bad := answer(nil)
	bad.ErrorCode = 35 // UNSUPPORTED_VERSION
	if _, err = featuresOf(bad); err == nil {
		t.Error("an error code of the broker is no error")
	}
	var unread *Features
	if unread.Level("group.version") != 0 || unread.AtLeast("group.version", 1) {
		t.Error("features never read must allow nothing")
	}
}

// The names of the table are those of kafka-features version-mapping of Kafka 4.4.0.
func TestTheMetadataVersionsOfTheTableAreNamedByTheirLevel(t *testing.T) {
	t.Parallel()
	for level, want := range map[int16]string{15: "3.7-IV0", 19: "3.7-IV4", 20: "3.8-IV0", 21: "3.9-IV0", 25: "4.0-IV3", 33: "4.4-IV2"} {
		if got := metadataVersionName(level); got != want {
			t.Errorf("level %d named %q, want %q", level, got, want)
		}
	}
	for _, level := range []int16{0, 14, 34} {
		if got := metadataVersionName(level); got != "" {
			t.Errorf("level %d named %q: not in the table", level, got)
		}
	}
}

// A cluster that says nothing is an error that ends with the delay of the caller, not a reading
// of zero features.
func TestFeaturesOfASilentClusterIsAnError(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	if _, err := cl.Features(context.Background()); err != nil {
		t.Fatal(err)
	}
	fc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	f, err := cl.Features(ctx)
	if err == nil || f != nil {
		t.Fatalf("a stopped cluster gave %+v, %v", f, err)
	}
	if !strings.Contains(err.Error(), "api versions") {
		t.Errorf("error %q does not say what failed", err)
	}
}
