package mgmt

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/ys-ll/uniterm/backend/session"
)

func TestEnsureGroupPathCreatesMissingLevelsOnce(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()

	out := ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: " 生产 / 应用/测试 "}))
	if out["created"] != 3 {
		t.Errorf("created = %v, want 3", out["created"])
	}
	g := out["group"].(map[string]any)
	if g["path"] != "生产/应用/测试" {
		t.Errorf("path = %v", g["path"])
	}
	if len(f.conns.Groups) != 3 || f.saves != 1 {
		t.Fatalf("groups=%d saves=%d", len(f.conns.Groups), f.saves)
	}

	out = ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: "生产/应用/测试"}))
	if out["created"] != 0 || f.saves != 1 {
		t.Errorf("second call must be a no-op: created=%v saves=%d", out["created"], f.saves)
	}

	list := ok(t)(s.toolListGroups(ctx, nil, emptyIn{}))
	roots := list["groups"].([]*groupNode)
	if len(roots) != 1 || len(roots[0].Children) != 1 || len(roots[0].Children[0].Children) != 1 {
		t.Fatalf("tree not nested: %+v", roots)
	}
	if got := roots[0].Children[0].Children[0].Path; got != "生产/应用/测试" {
		t.Errorf("leaf path = %q", got)
	}
	if list["total_groups"] != 3 {
		t.Errorf("total_groups = %v", list["total_groups"])
	}
}

func TestCreateGroupUniquifiesSiblingNames(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()

	a := ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "a"}))["group"].(map[string]any)
	a1 := ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "a"}))["group"].(map[string]any)
	a1b := ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "a"}))["group"].(map[string]any)
	if a["name"] != "a" || a1["name"] != "a (1)" || a1b["name"] != "a (2)" {
		t.Errorf("names = %v, %v, %v", a["name"], a1["name"], a1b["name"])
	}
	// The same name is fine under another parent.
	inA := ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "a", ParentPath: "a"}))["group"].(map[string]any)
	if inA["name"] != "a" || inA["path"] != "a/a" {
		t.Errorf("nested name = %v path = %v", inA["name"], inA["path"])
	}

	// Renaming onto a sibling's name uniquifies, exactly like the sidebar;
	// a free name is taken as is.
	if got := ok(t)(s.toolRenameGroup(ctx, nil, renameGroupIn{Path: "a (2)", Name: "a"}))["group"].(map[string]any)["name"]; got != "a (2)" {
		t.Errorf("rename onto a taken name = %q", got)
	}
	if got := ok(t)(s.toolRenameGroup(ctx, nil, renameGroupIn{Path: "a (1)", Name: "free"}))["group"].(map[string]any)["name"]; got != "free" {
		t.Errorf("rename to a free name = %q", got)
	}
	if len(f.conns.Groups) != 4 {
		t.Fatalf("groups = %d", len(f.conns.Groups))
	}
}

func TestMoveGroupRejectsCyclesAndReorders(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: "a/b"}))
	ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "z"})) // roots: a, z

	if _, _, err := s.toolMoveGroup(ctx, nil, moveGroupIn{Path: "a", NewParentPath: "a/b"}); err == nil {
		t.Fatal("moving a folder under its own descendant must fail")
	}
	if _, _, err := s.toolMoveGroup(ctx, nil, moveGroupIn{Path: "a", NewParentID: groupIDByPath(f.conns.Groups, "a")}); err == nil {
		t.Fatal("self parenting must fail")
	}

	// z to the front of the root level.
	ok(t)(s.toolMoveGroup(ctx, nil, moveGroupIn{Path: "z", ToRoot: true, BeforeID: groupIDByPath(f.conns.Groups, "a")}))
	if names := []string{f.conns.Groups[0].Name, f.conns.Groups[1].Name}; !slices.Equal(names, []string{"z", "a"}) {
		t.Errorf("root order = %v", names)
	}

	// a/b next to z/b is renamed "b (1)"; b back to the root keeps that name.
	ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "b", ParentPath: "z"}))
	moved := ok(t)(s.toolMoveGroup(ctx, nil, moveGroupIn{Path: "a/b", NewParentPath: "z"}))["group"].(map[string]any)
	if moved["name"] != "b (1)" || moved["path"] != "z/b (1)" {
		t.Errorf("moved = %v", moved)
	}
}

