package session

// Pure-function tests for the phase-6 Kafka management helpers. The kadm
// data plane itself needs a real broker (same as the message browser), so
// only the local decision logic is covered here.

import (
	"fmt"
	"testing"

	"github.com/twmb/franz-go/pkg/kadm"
)

func TestKafkaValidTopicName(t *testing.T) {
	valid := []string{"orders", "my-topic", "my_topic", "my.topic", "T1", "a-b_c.d", "events-2026"}
	for _, name := range valid {
		if !kafkaValidTopicName(name) {
			t.Errorf("kafkaValidTopicName(%q) = false, want true", name)
		}
	}
	invalid := []string{
		"",                        // empty
		".",                       // dot only
		"..",                      // dotdot only
		"a b",                     // whitespace
		"topic!",                  // invalid char
		"订单",                      // non-ASCII
		string(make([]byte, 250)), // too long
	}
	for _, name := range invalid {
		if kafkaValidTopicName(name) {
			t.Errorf("kafkaValidTopicName(%q) = true, want false", name)
		}
	}
}

func TestKafkaResetTarget(t *testing.T) {
	cases := []struct {
		strategy             string
		start, end, ts, targ int64
		want                 int64
		wantErr              bool
	}{
		{"earliest", 12, 90, -1, 0, 12, false},
		{"latest", 12, 90, -1, 0, 90, false},
		{"timestamp", 12, 90, 55, 0, 55, false},
		{"timestamp", 12, 90, -1, 0, 90, false}, // nothing after ts → end
		{"offset", 12, 90, -1, 42, 42, false},
		{"offset", 12, 90, -1, -5, 0, true},
		{"nope", 12, 90, -1, 0, 0, true},
	}
	for _, c := range cases {
		got, err := kafkaResetTarget(c.strategy, c.start, c.end, c.ts, c.targ)
		if (err != nil) != c.wantErr {
			t.Errorf("kafkaResetTarget(%q,%d,%d,%d,%d) err=%v, wantErr=%v", c.strategy, c.start, c.end, c.ts, c.targ, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("kafkaResetTarget(%q,%d,%d,%d,%d) = %d, want %d", c.strategy, c.start, c.end, c.ts, c.targ, got, c.want)
		}
	}
}

func TestKafkaSelectCommitted(t *testing.T) {
	os := kadm.OffsetResponses{
		"t2": {0: {Err: fmt.Errorf("load error")}, 1: {Offset: kadm.Offset{Topic: "t2", Partition: 1, At: 41}}},
		"t1": {0: {Offset: kadm.Offset{Topic: "t1", Partition: 0, At: 7}}, 3: {Offset: kadm.Offset{Topic: "t1", Partition: 3, At: 9}}},
		"t3": {2: {Offset: kadm.Offset{Topic: "t3", Partition: 2, At: 1}}},
	}

	// All topics: error partitions dropped, sorted by topic then partition.
	all := kafkaSelectCommitted(os, nil)
	if len(all) != 4 {
		t.Fatalf("kafkaSelectCommitted(all) len = %d, want 4", len(all))
	}
	if all[0].Topic != "t1" || all[0].Partition != 0 || all[0].At != 7 {
		t.Errorf("kafkaSelectCommitted(all)[0] = %v/%d/%d, want t1/0/7", all[0].Topic, all[0].Partition, all[0].At)
	}
	if all[3].Topic != "t3" {
		t.Errorf("kafkaSelectCommitted(all)[3].Topic = %q, want t3", all[3].Topic)
	}

	// Topic filter keeps only t1.
	only := kafkaSelectCommitted(os, []string{"t1"})
	if len(only) != 2 || only[0].Topic != "t1" || only[1].Topic != "t1" {
		t.Errorf("kafkaSelectCommitted([t1]) = %v, want two t1 partitions", only)
	}
	if len(kafkaSelectCommitted(os, []string{"missing"})) != 0 {
		t.Errorf("kafkaSelectCommitted([missing]) should be empty")
	}
}

func TestKafkaOffsetTopics(t *testing.T) {
	offsets := []kadm.Offset{
		{Topic: "b", Partition: 1},
		{Topic: "a", Partition: 0},
		{Topic: "b", Partition: 0},
	}
	topics := kafkaOffsetTopics(offsets)
	if len(topics) != 2 || topics[0] != "b" || topics[1] != "a" {
		t.Errorf("kafkaOffsetTopics() = %v, want [b a]", topics)
	}
}
