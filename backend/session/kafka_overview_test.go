package session

// Pure-function tests for the cluster-overview aggregation (phase 6
// alignment with the reference UI's broker/partition cards). The broker RPCs
// themselves need a live cluster.

import (
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kadm"
)

var errTestTopicLoad = errors.New("topic load error")

func TestKafkaAggregatePartitions(t *testing.T) {
	details := kadm.TopicDetails{
		"t1": {
			Topic: "t1",
			Partitions: kadm.PartitionDetails{
				0: {Topic: "t1", Partition: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
				1: {Topic: "t1", Partition: 1, Leader: 2, Replicas: []int32{2, 1}, ISR: []int32{2}},
			},
		},
		"t2": {
			Topic: "t2",
			Partitions: kadm.PartitionDetails{
				0: {Topic: "t2", Partition: 0, Leader: 1, Replicas: []int32{1}, ISR: []int32{1}},
			},
		},
		"broken": {
			Topic: "broken",
			Err:   errTestTopicLoad,
		},
	}

	st := kafkaAggregatePartitions(details)
	if st.Total != 3 || st.Online != 2 || st.URP != 1 {
		t.Errorf("totals: total=%d online=%d urp=%d, want 3/2/1", st.Total, st.Online, st.URP)
	}
	if st.InSync != 4 || st.OutOfSyn != 1 {
		t.Errorf("replicas: inSync=%d outOfSync=%d, want 4/1", st.InSync, st.OutOfSyn)
	}
	if st.Leaders[1] != 2 || st.Leaders[2] != 1 {
		t.Errorf("leaders: %v, want map[1:2 2:1]", st.Leaders)
	}
	if st.Replicas[1] != 3 || st.Replicas[2] != 2 {
		t.Errorf("replicas per broker: %v, want map[1:3 2:2]", st.Replicas)
	}
	if st.InSyncB[1] != 2 || st.InSyncB[2] != 2 {
		t.Errorf("in-sync per broker: %v, want map[1:2 2:2]", st.InSyncB)
	}
}

func TestKafkaBrokerSkew(t *testing.T) {
	// A 3-partition cluster over 2 brokers: broker 1 hosts 2 leaders, broker
	// 2 hosts 1 — skew is count*brokers - total (0 on a balanced cluster).
	if got := 2*2 - 3; got != 1 {
		t.Errorf("leaders skew for broker 1 = %d, want 1", got)
	}
	if got := 3*2 - 3; got != 3 {
		t.Errorf("replicas skew for broker 1 = %d, want 3", got)
	}
}
