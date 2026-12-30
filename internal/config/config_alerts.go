package config

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/rules"
)

// Alerts says when and where the problems of the clusters are notified.
type Alerts struct {
	// MinDuration is how long a problem lasts before it is notified, and how
	// long it must be gone before its end is, 2m by default.
	MinDuration time.Duration `yaml:"min_duration"`
	// Exclude lists the kinds of problem never notified; no_reader,
	// disk_imbalance, collection_partial, leaders_not_preferred, members_unbalanced, leadership_away, eager_rebalances, group_member_lagging and
	// group_late by default, which say what to look at, not what broke.
	Exclude []string `yaml:"exclude"`
	// SaturationDays is the delay under which a disk that the trend of its last days fills is a
	// problem (disk_saturation, host_disk_saturation), 7 days by default; 0 turns the whole
	// projection off.
	SaturationDays *int `yaml:"saturation_days"`
	// DiskTarget is the share of its fullest log directory above which a broker's disk is a problem (disk_full), 85 % by
	// default, in force without a restart.
	DiskTargets DiskTarget `yaml:"disk_target"`
	// AbandonedDays is how long a group that nobody reads must stand still before it no longer weighs
	// on the color of its family (it stays listed), 3 days by default; 0 never sets a group aside.
	AbandonedDays *int `yaml:"abandoned_days"`
	// Rules are thresholds of the operators on the normalized metrics (internal/rules): each
	// one that holds for its duration is a problem of the kind rule_crossed.
	Rules []rules.Spec `yaml:"rules"`
	// Shipped is where the problems that Koncierge recognises are not followed, when it differs from
	// their default (rules.ShippedCatalog).
	Shipped []ShippedSetting `yaml:"shipped"`
	// Procedures are the links of the team to what it does about a problem (a wiki, the channel of the on-call), shown under "what
	// to do" of the problems of their kind (every problem when the kind is empty). In the settings, in force without a restart.
	Procedures     []Procedure    `yaml:"procedures"`
	Events         []EventRule    `yaml:"events"` // one notification, once, when an event of the journal matches
	ProducerSilent ProducerSilent `yaml:"producer_silent"`
	// Partitioning are the thresholds that judge the number of partitions of a topic, for every cluster.
	Partitioning Partitioning `yaml:"partitioning"`
	// FutureTimestamp is how far ahead of the reading a largest timestamp is a message in the future (problem future_timestamp).
	FutureTimestamp FutureTimestamp `yaml:"future_timestamp"`
	Certificates    Certificates    `yaml:"certificates"`
	Webhook         AlertWebhook    `yaml:"webhook"`
	Mail            AlertMail       `yaml:"mail"`
	// Notify is how the channels notify: the base of the links, and for each channel the least severity
	// it hears and the interval of its reminders. In the settings, in force without a restart.
	Notify AlertNotify `yaml:"notify"`
}

// AlertNotify is alerts.notify.
type AlertNotify struct {
	// PublicURL is the address of Koncierge as the people who read a notification reach it, such as
	// https://koncierge.exemple.local, with no path: the links of the messages are made from it. Empty:
	// a message carries no link. It is never deduced from a request.
	PublicURL string `yaml:"public_url"`
	// Channels are the settings of the channels that have one: a channel that has none hears every
	// severity and sends no reminder.
	Channels []NotifyChannel `yaml:"channels"`
}

// NotifyChannel is the setting of one channel of the notifications.
type NotifyChannel struct {
	// Channel is webhook, mail, or team:<team>:webhook, team:<team>:mail.
	Channel string `yaml:"channel"`
	// MinSeverity is the least severity that the channel hears: info (all, the default), warn or severe. It holds
	// back the alerts, problems and rules of events alike; the requests of approval and their decisions always arrive.
	MinSeverity string `yaml:"min_severity"`
	// Reminder is the interval of the reminders of the alerts that nobody has taken: 0 for none (the
	// default), else 5m to 24h.
	Reminder Delay `yaml:"reminder"`
	// Type is the form of the message of a webhook channel: generic (the default), teams, mattermost or template.
	Type string `yaml:"type"`
	// Template is the body of a message of type template (JSON, with {{.Name}} variables); never exported.
	Template string `yaml:"template"`
	// MaxPerHour is the most messages that the channel sends in an hour of the clock, the severe alerts apart: 0 for no limit.
	MaxPerHour int `yaml:"max_per_hour"`
}

