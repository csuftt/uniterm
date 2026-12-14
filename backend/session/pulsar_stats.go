package session

// Pulsar topic statistics over the Admin REST API: every view (tenant
// namespace list, namespace topic list, topic detail, partition detail)
// derives from the stats of the topic's individual partitions, so the numbers
// agree across tabs.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ys-ll/uniterm/backend/log"
)

// producerStatsBody is one active producer entry of a partition's stats.
type producerStatsBody struct {
	ProducerName    string  `json:"producerName"`
	AvgMsgSize      float64 `json:"avgMsgSize"`
	Address         string  `json:"address"`
	ConnectedSince  string  `json:"connectedSince"`
	MsgRateIn       float64 `json:"msgRateIn"`
	MsgThroughputIn float64 `json:"msgThroughputIn"`
}

// consumerStatsBody is one consumer attached to a subscription on a partition.
type consumerStatsBody struct {
	ConsumerName     string  `json:"consumerName"`
	Address          string  `json:"address"`
	ConnectedSince   string  `json:"connectedSince"`
	MsgRateOut       float64 `json:"msgRateOut"`
	MessageAckRate   float64 `json:"messageAckRate"`
	MsgThroughputOut float64 `json:"msgThroughputOut"`
	AvgMsgSize       float64 `json:"avgMsgSize"`
	UnackedMessages  int     `json:"unackedMessages"`
}

// subscriptionStatsBody is one subscription of a partition's stats.
type subscriptionStatsBody struct {
	Type             string              `json:"type"`
	MsgBacklog       int64               `json:"msgBacklog"`
	MsgRateOut       float64             `json:"msgRateOut"`
	MsgRateExpired   float64             `json:"msgRateExpired"`
	MsgThroughputOut float64             `json:"msgThroughputOut"`
	UnackedMessages  int                 `json:"unackedMessages"`
	Consumers        []consumerStatsBody `json:"consumers"`
}

// pulsarStatsBody mirrors the per-topic (per-partition) stats JSON. Active
// producers are listed under "publishers"; some layers emit "producers", so
// both are read.
type pulsarStatsBody struct {
	MsgRateIn        float64                          `json:"msgRateIn"`
	MsgRateOut       float64                          `json:"msgRateOut"`
	MsgThroughputIn  float64                          `json:"msgThroughputIn"`
	MsgThroughputOut float64                          `json:"msgThroughputOut"`
	AverageMsgSize   float64                          `json:"averageMsgSize"`
	StorageSize      int64                            `json:"storageSize"`
	Publishers       []producerStatsBody              `json:"publishers"`
	Producers        []producerStatsBody              `json:"producers"`
	Subscriptions    map[string]subscriptionStatsBody `json:"subscriptions"`
}

func (b *pulsarStatsBody) producerList() []producerStatsBody {
	if len(b.Publishers) > 0 {
		return b.Publishers
	}
	return b.Producers
}

// pulsarPartitionedStatsBody is the partitioned-stats payload: the
// partitioned topic's summed stats fields plus the per-partition map that
// perPartition=true embeds.
type pulsarPartitionedStatsBody struct {
	pulsarStatsBody
	Metadata struct {
		Partitions int `json:"partitions"`
	} `json:"metadata"`
	Partitions map[string]json.RawMessage `json:"partitions"`
}

// partitionStats is one partition's stats with its index and local name.
type partitionStats struct {
	Index int
	Name  string // "topic-partition-N", or the topic itself when not partitioned
	Body  pulsarStatsBody
}

