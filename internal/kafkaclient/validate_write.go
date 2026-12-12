package kafkaclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
)

// What a ValidateOnly try says. Every function below returns nil when Kafka accepts the write
// (nothing is written), a *Refusal that is not Uncertain() when Kafka refuses it for good (the
// code and the text of the broker are kept), and any other error when the try could not judge:
// a passing code (NOT_CONTROLLER, throttling, timeout), a cut, a silent broker, a broker that
// does not know the flag. A try that could not judge is never a refusal.

// ErrValidateUnknown says that the broker does not know ValidateOnly for this request: it was
// not sent, since a version without the flag would make the write for real.
var ErrValidateUnknown = errors.New("the broker does not know ValidateOnly for this request")

// ErrNoVerdict says that the answer carried no entry for the try: a broker that says nothing has not accepted the write.
var ErrNoVerdict = errors.New("the broker answered the try without a verdict")

// RefusedForGood says whether a verdict of the functions of this file is a refusal of Kafka
// (and gives it) rather than a failure to judge.
func RefusedForGood(err error) (*Refusal, bool) {
	var r *Refusal
	if errors.As(err, &r) && !r.Uncertain() {
		return r, true
	}
	return nil, false
}

// classify turns a code of a ValidateOnly answer into its verdict.
func classify(code int16, text *string) error {
	r := NewRefusal(code, text)
	if r == nil {
		return nil
	}
	return r
}

// validateMinVersion is the first version of a request that carries ValidateOnly.
var validateMinVersion = map[int16]int16{
	kmsg.CreateTopics.Int16():            1,
	kmsg.CreatePartitions.Int16():        0,
	kmsg.IncrementalAlterConfigs.Int16(): 0,
	kmsg.AlterClientQuotas.Int16():       0,
}

// knowsValidateOnly asks the broker which versions it knows of the request, and says whether
// one of them carries ValidateOnly. Without it, franz-go would encode the request without the
// flag and the broker would do the write.
func (c *Client) knowsValidateOnly(ctx context.Context, id int32, key int16) error {
	req := kmsg.NewPtrApiVersionsRequest()
	req.ClientSoftwareName, req.ClientSoftwareVersion = "koncierge", "unknown"
	resp, err := c.cl.Broker(int(id)).Request(ctx, req)
	if err != nil {
		return err
	}
	av := resp.(*kmsg.ApiVersionsResponse)
	if e := kerr.ErrorForCode(av.ErrorCode); e != nil {
		return e
	}
	for _, k := range av.ApiKeys {
		if k.ApiKey == key {
			if k.MaxVersion >= validateMinVersion[key] {
				return nil
			}
			break
		}
	}
	return ErrValidateUnknown
}

// controllerID reads the controller from a Metadata without topics.
func (c *Client) controllerID(ctx context.Context) (int32, error) {
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = []kmsg.MetadataRequestTopic{}
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return 0, err
	}
	if resp.ControllerID < 0 {
		return 0, errors.New("the controller is not known")
	}
	return resp.ControllerID, nil
}

