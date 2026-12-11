package session

import (
	"strings"
	"testing"
)

func TestRedisStream(t *testing.T) {
	mr := newTestRedis(t, "")
	s := newTestSession(t, mr, "")

	id1, err := s.StreamAdd("st", "", []FieldEntry{{Field: "f", Value: "v1"}, {Field: "g", Value: "1"}})
	if err != nil || id1 == "" {
		t.Fatalf("xadd: %q %v", id1, err)
	}
	id2, err := s.StreamAdd("st", "", []FieldEntry{{Field: "f", Value: "v2"}})
	if err != nil {
		t.Fatalf("xadd 2: %v", err)
	}

	// Pages run oldest first; the exclusive "(id" start continues after it.
	page, err := s.StreamRange("st", "", 1)
	if err != nil || page.Total != 2 || len(page.Entries) != 1 || page.Done || page.Next != "("+id1 {
		t.Fatalf("first page: %+v %v", page, err)
	}
	if e := page.Entries[0]; e.ID != id1 || len(e.Fields) != 2 || e.Fields[1].Field != "g" || e.Fields[1].Value != "1" {
		t.Fatalf("first entry: %+v", e)
	}
	if page, err = s.StreamRange("st", page.Next, 100); err != nil || len(page.Entries) != 1 || page.Entries[0].ID != id2 || !page.Done {
		t.Fatalf("second page: %+v %v", page, err)
	}

	// Consumer groups and their consumers.
	if err = s.StreamGroupCreate("st", "g", "0"); err != nil {
		t.Fatalf("xgroup create: %v", err)
	}
	if err = s.StreamGroupCreate("st", "g2", ""); err != nil {
		t.Fatalf("xgroup create (default id): %v", err)
	}
	groups, err := s.StreamGroups("st")
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups: %+v %v", groups, err)
	}
	if groups[0].Name == "" || groups[0].LastDelivered == "" {
		t.Fatalf("group fields not parsed: %+v", groups[0])
	}
	if _, err = s.Execute([]string{"XREADGROUP", "GROUP", "g", "c1", "COUNT", "1", "STREAMS", "st", ">"}); err != nil {
		t.Fatalf("xreadgroup: %v", err)
	}
	consumers, err := s.StreamConsumers("st", "g")
	if err != nil || len(consumers) != 1 || consumers[0].Name != "c1" || consumers[0].Pending != 1 {
		t.Fatalf("consumers: %+v %v", consumers, err)
	}
	if _, err = s.StreamConsumers("st", "nope"); err == nil {
		t.Fatal("consumers of a missing group must fail")
	}

	// Delete one entry, destroy one group.
	if err = s.StreamDeleteEntry("st", id1); err != nil {
		t.Fatalf("xdel: %v", err)
	}
	if page, err = s.StreamRange("st", "", 100); err != nil || page.Total != 1 {
		t.Fatalf("after xdel: %+v %v", page, err)
	}
	if err = s.StreamGroupDestroy("st", "g2"); err != nil {
		t.Fatalf("xgroup destroy: %v", err)
	}
	if groups, err = s.StreamGroups("st"); err != nil || len(groups) != 1 {
		t.Fatalf("groups after destroy: %+v %v", groups, err)
	}

	// Edge cases.
	if _, err = s.StreamAdd("st", "", nil); err == nil {
		t.Fatal("xadd without fields must fail")
	}
	if page, err = s.StreamRange("missing", "", 10); err != nil || page.Total != 0 || !page.Done {
		t.Fatalf("missing stream: %+v %v", page, err)
	}
	if err = s.StreamGroupCreate("st", "g", "0"); err == nil || !strings.Contains(strings.ToLower(err.Error()), "busygroup") {
		t.Fatalf("duplicate group must fail with BUSYGROUP, got %v", err)
	}
}
