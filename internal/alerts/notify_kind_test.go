package alerts

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// The form and the cap of a channel are in force after SetNotify; a channel with no setting is generic and uncapped.
func TestSetNotifyHoldsTheKindAndTheCap(t *testing.T) {
	e := New(config.Alerts{}, nil, clock.NewManual(time.Now()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.SetNotify(config.AlertNotify{Channels: []config.NotifyChannel{
		{Channel: "webhook", Type: "template", Template: `{"a":1}`, MaxPerHour: 20},
		{Channel: "team:a:webhook"},
	}})
	if k, tpl, n := e.ChannelKind("webhook"); k != "template" || tpl != `{"a":1}` || n != 20 {
		t.Errorf("%s %s %d", k, tpl, n)
	}
	if k, tpl, n := e.ChannelKind("team:a:webhook"); k != "generic" || tpl != "" || n != 0 {
		t.Errorf("a channel with no type: %s %s %d", k, tpl, n)
	}
	if k, _, n := e.ChannelKind("mail"); k != "generic" || n != 0 {
		t.Errorf("no setting: %s %d", k, n)
	}
	if min, rem := e.ChannelSetting("webhook"); min != "info" || rem != 0 {
		t.Errorf("the old reading changed: %s %s", min, rem)
	}
}
