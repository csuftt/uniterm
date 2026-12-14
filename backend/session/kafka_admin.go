package session

// Kafka management operations (phase 6), all on top of the kadm admin client:
// topic create/delete/recreate, config alteration, partition growth, record
// truncation, consumer group detail / offset reset / deletion and broker
// config inspection. Like the Pulsar admin operations, the backend applies an
// operation unconditionally — the frontend owns the confirmation step.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// KafkaTopicPartition is one topic/partition pair (a member's assignment).
type KafkaTopicPartition struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// KafkaGroupMember is one consumer group member with its assigned partitions.
type KafkaGroupMember struct {
	MemberID   string                `json:"memberId"`
	InstanceID string                `json:"instanceId,omitempty"`
	ClientID   string                `json:"clientId"`
	ClientHost string                `json:"clientHost"`
	Assigned   []KafkaTopicPartition `json:"assigned,omitempty"`
}

// KafkaGroupPartitionOffset is one partition row of the group detail tab.
type KafkaGroupPartitionOffset struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Committed int64  `json:"committed"` // -1: never committed
	LogEnd    int64  `json:"logEnd"`
	Lag       int64  `json:"lag"` // -1: not computable (load error)
	MemberID  string `json:"memberId,omitempty"`
	Host      string `json:"host,omitempty"` // client host of the assigned member
}

// KafkaGroupDetail is the consumer group detail tab payload: members plus the
// per-partition committed/log-end/lag table over every topic of the group.
type KafkaGroupDetail struct {
	Group       string                      `json:"group"`
	State       string                      `json:"state"`
	Coordinator int32                       `json:"coordinator"`
	Assignor    string                      `json:"assignor,omitempty"`
	Members     []KafkaGroupMember          `json:"members"`
	Offsets     []KafkaGroupPartitionOffset `json:"offsets"`
	TotalLag    int64                       `json:"totalLag"`
}