// MaxChannelPerHour is the upper bound of alerts.notify.channels[].max_per_hour.
const MaxChannelPerHour = 1000

// MaxTemplateBytes is the size limit of alerts.notify.channels[].template.
const MaxTemplateBytes = 16 << 10

// ChannelTypes are the values of alerts.notify.channels[].type.
var ChannelTypes = []string{"generic", "teams", "mattermost", "template"}

// The bounds of alerts.notify.channels[].reminder.
const (
	MinReminder = 5 * time.Minute
	MaxReminder = 24 * time.Hour
)

// A team name is anything that validateTeams lets through (spaces and colons inside, none around it, no
// control character): the kind is what follows the last colon.
var notifyChannelName = regexp.MustCompile(`^(webhook|mail|team:\S(?:[^\p{Cc}]*\S)?:(webhook|mail))$`)

// validateNotify checks alerts.notify.
func (n AlertNotify) validate() error {
	if u := n.PublicURL; u != "" {
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
			(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			return errors.New("alerts.notify.public_url: expected http:// or https:// and a host, with no path")
		}
	}
	seen := map[string]bool{}
	for i, ch := range n.Channels {
		where := fmt.Sprintf("alerts.notify.channels[%d]", i)
		if !notifyChannelName.MatchString(ch.Channel) {
			return fmt.Errorf("%s.channel: %q is not webhook, mail, team:<team>:webhook or team:<team>:mail", where, ch.Channel)
		}
		if seen[ch.Channel] {
			return fmt.Errorf("%s.channel: %q is set twice", where, ch.Channel)
		}
		seen[ch.Channel] = true
		switch ch.MinSeverity {
		case "", "info", "warn", "severe":
		default:
			return fmt.Errorf("%s.min_severity: %q is not info, warn or severe", where, ch.MinSeverity)
		}
		if d := time.Duration(ch.Reminder); d != 0 && (d < MinReminder || d > MaxReminder) {
			return fmt.Errorf("%s.reminder: %s is not 0 or between 5m and 24h", where, d)
		}
		if ch.MaxPerHour < 0 || ch.MaxPerHour > MaxChannelPerHour {
			return fmt.Errorf("%s.max_per_hour: %d is not between 0 and %d", where, ch.MaxPerHour, MaxChannelPerHour)
		}
		known := ch.Type == ""
		for _, t := range ChannelTypes {
			known = known || ch.Type == t
		}
		if !known {
			return fmt.Errorf("%s.type: %q is not generic, teams, mattermost or template", where, ch.Type)
		}
		if ch.Type != "" && ch.Type != "generic" && !strings.HasSuffix(ch.Channel, "webhook") {
			return fmt.Errorf("%s.type: only a webhook channel has a type", where)
		}
		if (ch.Type == "template") != (ch.Template != "") {
			return fmt.Errorf("%s.template: required with type template, and only then", where)
		}
		if len(ch.Template) > MaxTemplateBytes {
			return fmt.Errorf("%s.template: over %d bytes", where, MaxTemplateBytes)
		}
		if ch.Type == "template" {
			if _, err := ParseTemplate(ch.Template); err != nil {
				return fmt.Errorf("%s.template: %w", where, err)
			}
		}
	}
	return nil
}

// DefaultSaturationDays is the delay of alerts.saturation_days when the file says none.
const DefaultSaturationDays = 7

// Saturation is the delay in days under which a disk projected full is a problem, 0 for
// no projection at all.
func (a Alerts) Saturation() int {
	if a.SaturationDays == nil {
		return DefaultSaturationDays
	}
	return *a.SaturationDays
}

// DiskTarget is alerts.disk_target: the objective of filling of the disks, in percent, for every cluster and for some.
type DiskTarget struct {
	Default  int            `yaml:"default"`  // 0 when the file says none: DefaultDiskTarget
	Clusters map[string]int `yaml:"clusters"` // cluster name -> percent
}

// DefaultDiskTarget is the objective of filling of the disks when nothing says another.
const DefaultDiskTarget = 85

// Target is the objective of the cluster, in percent: its own, else the default, else 85.
func (t DiskTarget) Target(cluster string) int {
	if n, ok := t.Clusters[cluster]; ok && n != 0 {
		return n
	}
	if t.Default != 0 {
		return t.Default
	}
	return DefaultDiskTarget
}