// onController sends the request once, to the controller, with ValidateOnly known: franz-go
// does not retry a request sent to a broker, and Client.Request would on a cut and on
// NOT_CONTROLLER, which a try that spends the quota of mutations must not do.
func (c *Client) onController(ctx context.Context, req kmsg.Request) (kmsg.Response, error) {
	ctx, cancel := withStep(ctx)
	defer cancel()
	id, err := c.controllerID(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.knowsValidateOnly(ctx, id, req.Key()); err != nil {
		return nil, err
	}
	return c.cl.Broker(int(id)).Request(ctx, req)
}

// ValidateCreateTopic tries the creation of a topic, with the policy of the cluster. One request.
func (c *Client) ValidateCreateTopic(ctx context.Context, name string, partitions int32, replication int16, config map[string]*string) error {
	req := kmsg.NewPtrCreateTopicsRequest()
	req.ValidateOnly = true
	t := kmsg.NewCreateTopicsRequestTopic()
	t.Topic, t.NumPartitions, t.ReplicationFactor = name, partitions, replication
	for k, v := range config {
		cfg := kmsg.NewCreateTopicsRequestTopicConfig()
		cfg.Name, cfg.Value = k, v
		t.Configs = append(t.Configs, cfg)
	}
	req.Topics = append(req.Topics, t)
	resp, err := c.onController(ctx, req)
	if err != nil {
		return err
	}
	entries := resp.(*kmsg.CreateTopicsResponse).Topics
	if len(entries) == 0 {
		return ErrNoVerdict
	}
	for _, r := range entries {
		if err := classify(r.ErrorCode, r.ErrorMessage); err != nil {
			return err
		}
	}
	return nil
}

// ValidateAddPartitions tries to bring a topic to total partitions: Kafka judges the count and
// the brokers, no policy. One request.
func (c *Client) ValidateAddPartitions(ctx context.Context, name string, total int) error {
	req := kmsg.NewPtrCreatePartitionsRequest()
	req.ValidateOnly = true
	t := kmsg.NewCreatePartitionsRequestTopic()
	t.Topic, t.Count = name, int32(total)
	req.Topics = append(req.Topics, t)
	resp, err := c.onController(ctx, req)
	if err != nil {
		return err
	}
	entries := resp.(*kmsg.CreatePartitionsResponse).Topics
	if len(entries) == 0 {
		return ErrNoVerdict
	}
	for _, r := range entries {
		if err := classify(r.ErrorCode, r.ErrorMessage); err != nil {
			return err
		}
	}
	return nil
}

// ValidateAlterTopicConfig tries to set (a value) and remove (nil) keys of a topic.
func (c *Client) ValidateAlterTopicConfig(ctx context.Context, name string, config map[string]*string) error {
	req := kmsg.NewPtrIncrementalAlterConfigsRequest()
	req.ValidateOnly = true
	res := kmsg.NewIncrementalAlterConfigsRequestResource()
	res.ResourceType, res.ResourceName = kmsg.ConfigResourceTypeTopic, name
	for k, v := range config {
		cfg := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
		cfg.Name, cfg.Value, cfg.Op = k, v, kmsg.IncrementalAlterConfigOpSet
		if v == nil {
			cfg.Op = kmsg.IncrementalAlterConfigOpDelete
		}
		res.Configs = append(res.Configs, cfg)
	}
	req.Resources = append(req.Resources, res)
	resp, err := c.onController(ctx, req)
	if err != nil {
		return err
	}
	entries := resp.(*kmsg.IncrementalAlterConfigsResponse).Resources
	if len(entries) == 0 {
		return ErrNoVerdict
	}
	for _, r := range entries {
		if err := classify(r.ErrorCode, r.ErrorMessage); err != nil {
			return err
		}
	}
	return nil
}

// ValidateQuota tries to set (values) and remove (remove) limits of an entity.
func (c *Client) ValidateQuota(ctx context.Context, entity []security.QuotaEntity, values map[string]float64, remove []string) error {
	e := kmsg.NewAlterClientQuotasRequestEntry()
	for _, part := range entity {
		p := kmsg.NewAlterClientQuotasRequestEntryEntity()
		p.Type = part.Type
		if part.Name != "" {
			name := part.Name
			p.Name = &name
		}
		e.Entity = append(e.Entity, p)
	}
	for k, v := range values {
		op := kmsg.NewAlterClientQuotasRequestEntryOp()
		op.Key, op.Value = k, v
		e.Ops = append(e.Ops, op)
	}
	for _, k := range remove {
		op := kmsg.NewAlterClientQuotasRequestEntryOp()
		op.Key, op.Remove = k, true
		e.Ops = append(e.Ops, op)
	}
	req := kmsg.NewPtrAlterClientQuotasRequest()
	req.ValidateOnly = true
	req.Entries = append(req.Entries, e)
	resp, err := c.onController(ctx, req)
	if err != nil {
		return err
	}
	entries := resp.(*kmsg.AlterClientQuotasResponse).Entries
	if len(entries) == 0 {
		return ErrNoVerdict
	}
	for _, r := range entries {
		if err := classify(r.ErrorCode, r.ErrorMessage); err != nil {
			return fmt.Errorf("validate client quota: %w", err)
		}
	}
	return nil
}