// kafkaValidTopicName checks a topic name against Kafka's topic name rules
// (alphanumerics plus dot, underscore, dash; no "."/".."; ≤ 249 bytes).
func kafkaValidTopicName(name string) bool {
	if name == "" || len(name) > 249 || name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// kafkaResetTarget computes the offset a group commit should move to for one
// partition under a reset strategy. start/end are the partition's listed
// start/end offsets; tsOff is the first offset at/after the reset timestamp
// (-1 when the timestamp is past the log end); target is the explicit offset.
func kafkaResetTarget(strategy string, start, end, tsOff, target int64) (int64, error) {
	switch strategy {
	case "earliest":
		return start, nil
	case "latest":
		return end, nil
	case "timestamp":
		if tsOff >= 0 {
			return tsOff, nil
		}
		// Nothing at/after the timestamp: commit to the end of the log.
		return end, nil
	case "offset":
		if target < 0 {
			return 0, fmt.Errorf("kafka: reset offset must be >= 0")
		}
		return target, nil
	default:
		return 0, fmt.Errorf("kafka: unknown reset strategy %q", strategy)
	}
}

// kafkaStringPtrs copies a string map into the *string form kadm wants for
// topic configs (the map's values must not alias the caller's strings).
func kafkaStringPtrs(m map[string]string) map[string]*string {
	out := make(map[string]*string, len(m))
	for k, v := range m {
		vv := v
		out[k] = &vv
	}
	return out
}

// kafkaConfigEntries flattens describe-configs results into the panel table
// shape (shared by topic and broker config views).
func kafkaConfigEntries(rs kadm.ResourceConfigs) []KafkaConfigEntry {
	out := make([]KafkaConfigEntry, 0, len(rs)*8)
	for _, rc := range rs {
		if rc.Err != nil {
			continue
		}
		for _, c := range rc.Configs {
			value := ""
			if c.Value != nil {
				value = *c.Value
			}
			out = append(out, KafkaConfigEntry{
				Name:      c.Key,
				Value:     value,
				IsDefault: c.Source == kmsg.ConfigSourceDefaultConfig,
				Sensitive: c.Sensitive,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// kafkaTopicOverrides extracts a topic's own dynamic config overrides (the
// values RecreateTopic re-applies after deleting and re-creating).
func kafkaTopicOverrides(rs kadm.ResourceConfigs, topic string) (map[string]*string, error) {
	rc, err := rs.On(topic, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*string)
	for _, c := range rc.Configs {
		if c.Sensitive || c.Value == nil || c.Source != kmsg.ConfigSourceDynamicTopicConfig {
			continue
		}
		v := *c.Value
		out[c.Key] = &v
	}
	return out, nil
}

// CreateTopic creates a topic with the given partition count, replication
// factor and initial config overrides (e.g. retention.ms, cleanup.policy).
func (s *KafkaSession) CreateTopic(name string, partitions int32, replicationFactor int16, configs map[string]string) error {
	if !kafkaValidTopicName(name) {
		return fmt.Errorf("kafka: invalid topic name %q", name)
	}
	if partitions <= 0 {
		return fmt.Errorf("kafka: partition count must be >= 1")
	}
	if replicationFactor <= 0 {
		return fmt.Errorf("kafka: replication factor must be >= 1")
	}
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := admin.CreateTopic(ctx, partitions, replicationFactor, kafkaStringPtrs(configs), name)
	if err != nil {
		return fmt.Errorf("kafka create topic: %w", err)
	}
	if resp.Err != nil {
		return fmt.Errorf("kafka create topic %s: %w", name, resp.Err)
	}
	return nil
}

// AlterTopicConfig incrementally alters a topic's config: entries in `set`
// are overwritten, names in `unset` revert to the inherited default.
func (s *KafkaSession) AlterTopicConfig(topic string, set map[string]string, unset []string) error {
	if len(set) == 0 && len(unset) == 0 {
		return nil
	}
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	var alts []kadm.AlterConfig
	for _, name := range unset {
		alts = append(alts, kadm.AlterConfig{Op: kadm.DeleteConfig, Name: name})
	}
	for name, value := range set {
		v := value
		alts = append(alts, kadm.AlterConfig{Op: kadm.SetConfig, Name: name, Value: &v})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resps, err := admin.AlterTopicConfigs(ctx, alts, topic)
	if err != nil {
		return fmt.Errorf("kafka alter topic config: %w", err)
	}
	r, err := resps.On(topic, nil)
	if err != nil {
		return fmt.Errorf("kafka alter topic config %s: %w", topic, err)
	}
	if r.Err != nil {
		if r.ErrMessage != "" {
			return fmt.Errorf("kafka alter topic config %s: %w (%s)", topic, r.Err, r.ErrMessage)
		}
		return fmt.Errorf("kafka alter topic config %s: %w", topic, r.Err)
	}
	return nil
}

// CreatePartitions grows a topic to `total` partitions. Kafka can only add
// partitions, never remove them — a smaller total is rejected here.
func (s *KafkaSession) CreatePartitions(topic string, total int32) error {
	if total <= 0 {
		return fmt.Errorf("kafka: partition count must be >= 1")
	}
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	details, err := admin.ListTopicsWithInternal(ctx, topic)
	if err != nil {
		return fmt.Errorf("kafka topic metadata: %w", err)
	}
	d, ok := details[topic]
	if !ok || d.Err != nil {
		return fmt.Errorf("kafka topic %s not found", topic)
	}
	current := int32(len(d.Partitions))
	if total < current {
		return fmt.Errorf("kafka: cannot reduce partitions of %s from %d to %d (partitions can only be added)", topic, current, total)
	}
	if total == current {
		return nil
	}
	resps, err := admin.CreatePartitions(ctx, int(total-current), topic)
	if err != nil {
		return fmt.Errorf("kafka create partitions: %w", err)
	}
	r, err := resps.On(topic, nil)
	if err != nil {
		return fmt.Errorf("kafka create partitions %s: %w", topic, err)
	}
	if r.Err != nil {
		return fmt.Errorf("kafka create partitions %s: %w", topic, r.Err)
	}
	return nil
}

// DeleteTopic deletes a topic (data becomes unavailable immediately).
func (s *KafkaSession) DeleteTopic(topic string) error {
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resps, err := admin.DeleteTopics(ctx, topic)
	if err != nil {
		return fmt.Errorf("kafka delete topic: %w", err)
	}
	r, err := resps.On(topic, nil)
	if err != nil {
		return fmt.Errorf("kafka delete topic %s: %w", topic, err)
	}
	if r.Err != nil {
		return fmt.Errorf("kafka delete topic %s: %w", topic, r.Err)
	}
	return nil
}

// RecreateTopic deletes and re-creates a topic with its original partition
// count, replication factor and topic-level config overrides — the fast way
// to actually reclaim disk space without waiting for retention to roll the
// old segments away.
func (s *KafkaSession) RecreateTopic(topic string) error {
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	details, err := admin.ListTopicsWithInternal(ctx, topic)
	if err != nil {
		return fmt.Errorf("kafka topic metadata: %w", err)
	}
	d, ok := details[topic]
	if !ok || d.Err != nil {
		return fmt.Errorf("kafka topic %s not found", topic)
	}
	partitions := int32(len(d.Partitions))
	var rf int16
	for _, p := range d.Partitions {
		rf = int16(len(p.Replicas))
		break
	}
	if rf <= 0 {
		rf = 1
	}

	configs, err := admin.DescribeTopicConfigs(ctx, topic)
	if err != nil {
		return fmt.Errorf("kafka topic config: %w", err)
	}
	overrides, err := kafkaTopicOverrides(configs, topic)
	if err != nil {
		return fmt.Errorf("kafka topic config %s: %w", topic, err)
	}

	if err := s.DeleteTopic(topic); err != nil {
		return err
	}
	resp, err := admin.CreateTopic(ctx, partitions, rf, overrides, topic)
	if err != nil {
		return fmt.Errorf("kafka recreate topic %s: create failed after delete: %w", topic, err)
	}
	if resp.Err != nil {
		return fmt.Errorf("kafka recreate topic %s: create failed after delete: %w", topic, resp.Err)
	}
	return nil
}

// PurgeRecords truncates every partition to its end offset — all currently
// existing messages are dropped; the topic and its config stay untouched.
func (s *KafkaSession) PurgeRecords(topic string) error {
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ends, err := admin.ListEndOffsets(ctx, topic)
	if err != nil {
		return fmt.Errorf("kafka end offsets: %w", err)
	}
	os := kadm.Offsets{}
	for _, p := range ends[topic] {
		if p.Err != nil {
			return fmt.Errorf("kafka end offsets %s/%d: %w", topic, p.Partition, p.Err)
		}
		os.Add(kadm.Offset{Topic: topic, Partition: p.Partition, At: p.Offset})
	}
	return s.deleteRecords(ctx, os)
}

// DeleteRecords truncates one partition: records with an offset below `at`
// are deleted (the partition's log start offset moves to `at`).
func (s *KafkaSession) DeleteRecords(topic string, partition int32, at int64) error {
	if at < 0 {
		return fmt.Errorf("kafka: delete-records offset must be >= 0")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	os := kadm.Offsets{}
	os.Add(kadm.Offset{Topic: topic, Partition: partition, At: at})
	return s.deleteRecords(ctx, os)
}

func (s *KafkaSession) deleteRecords(ctx context.Context, os kadm.Offsets) error {
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	resps, err := admin.DeleteRecords(ctx, os)
	if err != nil {
		return fmt.Errorf("kafka delete records: %w", err)
	}
	var firstErr error
	for _, r := range resps.Sorted() {
		if r.Err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s/%d: %w", r.Topic, r.Partition, r.Err)
		}
	}
	if firstErr != nil {
		return fmt.Errorf("kafka delete records: %w", firstErr)
	}
	return nil
}

// ConsumerGroupDetail describes one group: members with assignments plus the
// per-partition committed/log-end/lag table.
func (s *KafkaSession) ConsumerGroupDetail(group string) (*KafkaGroupDetail, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	described, err := admin.DescribeGroups(ctx, group)
	if err != nil {
		return nil, fmt.Errorf("kafka describe group: %w", err)
	}
	dg, ok := described[group]
	if !ok || dg.Err != nil {
		return nil, fmt.Errorf("kafka group %s not found", group)
	}
	detail := &KafkaGroupDetail{
		Group:       group,
		State:       dg.State,
		Assignor:    dg.Protocol,
		Coordinator: dg.Coordinator.NodeID,
		Members:     []KafkaGroupMember{},
		Offsets:     []KafkaGroupPartitionOffset{},
	}
	for _, m := range dg.Members {
		member := KafkaGroupMember{
			MemberID:   m.MemberID,
			ClientID:   m.ClientID,
			ClientHost: m.ClientHost,
			Assigned:   []KafkaTopicPartition{},
		}
		if m.InstanceID != nil {
			member.InstanceID = *m.InstanceID
		}
		if c, ok := m.Assigned.AsConsumer(); ok {
			for _, at := range c.Topics {
				for _, pn := range at.Partitions {
					member.Assigned = append(member.Assigned, KafkaTopicPartition{Topic: at.Topic, Partition: pn})
				}
			}
			sort.Slice(member.Assigned, func(i, j int) bool {
				if member.Assigned[i].Topic != member.Assigned[j].Topic {
					return member.Assigned[i].Topic < member.Assigned[j].Topic
				}
				return member.Assigned[i].Partition < member.Assigned[j].Partition
			})
		}
		detail.Members = append(detail.Members, member)
	}

	// Committed offsets (only partitions the group ever committed) mark the
	// "never committed" rows in the offsets table.
	committed, err := admin.FetchOffsets(ctx, group)
	if err != nil {
		return nil, fmt.Errorf("kafka group offsets: %w", err)
	}

	lags, err := admin.Lag(ctx, group)
	if err != nil {
		return nil, fmt.Errorf("kafka group lag: %w", err)
	}
	l, ok := lags[group]
	if !ok {
		return nil, fmt.Errorf("kafka group %s: lag unavailable", group)
	}
	for topic, ps := range l.Lag {
		for pn, ml := range ps {
			row := KafkaGroupPartitionOffset{
				Topic:     topic,
				Partition: pn,
				Committed: -1,
				LogEnd:    ml.End.Offset,
				Lag:       ml.Lag,
			}
			if ml.End.Err != nil {
				row.LogEnd = -1
				row.Lag = -1
			}
			if c, ok := committed.Lookup(topic, pn); ok && c.Err == nil {
				row.Committed = c.At
			}
			if ml.Member != nil {
				row.MemberID = ml.Member.MemberID
				row.Host = ml.Member.ClientHost
			}
			detail.Offsets = append(detail.Offsets, row)
			if row.Lag > 0 {
				detail.TotalLag += row.Lag
			}
		}
	}
	sort.Slice(detail.Offsets, func(i, j int) bool {
		if detail.Offsets[i].Topic != detail.Offsets[j].Topic {
			return detail.Offsets[i].Topic < detail.Offsets[j].Topic
		}
		return detail.Offsets[i].Partition < detail.Offsets[j].Partition
	})
	return detail, nil
}

// ResetConsumerGroupOffsets moves a group's committed offsets: strategy is
// "earliest", "latest", "timestamp" (first offset at/after timestampMs) or
// "offset" (commit `target` on every partition). topics empty = all topics
// the group has committed offsets for. The refreshed group detail comes back.
func (s *KafkaSession) ResetConsumerGroupOffsets(group string, topics []string, strategy string, timestampMs int64, target int64) (*KafkaGroupDetail, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// The broker rejects admin offset commits for a group that still has
	// members (UNKNOWN_MEMBER_ID — the same constraint as the CLI's
	// --reset-offsets). Fail with that explanation up front.
	described, err := admin.DescribeGroups(ctx, group)
	if err == nil {
		if dg, ok := described[group]; ok && dg.Err == nil && dg.State != "Empty" && dg.State != "Dead" {
			return nil, fmt.Errorf("kafka group %s is %s with %d active member(s): stop its consumers before resetting offsets", group, dg.State, len(dg.Members))
		}
	}

	committed, err := admin.FetchOffsets(ctx, group)
	if err != nil {
		return nil, fmt.Errorf("kafka group offsets: %w", err)
	}
	selected := kafkaSelectCommitted(committed, topics)
	if len(selected) == 0 {
		return nil, fmt.Errorf("kafka group %s has no committed offsets to reset", group)
	}

	// Resolve the per-partition reference offsets the strategy needs: start
	// offsets always, and end offsets for latest plus the past-the-timestamp
	// fallback of the timestamp strategy.
	starts, err := admin.ListStartOffsets(ctx, kafkaOffsetTopics(selected)...)
	if err != nil {
		return nil, fmt.Errorf("kafka start offsets: %w", err)
	}
	var ends kadm.ListedOffsets
	var after kadm.ListedOffsets
	if strategy == "latest" || strategy == "timestamp" {
		ends, err = admin.ListEndOffsets(ctx, kafkaOffsetTopics(selected)...)
		if err != nil {
			return nil, fmt.Errorf("kafka end offsets: %w", err)
		}
	}
	if strategy == "timestamp" {
		after, err = admin.ListOffsetsAfterMilli(ctx, timestampMs, kafkaOffsetTopics(selected)...)
		if err != nil {
			return nil, fmt.Errorf("kafka offsets after timestamp: %w", err)
		}
	}

	os := kadm.Offsets{}
	for _, sel := range selected {
		start, end, tsOff := int64(0), int64(0), int64(-1)
		if so, ok := starts.Lookup(sel.Topic, sel.Partition); ok && so.Err == nil {
			start = so.Offset
		}
		if eo, ok := ends.Lookup(sel.Topic, sel.Partition); ok && eo.Err == nil {
			end = eo.Offset
		}
		if to, ok := after.Lookup(sel.Topic, sel.Partition); ok && to.Err == nil {
			tsOff = to.Offset
		}
		at, err := kafkaResetTarget(strategy, start, end, tsOff, target)
		if err != nil {
			return nil, err
		}
		os.Add(kadm.Offset{Topic: sel.Topic, Partition: sel.Partition, At: at})
	}

	resps, err := admin.CommitOffsets(ctx, group, os)
	if err != nil {
		return nil, fmt.Errorf("kafka commit offsets: %w", err)
	}
	var firstErr error
	for topic, ps := range resps {
		for pn, r := range ps {
			if r.Err != nil && firstErr == nil {
				firstErr = fmt.Errorf("%s/%d: %w", topic, pn, r.Err)
			}
		}
	}
	if firstErr != nil {
		return nil, fmt.Errorf("kafka commit offsets: %w", firstErr)
	}
	return s.ConsumerGroupDetail(group)
}

// kafkaSelectCommitted keeps committed offsets of the requested topics
// (nil/empty = all) as a sorted list, dropping rows whose fetch errored.
func kafkaSelectCommitted(os kadm.OffsetResponses, topics []string) []kadm.Offset {
	want := make(map[string]bool, len(topics))
	for _, t := range topics {
		want[t] = true
	}
	var out []kadm.Offset
	for topic, ps := range os {
		if len(topics) > 0 && !want[topic] {
			continue
		}
		for _, resp := range ps {
			if resp.Err != nil {
				continue
			}
			// Keep the fetched Offset as-is (leader epoch + commit metadata
			// ride along) — the reset commit reuses it as the base record.
			out = append(out, resp.Offset)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Topic != out[j].Topic {
			return out[i].Topic < out[j].Topic
		}
		return out[i].Partition < out[j].Partition
	})
	return out
}

// kafkaOffsetTopics lists the distinct topics of a committed-offset selection.
func kafkaOffsetTopics(offsets []kadm.Offset) []string {
	seen := make(map[string]bool, len(offsets))
	out := make([]string, 0, len(offsets))
	for _, o := range offsets {
		if !seen[o.Topic] {
			seen[o.Topic] = true
			out = append(out, o.Topic)
		}
	}
	return out
}

// DeleteConsumerGroups removes consumer groups. Brokers only allow deleting
// groups without active members (the per-group error is reported back).
func (s *KafkaSession) DeleteConsumerGroups(groups []string) error {
	if len(groups) == 0 {
		return nil
	}
	admin, err := s.ensureAdmin()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resps, err := admin.DeleteGroups(ctx, groups...)
	if err != nil {
		return fmt.Errorf("kafka delete groups: %w", err)
	}
	var failures []string
	for _, r := range resps.Sorted() {
		if r.Err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", r.Group, r.Err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("kafka delete groups: %s", strings.Join(failures, "; "))
	}
	return nil
}

// BrokerConfig returns one broker's effective configuration entries (read
// only — broker-wide changes are a cluster-admin concern).
func (s *KafkaSession) BrokerConfig(nodeID int32) ([]KafkaConfigEntry, error) {
	admin, err := s.ensureAdmin()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	configs, err := admin.DescribeBrokerConfigs(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("kafka broker config: %w", err)
	}
	return kafkaConfigEntries(configs), nil
}