// fetchPartitionStats loads the stats of every partition of a topic. A
// partitioned topic is read with one partitioned-stats call; when the broker
// omits the embedded per-partition map, each partition's stats endpoint is
// read instead. A non-partitioned topic is a single implicit partition.
func (s *PulsarSession) fetchPartitionStats(ctx context.Context, domain, tenant, ns, topic string, partitioned bool) ([]partitionStats, error) {
	tns := fmt.Sprintf("%s/%s/%s", url.PathEscape(tenant), url.PathEscape(ns), url.PathEscape(topic))
	if !partitioned {
		var body pulsarStatsBody
		if err := s.getJSON(ctx, fmt.Sprintf("/admin/v2/%s/%s/stats", domain, tns), &body); err != nil {
			return nil, err
		}
		return []partitionStats{{Index: 0, Name: topic, Body: body}}, nil
	}

	var agg pulsarPartitionedStatsBody
	if err := s.getJSON(ctx, fmt.Sprintf("/admin/v2/%s/%s/partitioned-stats?perPartition=true", domain, tns), &agg); err != nil {
		return nil, err
	}
	count := agg.Metadata.Partitions
	if len(agg.Partitions) > 0 && (count == 0 || len(agg.Partitions) >= count) {
		out := make([]partitionStats, 0, len(agg.Partitions))
		for full, raw := range agg.Partitions {
			var body pulsarStatsBody
			if err := json.Unmarshal(raw, &body); err != nil {
				continue
			}
			name := pulsarLocalName(full)
			out = append(out, partitionStats{Index: pulsarPartitionIndex(name), Name: name, Body: body})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
		return out, nil
	}

	// No embedded per-partition map: read every partition's own stats.
	if count <= 0 {
		var meta struct {
			Partitions int `json:"partitions"`
		}
		if err := s.getJSON(ctx, fmt.Sprintf("/admin/v2/%s/%s/partitions", domain, tns), &meta); err != nil {
			return nil, err
		}
		count = meta.Partitions
	}
	if count > 512 {
		count = 512
	}
	out := make([]partitionStats, count)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			name := fmt.Sprintf("%s-partition-%d", topic, idx)
			ptns := fmt.Sprintf("%s/%s/%s", url.PathEscape(tenant), url.PathEscape(ns), url.PathEscape(name))
			var body pulsarStatsBody
			// A dead partition degrades to zeroed counters rather than
			// blanking the whole topic.
			if err := s.getJSON(ctx, fmt.Sprintf("/admin/v2/%s/%s/stats", domain, ptns), &body); err != nil {
				return
			}
			out[idx] = partitionStats{Index: idx, Name: name, Body: body}
		}(i)
	}
	wg.Wait()
	return out, nil
}

// pulsarPartitionIndex reads the partition number out of a
// "topic-partition-N" name; -1 when the name is not a partition child.
func pulsarPartitionIndex(name string) int {
	const suffix = "-partition-"
	base := pulsarPartitionBase(name)
	if base == "" {
		return -1
	}
	n, err := strconv.Atoi(name[len(base)+len(suffix):])
	if err != nil {
		return -1
	}
	return n
}

// pulsarDomain maps the persisted "persistent" flag to the REST domain
// segment.
func pulsarDomain(persistent bool) string {
	if persistent {
		return "persistent"
	}
	return "non-persistent"
}

// PulsarTopicRow is one topic of the namespace topic list (namespace tab).
type PulsarTopicRow struct {
	Name             string  `json:"name"`
	Domain           string  `json:"domain"`
	Partitioned      bool    `json:"partitioned"`
	Partitions       int     `json:"partitions"`
	Producers        int     `json:"producers"`
	Subscriptions    int     `json:"subscriptions"`
	MsgRateIn        float64 `json:"msgRateIn"`
	MsgRateOut       float64 `json:"msgRateOut"`
	MsgThroughputIn  float64 `json:"msgThroughputIn"`
	MsgThroughputOut float64 `json:"msgThroughputOut"`
	StorageSize      int64   `json:"storageSize"`
	// StatsError is set when the topic's stats could not be read: the row
	// still lists, with zeroed counters.
	StatsError string `json:"statsError,omitempty"`
}