// DiskTarget is the objective of filling of the disks of a cluster, in percent.
func (a Alerts) DiskTarget(cluster string) int { return a.DiskTargets.Target(cluster) }

// validDiskTarget says whether n is a value of the objective: 60 to 90 by 5.
func validDiskTarget(n int) bool { return n >= 60 && n <= 90 && n%5 == 0 }

func (c *Config) validateDiskTarget() error {
	t := c.Alerts.DiskTargets
	if t.Default != 0 && !validDiskTarget(t.Default) {
		return fmt.Errorf("alerts.disk_target.default %d: expected 60 to 90 by steps of 5", t.Default)
	}
	known := map[string]bool{}
	for _, cl := range c.Clusters {
		known[cl.ID] = true
	}
	for name, n := range t.Clusters {
		if !known[name] {
			return fmt.Errorf("alerts.disk_target.clusters.%s: no such cluster", name)
		}
		if !validDiskTarget(n) {
			return fmt.Errorf("alerts.disk_target.clusters.%s %d: expected 60 to 90 by steps of 5", name, n)
		}
	}
	return nil
}

// DefaultAbandonedDays is the delay of alerts.abandoned_days when the file says none: under the 7 days after which
// Kafka forgets the positions of an empty group (offsets.retention.minutes), so that the setting serves.
const DefaultAbandonedDays = 3

// Abandoned is the delay in days after which a stopped group is set aside, 0 for never.
func (a Alerts) Abandoned() int {
	if a.AbandonedDays == nil {
		return DefaultAbandonedDays
	}
	return *a.AbandonedDays
}

// AlertWebhook receives each notification as a JSON POST.
type AlertWebhook struct {
	URL string `yaml:"url"`
	// HeaderFiles are headers sent with each message, by name: the path of the file whose one line is the value (a token).
	// A global one is read at the start; that of a team, when the engine takes the team.
	HeaderFiles map[string]string `yaml:"header_files"`
	// Headers are the values read from HeaderFiles; never written in a file, never exported.
	Headers map[string]string `yaml:"-"`
}

// validate checks the names of the headers of a webhook, and that there is an address to send them to.
func (w AlertWebhook) validate(where string) error {
	if len(w.HeaderFiles) > 0 && w.URL == "" {
		return fmt.Errorf("%s.header_files: the url is required", where)
	}
	for _, name := range slices.Sorted(maps.Keys(w.HeaderFiles)) {
		switch {
		case !headerNamePattern.MatchString(name):
			return fmt.Errorf("%s.header_files: %q is not a header name", where, name)
		case slices.Contains([]string{"host", "content-length", "content-type"}, strings.ToLower(name)):
			return fmt.Errorf("%s.header_files: %s is set by Koncierge", where, name)
		case w.HeaderFiles[name] == "":
			return fmt.Errorf("%s.header_files[%s]: the file is required", where, name)
		}
	}
	return nil
}

// SameHeaders says whether two webhooks send to the same address with the same files of headers.
func (w AlertWebhook) SameHeaders(o AlertWebhook) bool {
	return w.URL == o.URL && maps.Equal(w.HeaderFiles, o.HeaderFiles)
}

// ReadHeaders reads the files of the headers of a webhook (where names it in an error).
func (w *AlertWebhook) ReadHeaders(where string) error {
	return w.readHeaders(where, func(what, file string, into *string) error {
		b, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		*into = strings.TrimRight(string(b), "\r\n")
		return nil
	})
}

// readHeaders reads the files of a webhook into Headers: one line, not empty.
func (w *AlertWebhook) readHeaders(where string, read func(what, file string, into *string) error) error {
	for _, name := range slices.Sorted(maps.Keys(w.HeaderFiles)) {
		what := fmt.Sprintf("%s.header_files[%s]", where, name)
		var value string
		if err := read(what, w.HeaderFiles[name], &value); err != nil {
			return err
		}
		if value == "" || strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("%s: expected one line", what)
		}
		if w.Headers == nil {
			w.Headers = map[string]string{}
		}
		w.Headers[name] = value
	}
	return nil
}