func TestDeleteGroupSemantics(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolEnsureGroupPath(ctx, nil, ensureGroupPathIn{Path: "p/sub/leaf"}))
	ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "other"}))
	gp, gs := groupIDByPath(f.conns.Groups, "p"), groupIDByPath(f.conns.Groups, "p/sub")
	f.conns.Connections = []session.ConnectionConfig{
		{ID: "c1", GroupId: parentRef(gp)}, {ID: "c2", GroupId: parentRef(gs)}, {ID: "c3", GroupId: parentRef(gs)},
	}
	where := func() map[string]string {
		out := map[string]string{}
		for _, c := range f.conns.Connections {
			out[c.ID] = groupPath(f.conns.Groups, deref(c.GroupId))
		}
		return out
	}

	// Defaults: the folder's connections become ungrouped and its subfolder
	// moves up one level.
	out := ok(t)(s.toolDeleteGroup(ctx, nil, deleteGroupIn{Path: "p/sub"}))
	at := where()
	if len(f.conns.Groups) != 3 || at["c1"] != "p" || at["c2"] != "" || at["c3"] != "" || groupPath(f.conns.Groups, groupIDByPath(f.conns.Groups, "p/leaf")) != "p/leaf" {
		t.Fatalf("after default delete: groups=%+v conns=%v", f.conns.Groups, at)
	}
	if deleted := out["deleted_connections"].([]string); len(deleted) != 0 {
		t.Errorf("default delete must not delete connections: %v", deleted)
	}

	// delete_all removes the subtree and everything inside it.
	out = ok(t)(s.toolDeleteGroup(ctx, nil, deleteGroupIn{Path: "p", Children: "delete_all"}))
	if len(f.conns.Groups) != 1 || len(f.conns.Connections) != 2 || where()["c2"] != "" {
		t.Fatalf("delete_all left groups=%+v conns=%v", f.conns.Groups, where())
	}
	if deleted := out["deleted_groups"].([]string); len(deleted) != 2 {
		t.Errorf("deleted_groups = %v", deleted)
	}

	if _, _, err := s.toolDeleteGroup(ctx, nil, deleteGroupIn{Path: "other", Connections: "nope"}); err == nil {
		t.Fatal("unknown connections action must fail")
	}
}

func TestMoveConnectionsOrdersAndUngroups(t *testing.T) {
	s, f := newTestServer(t)
	ctx := context.Background()
	ok(t)(s.toolCreateGroup(ctx, nil, createGroupIn{Name: "g"}))
	g := groupIDByPath(f.conns.Groups, "g")
	f.conns.Connections = []session.ConnectionConfig{
		{ID: "c1", GroupId: parentRef(g)}, {ID: "c2", GroupId: parentRef(g)}, {ID: "c3"}, {ID: "c4", GroupId: parentRef(g)},
	}

	out := ok(t)(s.toolMoveConnections(ctx, nil, moveConnectionsIn{IDs: []string{"c3", "nope"}, Path: "g", BeforeID: "c2"}))
	if !slices.Equal(connIDs(f.conns.Connections), []string{"c1", "c3", "c2", "c4"}) {
		t.Errorf("order = %v", connIDs(f.conns.Connections))
	}
	if moved := out["moved"].([]string); !slices.Equal(moved, []string{"c3"}) {
		t.Errorf("moved = %v", moved)
	}
	if nf := out["not_found"].([]string); !slices.Equal(nf, []string{"nope"}) {
		t.Errorf("not_found = %v", nf)
	}

	// Without a target folder the connections become ungrouped; a missing
	// path is created on the fly.
	ok(t)(s.toolMoveConnections(ctx, nil, moveConnectionsIn{IDs: []string{"c1", "c2"}}))
	ok(t)(s.toolMoveConnections(ctx, nil, moveConnectionsIn{IDs: []string{"c4"}, Path: "new/dir"}))
	where := map[string]string{}
	for _, c := range f.conns.Connections {
		where[c.ID] = groupPath(f.conns.Groups, deref(c.GroupId))
	}
	if where["c1"] != "" || where["c2"] != "" || where["c4"] != "new/dir" || where["c3"] != "g" {
		t.Errorf("after the moves = %v", where)
	}
	if _, _, err := s.toolMoveConnections(ctx, nil, moveConnectionsIn{IDs: []string{"c1"}, BeforeID: "ghost"}); err == nil {
		t.Fatal("unknown before_id must fail")
	}
}

func TestGroupPathHelpers(t *testing.T) {
	groups := []session.ConnectionGroup{
		{ID: "a", Name: "a"}, {ID: "ab", Name: "b", ParentId: parentRef("a")}, {ID: "x", Name: "x", ParentId: parentRef("missing")},
	}
	if got := groupPath(groups, "ab"); got != "a/b" {
		t.Errorf("path = %q", got)
	}
	if got := groupPath(groups, "x"); got != "x" {
		t.Errorf("orphan path = %q", got)
	}
	if _, err := groupByPath(groups, "a/zzz"); err == nil || !strings.Contains(err.Error(), `no folder "zzz" under "a"`) {
		t.Errorf("missing segment error = %v", err)
	}
	roots, ungrouped := buildGroupTree(groups, []session.ConnectionConfig{{ID: "c"}})
	if len(roots) != 2 || roots[0].Children[0].Name != "b" || ungrouped != 1 {
		t.Errorf("tree = %+v ungrouped=%d", roots, ungrouped)
	}
}