// NamespaceTopics lists every topic of a namespace with its summed stats
// (bounded concurrency across topics).
func (s *PulsarSession) NamespaceTopics(tenant, ns string) ([]PulsarTopicRow, error) {
	topics, err := s.Topics(tenant, ns)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	out := make([]PulsarTopicRow, len(topics))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, t := range topics {
		wg.Add(1)
		go func(idx int, t PulsarTopicInfo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			row := PulsarTopicRow{Name: t.Name, Partitioned: t.Partitioned, Partitions: t.Partitions, Domain: pulsarDomain(t.Persistent)}
			parts, err := s.fetchPartitionStats(ctx, row.Domain, tenant, ns, t.Name, t.Partitioned)
			if err != nil {
				log.Writef("[PulsarSession] namespace topic stats %s/%s/%s: %v", tenant, ns, t.Name, err)
				row.StatsError = "stats unavailable"
				out[idx] = row
				return
			}
			for _, p := range parts {
				b := p.Body
				row.MsgRateIn += b.MsgRateIn
				row.MsgRateOut += b.MsgRateOut
				row.MsgThroughputIn += b.MsgThroughputIn
				row.MsgThroughputOut += b.MsgThroughputOut
				row.StorageSize += b.StorageSize
				row.Producers += len(b.producerList())
			}
			row.Subscriptions = len(distinctSubscriptions(parts))
			out[idx] = row
		}(i, t)
	}
	wg.Wait()
	return out, nil
}