// AlertMail sends each notification through an SMTP relay.
type AlertMail struct {
	// Addr is host:port; empty disables the mail.
	Addr         string   `yaml:"addr"`
	From         string   `yaml:"from"`
	To           []string `yaml:"to"`
	Username     string   `yaml:"username"`
	Password     string   `yaml:"password"`
	PasswordFile string   `yaml:"password_file"`
	// RequireTLS refuses to give a mail to a relay that offers no STARTTLS: nothing is sent in clear. False by default, so that a
	// relay of the house without STARTTLS keeps its mails when Koncierge is updated.
	RequireTLS bool `yaml:"require_tls"`
	// CAFile is a PEM file whose authorities are trusted for the relay besides those of the system (a relay with a private authority).
	CAFile string `yaml:"ca_file"`
}

// Team owns the topics, the groups and the principals whose names match its
// patterns, on every cluster. The patterns are regular expressions, found
// anywhere in the name like those of the families (anchor them with ^ and $);
// a principal is matched as the brokers write it, User:alice. The first team
// that matches, in the order of the file, owns the object; the others do not.
// Its channels get the alerts that touch its topics and its groups, on top of
// the global ones.
type Team struct {
	Name       string       `yaml:"name"`
	Topics     []string     `yaml:"topics"`
	Groups     []string     `yaml:"groups"`
	Principals []string     `yaml:"principals"`
	Webhook    AlertWebhook `yaml:"webhook"`
	Mail       TeamMail     `yaml:"mail"`
}

// TeamMail lists who a team writes to; the relay is that of alerts.mail.
type TeamMail struct {
	To []string `yaml:"to"`
}

// MaxTeamName bounds the name of a team, in characters.
const MaxTeamName = 64

// validateTeams checks the teams: a name that tells them apart and that a
// filter can use ("-" means no team), patterns that compile, channels that can
// be written to.
func (c *Config) validateTeams() error {
	seen := map[string]bool{}
	for i, tm := range c.Teams {
		where := fmt.Sprintf("teams[%d]", i)
		switch name := tm.Name; {
		case name == "":
			return fmt.Errorf("%s.name is required", where)
		case name != strings.TrimSpace(name) || name == "-" || strings.ContainsFunc(name, unicode.IsControl):
			return fmt.Errorf("%s.name %q: no space around it, no control character, and not \"-\", which stands for no team", where, name)
		case utf8.RuneCountInString(name) > MaxTeamName:
			return fmt.Errorf("%s.name: at most %d characters", where, MaxTeamName)
		case seen[name]:
			return fmt.Errorf("%s.name %q: duplicate", where, name)
		}
		seen[tm.Name] = true
		if len(tm.Topics)+len(tm.Groups)+len(tm.Principals) == 0 {
			return fmt.Errorf("%s: topics, groups or principals is required", where)
		}
		for _, list := range []struct {
			name     string
			patterns []string
		}{{"topics", tm.Topics}, {"groups", tm.Groups}, {"principals", tm.Principals}} {
			for j, p := range list.patterns {
				if p == "" {
					return fmt.Errorf("%s.%s[%d]: a pattern cannot be empty, it would match everything", where, list.name, j)
				}
				if _, err := regexp.Compile(p); err != nil {
					return fmt.Errorf("%s.%s[%d]: %w", where, list.name, j, err)
				}
			}
		}
		if err := tm.Webhook.validate(where + ".webhook"); err != nil {
			return err
		}
		if u := tm.Webhook.URL; u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			return fmt.Errorf("%s.webhook.url: expected http:// or https://", where)
		}
		if len(tm.Mail.To) > 0 && c.Alerts.Mail.Addr == "" {
			return fmt.Errorf("%s.mail.to: the mail goes through the relay of alerts.mail, which is not configured", where)
		}
		for j, to := range tm.Mail.To {
			if strings.TrimSpace(to) == "" || strings.ContainsAny(to, "\r\n") {
				return fmt.Errorf("%s.mail.to[%d]: expected an address", where, j)
			}
		}
	}
	return nil
}

// validateRules checks the thresholds of the alerts: each one on its own (internal/rules), the
// names once, and the clusters they name.
func (c *Config) validateRules() error {
	compiled, err := rules.CompileAll(c.Alerts.Rules)
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, cl := range c.Clusters {
		ids[cl.ID] = true
	}
	for _, r := range compiled {
		for _, id := range r.ClustersListed() {
			if !ids[id] {
				return rules.NewFieldError("clusters", "unknown_cluster", "alerts.rules %q: clusters: %q is not a cluster of the file", r.Name, id)
			}
		}
	}
	return nil
}

