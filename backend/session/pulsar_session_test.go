package session

import "testing"

func TestPulsarAdminBaseURL(t *testing.T) {
	cases := []struct {
		name    string
		cfg     ConnectionConfig
		want    string
		wantErr bool
	}{
		{name: "plain url", cfg: ConnectionConfig{PulsarAdminURL: "http://broker:8080"}, want: "http://broker:8080"},
		{name: "trailing slash trimmed", cfg: ConnectionConfig{PulsarAdminURL: "https://broker:8443/"}, want: "https://broker:8443"},
		{name: "scheme defaults to http", cfg: ConnectionConfig{PulsarAdminURL: "broker:8080"}, want: "http://broker:8080"},
		{name: "host port fallback", cfg: ConnectionConfig{Host: "broker", Port: 8080}, want: "http://broker:8080"},
		{name: "empty", cfg: ConnectionConfig{}, wantErr: true},
		{name: "bad scheme", cfg: ConnectionConfig{PulsarAdminURL: "ftp://broker:8080"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pulsarAdminBaseURL(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPulsarLocalName(t *testing.T) {
	cases := map[string]string{
		"persistent://tenant/ns/my-topic": "my-topic",
		"non-persistent://tenant/ns/t1":   "t1",
		// Some brokers/proxies return the scheme-less "tenant/ns/topic" rest
		// form (observed on a production Pulsar: click-through built
		// /admin/v2/persistent/tenant/ns/tenant%2Fns%2Ftopic and 404'd).
		"tenant/ns/my-topic":             "my-topic",
		"ad-saas/sit/media-batch-update": "media-batch-update",
		"my-topic":                       "my-topic",
	}
	for in, want := range cases {
		if got := pulsarLocalName(in); got != want {
			t.Fatalf("pulsarLocalName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPulsarPartitionBase(t *testing.T) {
	cases := map[string]string{
		"my-topic-partition-0":  "my-topic",
		"my-topic-partition-12": "my-topic",
		"my-topic":              "",
		"my-topic-partition-x":  "",
		"my-topic-partition-":   "",
	}
	for in, want := range cases {
		if got := pulsarPartitionBase(in); got != want {
			t.Fatalf("pulsarPartitionBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPulsarPartitionTarget(t *testing.T) {
	// A partitioned topic is read through its -partition-N children, tagged
	// with their index.
	full, tag := partitionTarget("iot-core", "sit", "t", true, 2, false)
	if full != "persistent://iot-core/sit/t-partition-2" || tag != 2 {
		t.Fatalf("partitioned: %q %d", full, tag)
	}
	// Without partitions the base URL is the only target, tagged partition 0.
	full, tag = partitionTarget("iot-core", "sit", "t", true, 0, true)
	if full != "persistent://iot-core/sit/t" || tag != 0 {
		t.Fatalf("single: %q %d", full, tag)
	}
	full, _ = partitionTarget("iot-core", "sit", "t", false, 0, true)
	if full != "non-persistent://iot-core/sit/t" {
		t.Fatalf("non-persistent: %q", full)
	}
}

func TestPulsarMergePartitionFetch(t *testing.T) {
	// Partitions arrive grouped; the merge interleaves them by publish time
	// and caps the total.
	parts := [][]PulsarMessageView{
		{{Partition: 0, PublishTime: 30}, {Partition: 0, PublishTime: 40}},
		{{Partition: 1, PublishTime: 10}},
		{{Partition: 2, PublishTime: 20}, {Partition: 2, PublishTime: 50}},
	}
	merged := mergePartitionFetch(parts, 100)
	wantPub := []int64{10, 20, 30, 40, 50}
	if len(merged) != len(wantPub) {
		t.Fatalf("merged %d rows, want %d", len(merged), len(wantPub))
	}
	for i, m := range merged {
		if m.PublishTime != wantPub[i] {
			t.Fatalf("row %d publishTime %d, want %d", i, m.PublishTime, wantPub[i])
		}
	}
	if capped := mergePartitionFetch(parts, 3); len(capped) != 3 || capped[0].PublishTime != 10 {
		t.Fatalf("cap: %+v", capped)
	}
	// Equal timestamps keep each partition's own order (stable sort).
	ties := [][]PulsarMessageView{
		{{Partition: 0, PublishTime: 5}, {Partition: 0, PublishTime: 5}},
		{{Partition: 1, PublishTime: 5}},
	}
	tied := mergePartitionFetch(ties, 10)
	if tied[0].Partition != 0 || tied[1].Partition != 0 || tied[2].Partition != 1 {
		t.Fatalf("stable order: %+v", tied)
	}
}


func TestKafkaBrokersFromConfig(t *testing.T) {
	cases := []struct {
		name string
		cfg  ConnectionConfig
		want []string
	}{
		{name: "dedicated list", cfg: ConnectionConfig{KafkaBrokers: "b1:9092, b2:9092"}, want: []string{"b1:9092", "b2:9092"}},
		{name: "host port fallback", cfg: ConnectionConfig{Host: "b1", Port: 9092}, want: []string{"b1:9092"}},
		{name: "newlines stripped", cfg: ConnectionConfig{KafkaBrokers: "b1:9092\nb2:9092"}, want: []string{"b1:9092", "b2:9092"}},
		{name: "empty", cfg: ConnectionConfig{}, want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := kafkaBrokersFromConfig(tc.cfg)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}