// distinctSubscriptions returns the sorted subscription names seen on any
// partition of the topic.
func distinctSubscriptions(parts []partitionStats) []string {
	seen := map[string]bool{}
	for _, p := range parts {
		for name := range p.Body.Subscriptions {
			seen[name] = true
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// PulsarNamespaceRow is one namespace of the tenant tab's list: its topic
// count and the stats summed over its topics.
type PulsarNamespaceRow struct {
	Namespace        string  `json:"namespace"`
	Topics           int     `json:"topics"`
	MsgRateIn        float64 `json:"msgRateIn"`
	MsgRateOut       float64 `json:"msgRateOut"`
	MsgThroughputIn  float64 `json:"msgThroughputIn"`
	MsgThroughputOut float64 `json:"msgThroughputOut"`
	StorageSize      int64   `json:"storageSize"`
	// StatsError is set when any topic's stats could not be read: the row
	// still lists, with zeroed counters.
	StatsError string `json:"statsError,omitempty"`
}

// TenantNamespaces lists every namespace of a tenant with the stats summed
// over its topics. The broker has no namespace-level stats endpoint, so the
// per-topic stats are aggregated here (bounded concurrency across
// namespaces).
func (s *PulsarSession) TenantNamespaces(tenant string) ([]PulsarNamespaceRow, error) {
	nss, err := s.Namespaces(tenant)
	if err != nil {
		return nil, err
	}
	out := make([]PulsarNamespaceRow, len(nss))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, full := range nss {
		ns := full
		if j := strings.Index(full, "/"); j >= 0 {
			ns = full[j+1:]
		}
		wg.Add(1)
		go func(idx int, ns string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			row := PulsarNamespaceRow{Namespace: ns}
			topics, err := s.NamespaceTopics(tenant, ns)
			if err != nil {
				log.Writef("[PulsarSession] tenant namespace stats %s/%s: %v", tenant, ns, err)
				row.StatsError = "stats unavailable"
			} else {
				row.Topics = len(topics)
				for _, t := range topics {
					if t.StatsError != "" {
						row.StatsError = "stats unavailable"
						continue
					}
					row.MsgRateIn += t.MsgRateIn
					row.MsgRateOut += t.MsgRateOut
					row.MsgThroughputIn += t.MsgThroughputIn
					row.MsgThroughputOut += t.MsgThroughputOut
					row.StorageSize += t.StorageSize
				}
			}
			out[idx] = row
		}(i, ns)
	}
	wg.Wait()
	return out, nil
}

// PulsarSubPartition is one partition's share of a subscription — the unit
// the backlog operations (skip / expire / clear / reset / unsubscribe / peek)
// act on.
type PulsarSubPartition struct {
	Partition        int     `json:"partition"`
	Name             string  `json:"name"`
	Type             string  `json:"type"`
	MsgBacklog       int64   `json:"msgBacklog"`
	MsgRateOut       float64 `json:"msgRateOut"`
	MsgRateExpired   float64 `json:"msgRateExpired"`
	MsgThroughputOut float64 `json:"msgThroughputOut"`
}

// PulsarSubscriptionAgg is a subscription summed over the topic's partitions,
// with the per-partition breakdown.
type PulsarSubscriptionAgg struct {
	Name             string               `json:"name"`
	Type             string               `json:"type"`
	MsgBacklog       int64                `json:"msgBacklog"`
	MsgRateOut       float64              `json:"msgRateOut"`
	MsgRateExpired   float64              `json:"msgRateExpired"`
	MsgThroughputOut float64              `json:"msgThroughputOut"`
	Consumers        int                  `json:"consumers"`
	PerPartition     []PulsarSubPartition `json:"perPartition"`
}

// PulsarPartitionRow is one partition in the topic's partition list.
type PulsarPartitionRow struct {
	Partition        int     `json:"partition"`
	Name             string  `json:"name"`
	Producers        int     `json:"producers"`
	Subscriptions    int     `json:"subscriptions"`
	MsgRateIn        float64 `json:"msgRateIn"`
	MsgRateOut       float64 `json:"msgRateOut"`
	MsgThroughputIn  float64 `json:"msgThroughputIn"`
	MsgThroughputOut float64 `json:"msgThroughputOut"`
	StorageSize      int64   `json:"storageSize"`
}

// PulsarTopicDetail is the topic tab payload: summed rates, the
// subscriptions with their per-partition breakdown and the partition list.
type PulsarTopicDetail struct {
	Topic            string                  `json:"topic"`
	Tenant           string                  `json:"tenant"`
	Namespace        string                  `json:"namespace"`
	Domain           string                  `json:"domain"`
	Partitioned      bool                    `json:"partitioned"`
	Partitions       int                     `json:"partitions"`
	MsgRateIn        float64                 `json:"msgRateIn"`
	MsgRateOut       float64                 `json:"msgRateOut"`
	MsgThroughputIn  float64                 `json:"msgThroughputIn"`
	MsgThroughputOut float64                 `json:"msgThroughputOut"`
	StorageSize      int64                   `json:"storageSize"`
	Subscriptions    []PulsarSubscriptionAgg `json:"subscriptions"`
	PartitionList    []PulsarPartitionRow    `json:"partitionList"`
}

// TopicDetail builds the topic tab payload from the partition stats.
func (s *PulsarSession) TopicDetail(tenant, ns, topic string, persistent, partitioned bool) (*PulsarTopicDetail, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	domain := pulsarDomain(persistent)
	parts, err := s.fetchPartitionStats(ctx, domain, tenant, ns, topic, partitioned)
	if err != nil {
		return nil, err
	}

	detail := &PulsarTopicDetail{
		Topic:         topic,
		Tenant:        tenant,
		Namespace:     ns,
		Domain:        domain,
		Partitioned:   partitioned,
		Subscriptions: []PulsarSubscriptionAgg{},
		PartitionList: []PulsarPartitionRow{},
	}
	subs := map[string]int{} // subscription name → index into detail.Subscriptions
	for _, p := range parts {
		b := p.Body
		detail.MsgRateIn += b.MsgRateIn
		detail.MsgRateOut += b.MsgRateOut
		detail.MsgThroughputIn += b.MsgThroughputIn
		detail.MsgThroughputOut += b.MsgThroughputOut
		detail.StorageSize += b.StorageSize
		detail.PartitionList = append(detail.PartitionList, PulsarPartitionRow{
			Partition:        p.Index,
			Name:             p.Name,
			Producers:        len(b.producerList()),
			Subscriptions:    len(b.Subscriptions),
			MsgRateIn:        b.MsgRateIn,
			MsgRateOut:       b.MsgRateOut,
			MsgThroughputIn:  b.MsgThroughputIn,
			MsgThroughputOut: b.MsgThroughputOut,
			StorageSize:      b.StorageSize,
		})
		for _, name := range sortedKeys(b.Subscriptions) {
			sub := b.Subscriptions[name]
			idx, ok := subs[name]
			if !ok {
				idx = len(detail.Subscriptions)
				subs[name] = idx
				detail.Subscriptions = append(detail.Subscriptions, PulsarSubscriptionAgg{Name: name, Type: sub.Type})
			}
			agg := &detail.Subscriptions[idx]
			agg.MsgBacklog += sub.MsgBacklog
			agg.MsgRateOut += sub.MsgRateOut
			agg.MsgRateExpired += sub.MsgRateExpired
			agg.MsgThroughputOut += sub.MsgThroughputOut
			agg.Consumers += len(sub.Consumers)
			agg.PerPartition = append(agg.PerPartition, PulsarSubPartition{
				Partition:        p.Index,
				Name:             p.Name,
				Type:             sub.Type,
				MsgBacklog:       sub.MsgBacklog,
				MsgRateOut:       sub.MsgRateOut,
				MsgRateExpired:   sub.MsgRateExpired,
				MsgThroughputOut: sub.MsgThroughputOut,
			})
		}
	}
	detail.Partitions = len(parts)
	return detail, nil
}

// PulsarConsumerInfo is one consumer attached to a subscription on a
// partition.
type PulsarConsumerInfo struct {
	ConsumerName     string  `json:"consumerName"`
	Address          string  `json:"address"`
	ConnectedSince   string  `json:"connectedSince"`
	MsgRateOut       float64 `json:"msgRateOut"`
	MessageAckRate   float64 `json:"messageAckRate"`
	MsgThroughputOut float64 `json:"msgThroughputOut"`
	AvgMsgSize       float64 `json:"avgMsgSize"`
	UnackedMessages  int     `json:"unackedMessages"`
}

// PulsarSubscriptionDetail is one subscription of a single partition, with
// its consumers.
type PulsarSubscriptionDetail struct {
	Name             string               `json:"name"`
	Type             string               `json:"type"`
	MsgBacklog       int64                `json:"msgBacklog"`
	MsgRateOut       float64              `json:"msgRateOut"`
	MsgRateExpired   float64              `json:"msgRateExpired"`
	MsgThroughputOut float64              `json:"msgThroughputOut"`
	UnackedMessages  int                  `json:"unackedMessages"`
	Consumers        []PulsarConsumerInfo `json:"consumers"`
}

// PulsarPartitionDetail is the partition tab payload: where the partition
// lives, its rates, producers and subscriptions (with consumers).
type PulsarPartitionDetail struct {
	Topic            string                     `json:"topic"`
	Tenant           string                     `json:"tenant"`
	Namespace        string                     `json:"namespace"`
	Partition        int                        `json:"partition"`
	Name             string                     `json:"name"`
	Domain           string                     `json:"domain"`
	Partitioned      bool                       `json:"partitioned"`
	Partitions       int                        `json:"partitions"`
	Bundle           string                     `json:"bundle,omitempty"`
	BrokerURL        string                     `json:"brokerUrl,omitempty"`
	HTTPURL          string                     `json:"httpUrl,omitempty"`
	MsgRateIn        float64                    `json:"msgRateIn"`
	MsgRateOut       float64                    `json:"msgRateOut"`
	MsgThroughputIn  float64                    `json:"msgThroughputIn"`
	MsgThroughputOut float64                    `json:"msgThroughputOut"`
	StorageSize      int64                      `json:"storageSize"`
	Producers        []PulsarProducerStats      `json:"producers"`
	Subscriptions    []PulsarSubscriptionDetail `json:"subscriptions"`
}

// PartitionDetail loads one partition's stats plus its placement (bundle
// range and serving broker, both best-effort: a cluster that only exposes
// its brokers through a lookup proxy may not answer them).
func (s *PulsarSession) PartitionDetail(tenant, ns, topic string, persistent, partitioned bool, partition int) (*PulsarPartitionDetail, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	domain := pulsarDomain(persistent)

	detail := &PulsarPartitionDetail{
		Topic:         topic,
		Tenant:        tenant,
		Namespace:     ns,
		Partition:     partition,
		Name:          topic,
		Domain:        domain,
		Partitioned:   partitioned,
		Producers:     []PulsarProducerStats{},
		Subscriptions: []PulsarSubscriptionDetail{},
	}
	parts, err := s.fetchPartitionStats(ctx, domain, tenant, ns, topic, partitioned)
	if err != nil {
		return nil, err
	}
	detail.Partitions = len(parts)
	var body *pulsarStatsBody
	for i := range parts {
		if parts[i].Index == partition {
			body = &parts[i].Body
			detail.Name = parts[i].Name
			break
		}
	}
	if body == nil {
		return nil, fmt.Errorf("pulsar partition %d of topic %s not found", partition, topic)
	}

	s.fillPlacement(ctx, detail)

	detail.MsgRateIn = body.MsgRateIn
	detail.MsgRateOut = body.MsgRateOut
	detail.MsgThroughputIn = body.MsgThroughputIn
	detail.MsgThroughputOut = body.MsgThroughputOut
	detail.StorageSize = body.StorageSize
	for _, p := range body.producerList() {
		detail.Producers = append(detail.Producers, PulsarProducerStats{
			ProducerName:    p.ProducerName,
			AvgMsgSize:      p.AvgMsgSize,
			Address:         p.Address,
			ConnectedSince:  p.ConnectedSince,
			MsgRateIn:       p.MsgRateIn,
			MsgThroughputIn: p.MsgThroughputIn,
		})
	}
	for _, name := range sortedKeys(body.Subscriptions) {
		sub := body.Subscriptions[name]
		sd := PulsarSubscriptionDetail{
			Name:             name,
			Type:             sub.Type,
			MsgBacklog:       sub.MsgBacklog,
			MsgRateOut:       sub.MsgRateOut,
			MsgRateExpired:   sub.MsgRateExpired,
			MsgThroughputOut: sub.MsgThroughputOut,
			UnackedMessages:  sub.UnackedMessages,
			Consumers:        []PulsarConsumerInfo{},
		}
		for _, c := range sub.Consumers {
			sd.Consumers = append(sd.Consumers, PulsarConsumerInfo{
				ConsumerName:     c.ConsumerName,
				Address:          c.Address,
				ConnectedSince:   c.ConnectedSince,
				MsgRateOut:       c.MsgRateOut,
				MessageAckRate:   c.MessageAckRate,
				MsgThroughputOut: c.MsgThroughputOut,
				AvgMsgSize:       c.AvgMsgSize,
				UnackedMessages:  c.UnackedMessages,
			})
		}
		detail.Subscriptions = append(detail.Subscriptions, sd)
	}
	return detail, nil
}

// fillPlacement resolves the partition's bundle range and serving broker
// through the lookup API. Both are informational: failures leave the fields
// empty and are logged, never surfaced.
func (s *PulsarSession) fillPlacement(ctx context.Context, detail *PulsarPartitionDetail) {
	lookup := fmt.Sprintf("/lookup/v2/topic/%s/%s/%s/%s", detail.Domain,
		url.PathEscape(detail.Tenant), url.PathEscape(detail.Namespace), url.PathEscape(detail.Name))
	var bundle string
	if err := s.getJSON(ctx, lookup+"/bundle", &bundle); err != nil {
		log.Writef("[PulsarSession] lookup bundle %s: %v", detail.Name, err)
	} else {
		detail.Bundle = bundle
	}
	var owner struct {
		BrokerURL string `json:"brokerUrl"`
		HTTPURL   string `json:"httpUrl"`
	}
	if err := s.getJSON(ctx, lookup, &owner); err != nil {
		log.Writef("[PulsarSession] lookup broker %s: %v", detail.Name, err)
		return
	}
	detail.BrokerURL = owner.BrokerURL
	detail.HTTPURL = owner.HTTPURL
}

// sortedKeys returns a map's keys in ascending order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