// Partitioning is alerts.partitioning: the thresholds of the verdicts on the number of partitions of a topic (under
// partitioned, over partitioned). Rates are in bytes per second, a share in percent; a field left out takes its default.
type Partitioning struct {
	// UnderRate is the rate of one partition from which the topic is under partitioned, 5 MiB/s by default.
	UnderRate *float64 `yaml:"under_rate"`
	// UnderDiskShare is the share of the disk of a broker that one partition may take before the topic is under
	// partitioned, 10 % by default.
	UnderDiskShare *float64 `yaml:"under_disk_share"`
	// OverRate is the rate under which even the busiest partition carries almost nothing, 1 KiB/s by default.
	OverRate *float64 `yaml:"over_rate"`
	// OverFactor is how many times the brokers (or the members of the biggest reading group) the partitions must
	// number for the topic to be over partitioned, 2 by default.
	OverFactor *float64 `yaml:"over_factor"`
	// TargetRate is the rate that a proposal aims at for one partition, 2.5 MiB/s by default.
	TargetRate *float64 `yaml:"target_rate"`
}

// The defaults of alerts.partitioning.
const (
	DefaultUnderRate      = 5 << 20
	DefaultUnderDiskShare = 10
	DefaultOverRate       = 1 << 10
	DefaultOverFactor     = 2
	DefaultTargetRate     = 2.5 * (1 << 20)
)

func orDefault(p *float64, d float64) float64 {
	if p == nil {
		return d
	}
	return *p
}

// Under gives the rate of a partition from which a topic is under partitioned, in bytes per second.
func (p Partitioning) Under() float64 { return orDefault(p.UnderRate, DefaultUnderRate) }

// DiskShare gives the share of a broker disk, in percent.
func (p Partitioning) DiskShare() float64 { return orDefault(p.UnderDiskShare, DefaultUnderDiskShare) }

// Over gives the rate under which the busiest partition of an over partitioned topic stands, in bytes per second.
func (p Partitioning) Over() float64 { return orDefault(p.OverRate, DefaultOverRate) }

// Factor gives the over partitioning factor.
func (p Partitioning) Factor() float64 { return orDefault(p.OverFactor, DefaultOverFactor) }

// Target gives the rate that a proposal aims at for one partition, in bytes per second.
func (p Partitioning) Target() float64 { return orDefault(p.TargetRate, DefaultTargetRate) }

// validatePartitioning checks that every threshold is positive, and the share between 1 and 100.
func (c *Config) validatePartitioning() error {
	p := c.Alerts.Partitioning
	for _, f := range []struct {
		name string
		v    float64
	}{{"under_rate", p.Under()}, {"over_rate", p.Over()}, {"over_factor", p.Factor()}, {"target_rate", p.Target()}} {
		if !(f.v > 0) {
			return fmt.Errorf("alerts.partitioning.%s %v: must be above 0", f.name, f.v)
		}
	}
	if s := p.DiskShare(); s < 1 || s > 100 {
		return fmt.Errorf("alerts.partitioning.under_disk_share %v: must be between 1 and 100 (percent of the disk of a broker)", s)
	}
	return nil
}

// DefaultFutureAhead is the advance that makes a timestamp a message in the future: the limit of Kafka 4.0 (message.timestamp.after.max.ms).
const DefaultFutureAhead = time.Hour

// MinFutureAhead is the least advance that can be set.
const MinFutureAhead = time.Minute

// FutureTimestamp is alerts.future_timestamp: a field left out takes its default.
type FutureTimestamp struct {
	// Limit is how far ahead of the clock of the reading a timestamp is in the future, an hour by default, a minute at least.
	Limit *Delay `yaml:"ahead"`
}

// Ahead gives the advance in force.
func (f FutureTimestamp) Ahead() time.Duration {
	if f.Limit == nil {
		return DefaultFutureAhead
	}
	return time.Duration(*f.Limit)
}

// validateFutureTimestamp checks that the advance is not under a minute.
func (c *Config) validateFutureTimestamp() error {
	if a := c.Alerts.FutureTimestamp.Ahead(); a < MinFutureAhead {
		return fmt.Errorf("alerts.future_timestamp.ahead %s: must be a minute at least", a)
	}
	return nil
}
