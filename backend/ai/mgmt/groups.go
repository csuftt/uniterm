package mgmt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/session"
)

// ── Folder tree helpers ─────────────────────────────────────────────
//
// The folder tree is an adjacency list (ConnectionGroup.ParentId, nil = root)
// and display order is the array order, exactly like the frontend's
// connectionStore. The rules below mirror that store so a tree edited by the
// AI behaves like one edited in the sidebar.

type emptyIn struct{}

func groupIndex(groups []session.ConnectionGroup, id string) int {
	for i := range groups {
		if groups[i].ID == id {
			return i
		}
	}
	return -1
}

// splitGroupPath splits "a/b/c" into trimmed, non-empty segments.
func splitGroupPath(path string) ([]string, error) {
	parts := strings.Split(path, "/")
	segs := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = trim(p); p != "" {
			segs = append(segs, p)
		}
	}
	if len(segs) == 0 {
		return nil, fmt.Errorf("group path %q is empty", path)
	}
	return segs, nil
}

// groupPath is the slash-separated path of a group ("" when unknown). A
// broken parent chain stops at the missing ancestor instead of looping.
func groupPath(groups []session.ConnectionGroup, id string) string {
	var segs []string
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		i := groupIndex(groups, id)
		if i < 0 {
			break
		}
		segs = append([]string{groups[i].Name}, segs...)
		id = deref(groups[i].ParentId)
	}
	return strings.Join(segs, "/")
}

// groupByPath resolves a group path to its index, naming the first segment
// that does not exist.
func groupByPath(groups []session.ConnectionGroup, path string) (int, error) {
	segs, err := splitGroupPath(path)
	if err != nil {
		return -1, err
	}
	idx := -1
	for _, seg := range segs {
		found := -1
		for i := range groups {
			if groups[i].Name == seg && sameRef(groups[i].ParentId, parentRefAt(groups, idx)) {
				found = i
				break
			}
		}
		if found < 0 {
			return -1, fmt.Errorf("group path %q not found: no folder %q under %s", path, seg, parentName(groups, idx))
		}
		idx = found
	}
	return idx, nil
}

// parentRefAt returns a copy of groups[idx]'s id as a parent reference (nil
// for the root level). A copy, never a pointer into the slice: later appends
// may move the backing array.
func parentRefAt(groups []session.ConnectionGroup, idx int) *string {
	if idx < 0 {
		return nil
	}
	id := groups[idx].ID
	return &id
}

func parentName(groups []session.ConnectionGroup, idx int) string {
	if idx < 0 {
		return "the root"
	}
	return fmt.Sprintf("%q", groupPath(groups, groups[idx].ID))
}

// resolveGroupRef finds a group given either its id or its path.
func resolveGroupRef(groups []session.ConnectionGroup, groupID, path string) (int, error) {
	if groupID != "" {
		if i := groupIndex(groups, groupID); i >= 0 {
			return i, nil
		}
		return -1, fmt.Errorf("group %q not found (see list_groups)", groupID)
	}
	if path != "" {
		return groupByPath(groups, path)
	}
	return -1, errors.New("provide group_id or path")
}

// uniqueGroupName returns base, or "base (n)", so a group never shares a name
// with a sibling — the rule the sidebar's rename dialog applies.
func uniqueGroupName(groups []session.ConnectionGroup, base string, parent *string, excludeID string) string {
	siblings := map[string]bool{}
	for i := range groups {
		if groups[i].ID != excludeID && sameRef(groups[i].ParentId, parent) {
			siblings[groups[i].Name] = true
		}
	}
	if !siblings[base] {
		return base
	}
	for n := 1; ; n++ {
		if name := fmt.Sprintf("%s (%d)", base, n); !siblings[name] {
			return name
		}
	}
}

// ensureGroupPath makes every level of path exist, reusing the groups that
// already do, and returns the deepest one's index plus how many were created.
func ensureGroupPath(data *session.ConnectionStoreData, path string) (int, int, error) {
	segs, err := splitGroupPath(path)
	if err != nil {
		return -1, 0, err
	}
	idx, created := -1, 0
	for _, seg := range segs {
		parent := parentRefAt(data.Groups, idx)
		next := -1
		for i := range data.Groups {
			if data.Groups[i].Name == seg && sameRef(data.Groups[i].ParentId, parent) {
				next = i
				break
			}
		}
		if next < 0 {
			data.Groups = append(data.Groups, session.ConnectionGroup{ID: newID("grp"), Name: seg, ParentId: parent})
			next = len(data.Groups) - 1
			created++
		}
		idx = next
	}
	return idx, created, nil
}

// resolveOrCreateGroup returns the group a connection should belong to: the
// group at path (missing levels created), the group with groupID, or none.
func resolveOrCreateGroup(data *session.ConnectionStoreData, groupID, path string) (*string, error) {
	idx := -1
	switch {
	case path != "":
		var err error
		if idx, _, err = ensureGroupPath(data, path); err != nil {
			return nil, err
		}
	case groupID != "":
		var err error
		if idx, err = resolveGroupRef(data.Groups, groupID, ""); err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	return parentRefAt(data.Groups, idx), nil
}

// descendantIDs is the set of rootID plus every group below it.
func descendantIDs(groups []session.ConnectionGroup, rootID string) map[string]bool {
	out := map[string]bool{rootID: true}
	for changed := true; changed; {
		changed = false
		for i := range groups {
			if p := groups[i].ParentId; p != nil && out[*p] && !out[groups[i].ID] {
				out[groups[i].ID] = true
				changed = true
			}
		}
	}
	return out
}

// isDescendant reports whether targetID is inside ancestorID's subtree.
func isDescendant(groups []session.ConnectionGroup, ancestorID, targetID string) bool {
	return targetID != ancestorID && descendantIDs(groups, ancestorID)[targetID]
}

// insertGroup places a group before beforeID, or after the last child of
// parent when beforeID is empty or unknown.
func insertGroup(groups []session.ConnectionGroup, g session.ConnectionGroup, beforeID string) []session.ConnectionGroup {
	insertAt := len(groups)
	if beforeID != "" {
		if i := groupIndex(groups, beforeID); i >= 0 {
			insertAt = i
		}
	}
	return slices.Insert(slices.Clone(groups), insertAt, g)
}

// moveGroup reparents a group and places it before beforeID (or after the
// parent's last child), mirroring connectionStore.moveGroup. It rejects moves
// that would make the tree cyclic.
func moveGroup(groups []session.ConnectionGroup, groupID string, newParent *string, beforeID string) ([]session.ConnectionGroup, string, error) {
	from := groupIndex(groups, groupID)
	if from < 0 {
		return groups, "", fmt.Errorf("group %q not found (see list_groups)", groupID)
	}
	if newParent != nil {
		if *newParent == groupID {
			return groups, "", errors.New("a folder cannot be inside itself")
		}
		if isDescendant(groups, groupID, *newParent) {
			return groups, "", errors.New("a folder cannot be moved inside one of its own subfolders")
		}
	}
	g := groups[from]
	g.ParentId = newParent
	g.Name = uniqueGroupName(groups, g.Name, newParent, groupID)
	rest := slices.Delete(slices.Clone(groups), from, from+1)
	insertAt := len(rest)
	if beforeID != "" && beforeID != groupID {
		if i := groupIndex(rest, beforeID); i >= 0 {
			insertAt = i
		}
	} else {
		for i := range rest {
			if sameRef(rest[i].ParentId, newParent) {
				insertAt = i + 1
			}
		}
	}
	return slices.Insert(rest, insertAt, g), g.Name, nil
}

// moveConnections moves the given connections into target (nil = ungrouped)
// and places them, in their current relative order, right before beforeID or
// after the last connection already in target — connectionStore.moveConnections.
func moveConnections(conns []session.ConnectionConfig, ids []string, target *string, beforeID string) ([]session.ConnectionConfig, int) {
	moving := idSet(ids)
	var moved []session.ConnectionConfig
	for _, c := range conns {
		if moving[c.ID] {
			c.GroupId = target
			moved = append(moved, c)
		}
	}
	if len(moved) == 0 {
		return conns, 0
	}
	rest := make([]session.ConnectionConfig, 0, len(conns)-len(moved))
	for _, c := range conns {
		if !moving[c.ID] {
			rest = append(rest, c)
		}
	}
	insertAt := len(rest)
	if beforeID != "" && !moving[beforeID] {
		if i := slices.IndexFunc(rest, func(c session.ConnectionConfig) bool { return c.ID == beforeID }); i >= 0 {
			insertAt = i
		}
	} else {
		for i := range rest {
			if sameRef(rest[i].GroupId, target) {
				insertAt = i + 1
			}
		}
	}
	return slices.Insert(rest, insertAt, moved...), len(moved)
}

// groupNode is one folder in list_groups' tree.
type groupNode struct {
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Path            string       `json:"path"`
	ConnectionCount int          `json:"connection_count"`
	Children        []*groupNode `json:"children,omitempty"`
}

// buildGroupTree nests the groups (a group whose parent is missing shows as a
// root, like the sidebar) and counts each group's direct connections.
func buildGroupTree(groups []session.ConnectionGroup, conns []session.ConnectionConfig) ([]*groupNode, int) {
	nodes := make(map[string]*groupNode, len(groups))
	for i := range groups {
		nodes[groups[i].ID] = &groupNode{ID: groups[i].ID, Name: groups[i].Name, Path: groupPath(groups, groups[i].ID)}
	}
	roots := []*groupNode{}
	for i := range groups {
		n := nodes[groups[i].ID]
		if p := groups[i].ParentId; p != nil {
			if parent, ok := nodes[*p]; ok {
				parent.Children = append(parent.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	ungrouped := 0
	for _, c := range conns {
		if n, ok := nodes[deref(c.GroupId)]; ok {
			n.ConnectionCount++
		} else {
			ungrouped++
		}
	}
	return roots, ungrouped
}

func groupView(groups []session.ConnectionGroup, idx int) map[string]any {
	g := groups[idx]
	return map[string]any{"id": g.ID, "name": g.Name, "path": groupPath(groups, g.ID), "parent_id": deref(g.ParentId)}
}

// ── Tools ───────────────────────────────────────────────────────────

func (s *Server) registerGroupTools(srv *mcp.Server) {
	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "list_groups",
		Description: "List the connection folder tree with each folder's id, path and direct connection count. The other folder tools take a folder by path (\"生产/数据库\") or by group_id.",
	}, true, false), s.toolListGroups)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "ensure_group_path",
		Description: "Make sure a folder path exists, creating the missing levels (\"生产/应用/测试\" creates all three). Returns the deepest folder's id and path. create_connection and move_connections also create a missing path themselves.",
	}, false, false), s.toolEnsureGroupPath)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_group",
		Description: "Create one folder. When a sibling already has that name the new folder becomes \"name (1)\" and so on, as in the UI.",
	}, false, false), s.toolCreateGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "rename_group",
		Description: "Rename a folder. When a sibling already has the new name it becomes \"name (1)\" and so on; the final name is returned.",
	}, false, false), s.toolRenameGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "move_group",
		Description: "Move a folder to another parent (new_parent_path or new_parent_id, or to_root=true for the top level) and/or place it in front of a sibling (before_id). Moving a folder inside its own subtree is rejected.",
	}, false, false), s.toolMoveGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_group",
		Description: "Delete a folder permanently. connections: \"move_out\" (default) keeps its connections ungrouped or \"delete\" deletes them too. children: \"move_up\" (default) keeps subfolders or \"delete_all\" deletes the whole subtree.",
	}, false, true), s.toolDeleteGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "move_connections",
		Description: "Move connections into a folder (missing levels of path are created), or out of every folder when group_id and path are both omitted. before_id places them right in front of that connection.",
	}, false, false), s.toolMoveConnections)
}

func (s *Server) toolListGroups(_ context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadConnections()
	if err != nil {
		return nil, nil, err
	}
	roots, ungrouped := buildGroupTree(data.Groups, data.Connections)
	return nil, map[string]any{"groups": roots, "total_groups": len(data.Groups), "ungrouped_connections": ungrouped}, nil
}

type ensureGroupPathIn struct {
	Path string `json:"path" jsonschema:"Folder path such as \"生产/应用/测试\""`
}

func (s *Server) toolEnsureGroupPath(_ context.Context, _ *mcp.CallToolRequest, in ensureGroupPathIn) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		idx, created, err := ensureGroupPath(&data, in.Path)
		if err != nil {
			return err
		}
		if created > 0 {
			if err := s.env.SaveConnections(data); err != nil {
				return err
			}
		}
		out = map[string]any{"group": groupView(data.Groups, idx), "created": created}
		if created > 0 {
			s.changed("ensure_group_path", fmt.Sprintf("created folders: %q (%d new)", groupPath(data.Groups, data.Groups[idx].ID), created), data.Groups[idx].ID)
		}
		return nil
	})
	return nil, out, err
}

type createGroupIn struct {
	Name       string `json:"name" jsonschema:"Folder name. Required."`
	ParentID   string `json:"parent_id,omitempty" jsonschema:"Parent folder id. Omit for the top level."`
	ParentPath string `json:"parent_path,omitempty" jsonschema:"Parent folder path. Omit for the top level."`
	BeforeID   string `json:"before_id,omitempty" jsonschema:"Place the new folder in front of this sibling. Omit to add it last."`
}

func (s *Server) toolCreateGroup(_ context.Context, _ *mcp.CallToolRequest, in createGroupIn) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		parentIdx := -1
		if in.ParentID != "" || in.ParentPath != "" {
			if parentIdx, err = resolveGroupRef(data.Groups, in.ParentID, in.ParentPath); err != nil {
				return err
			}
		}
		name := trim(in.Name)
		if name == "" {
			return errors.New("name is required")
		}
		parent := parentRefAt(data.Groups, parentIdx)
		g := session.ConnectionGroup{ID: newID("grp"), Name: uniqueGroupName(data.Groups, name, parent, ""), ParentId: parent}
		data.Groups = insertGroup(data.Groups, g, in.BeforeID)
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		out = map[string]any{"group": groupView(data.Groups, groupIndex(data.Groups, g.ID))}
		s.changed("create_group", fmt.Sprintf("created folder: %q", groupPath(data.Groups, g.ID)), g.ID)
		return nil
	})
	return nil, out, err
}

type renameGroupIn struct {
	GroupID string `json:"group_id,omitempty" jsonschema:"Folder id from list_groups"`
	Path    string `json:"path,omitempty" jsonschema:"Folder path. Either group_id or path."`
	Name    string `json:"name" jsonschema:"New name. Required."`
}

func (s *Server) toolRenameGroup(_ context.Context, _ *mcp.CallToolRequest, in renameGroupIn) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		idx, err := resolveGroupRef(data.Groups, in.GroupID, in.Path)
		if err != nil {
			return err
		}
		name := trim(in.Name)
		if name == "" {
			return errors.New("name is required")
		}
		from := groupPath(data.Groups, data.Groups[idx].ID)
		g := data.Groups[idx]
		g.Name = uniqueGroupName(data.Groups, name, g.ParentId, g.ID)
		data.Groups[idx] = g
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		out = map[string]any{"group": groupView(data.Groups, idx)}
		s.changed("rename_group", fmt.Sprintf("renamed folder: %q -> %q", from, g.Name), g.ID)
		return nil
	})
	return nil, out, err
}

type moveGroupIn struct {
	GroupID       string `json:"group_id,omitempty" jsonschema:"Folder id from list_groups"`
	Path          string `json:"path,omitempty" jsonschema:"Folder path. Either group_id or path."`
	NewParentID   string `json:"new_parent_id,omitempty" jsonschema:"New parent folder id. Omit to keep the current parent."`
	NewParentPath string `json:"new_parent_path,omitempty" jsonschema:"New parent folder path. Must already exist (call ensure_group_path first). Omit to keep the current parent."`
	ToRoot        bool   `json:"to_root,omitempty" jsonschema:"Move the folder to the top level."`
	BeforeID      string `json:"before_id,omitempty" jsonschema:"Place it in front of this folder. Omit to add it last among its siblings."`
}

func (s *Server) toolMoveGroup(_ context.Context, _ *mcp.CallToolRequest, in moveGroupIn) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		idx, err := resolveGroupRef(data.Groups, in.GroupID, in.Path)
		if err != nil {
			return err
		}
		if in.ToRoot && (in.NewParentID != "" || in.NewParentPath != "") {
			return errors.New("to_root cannot be combined with new_parent_id or new_parent_path")
		}
		var newParent *string
		switch {
		case in.ToRoot:
		case in.NewParentID != "" || in.NewParentPath != "":
			p, err := resolveGroupRef(data.Groups, in.NewParentID, in.NewParentPath)
			if err != nil {
				return err
			}
			id := data.Groups[p].ID
			newParent = &id
		}
		id := data.Groups[idx].ID
		from := groupPath(data.Groups, id)
		data.Groups, _, err = moveGroup(data.Groups, id, newParent, in.BeforeID)
		if err != nil {
			return err
		}
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		out = map[string]any{"group": groupView(data.Groups, groupIndex(data.Groups, id))}
		s.changed("move_group", fmt.Sprintf("moved folder: %q -> %q", from, groupPath(data.Groups, id)), id)
		return nil
	})
	return nil, out, err
}

type deleteGroupIn struct {
	GroupID     string `json:"group_id,omitempty" jsonschema:"Folder id from list_groups"`
	Path        string `json:"path,omitempty" jsonschema:"Folder path. Either group_id or path."`
	Connections string `json:"connections,omitempty" jsonschema:"move_out (default) or delete"`
	Children    string `json:"children,omitempty" jsonschema:"move_up (default) or delete_all"`
}

func (s *Server) toolDeleteGroup(_ context.Context, _ *mcp.CallToolRequest, in deleteGroupIn) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		idx, err := resolveGroupRef(data.Groups, in.GroupID, in.Path)
		if err != nil {
			return err
		}
		connAction, childAction := trim(in.Connections), trim(in.Children)
		if connAction == "" {
			connAction = "move_out"
		}
		if childAction == "" {
			childAction = "move_up"
		}
		if connAction != "move_out" && connAction != "delete" {
			return fmt.Errorf("connections must be move_out or delete (got %q)", in.Connections)
		}
		if childAction != "move_up" && childAction != "delete_all" {
			return fmt.Errorf("children must be move_up or delete_all (got %q)", in.Children)
		}
		target := data.Groups[idx]
		path := groupPath(data.Groups, target.ID)
		deletedGroups, deletedConns := []string{}, []string{}
		if childAction == "delete_all" {
			gone := descendantIDs(data.Groups, target.ID)
			for _, g := range data.Groups {
				if gone[g.ID] {
					deletedGroups = append(deletedGroups, groupPath(data.Groups, g.ID))
				}
			}
			keptConns := data.Connections[:0:0]
			for _, c := range data.Connections {
				if gone[deref(c.GroupId)] {
					deletedConns = append(deletedConns, c.Name)
				} else {
					keptConns = append(keptConns, c)
				}
			}
			keptGroups := data.Groups[:0:0]
			for _, g := range data.Groups {
				if !gone[g.ID] {
					keptGroups = append(keptGroups, g)
				}
			}
			data.Connections, data.Groups = keptConns, keptGroups
		} else {
			for i := range data.Groups {
				if data.Groups[i].ParentId != nil && *data.Groups[i].ParentId == target.ID {
					data.Groups[i].ParentId = target.ParentId
				}
			}
			if connAction == "delete" {
				kept := data.Connections[:0:0]
				for _, c := range data.Connections {
					if deref(c.GroupId) == target.ID {
						deletedConns = append(deletedConns, c.Name)
					} else {
						kept = append(kept, c)
					}
				}
				data.Connections = kept
			} else {
				for i := range data.Connections {
					if data.Connections[i].GroupId != nil && *data.Connections[i].GroupId == target.ID {
						data.Connections[i].GroupId = nil
					}
				}
			}
			data.Groups = slices.Delete(slices.Clone(data.Groups), idx, idx+1)
			deletedGroups = append(deletedGroups, path)
		}
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		out = map[string]any{"deleted_groups": deletedGroups, "deleted_connections": deletedConns}
		s.changed("delete_group", fmt.Sprintf("deleted folder: %q (%d connections deleted)", path, len(deletedConns)), target.ID)
		return nil
	})
	return nil, out, err
}

type moveConnectionsIn struct {
	IDs      []string `json:"ids" jsonschema:"Connection ids from list_connections"`
	GroupID  string   `json:"group_id,omitempty" jsonschema:"Target folder id. Omit both to make the connections ungrouped."`
	Path     string   `json:"path,omitempty" jsonschema:"Target folder path. Missing levels are created. Omit both to make the connections ungrouped."`
	BeforeID string   `json:"before_id,omitempty" jsonschema:"Place the moved connections right in front of this connection. Omit to add them last in the folder."`
}

func (s *Server) toolMoveConnections(_ context.Context, _ *mcp.CallToolRequest, in moveConnectionsIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.IDs) == 0 {
		return nil, nil, errors.New("ids is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadConnections()
		if err != nil {
			return err
		}
		if before := trim(in.BeforeID); before != "" && connectionIndex(data.Connections, before) < 0 {
			return fmt.Errorf("before_id %q is not a saved connection", before)
		}
		moved, notFound := []string{}, []string{}
		for _, id := range in.IDs {
			if connectionIndex(data.Connections, id) >= 0 {
				moved = append(moved, id)
			} else {
				notFound = append(notFound, id)
			}
		}
		if len(moved) == 0 {
			out = map[string]any{"moved": moved, "not_found": notFound}
			return nil
		}
		target, err := resolveOrCreateGroup(&data, in.GroupID, in.Path)
		if err != nil {
			return err
		}
		data.Connections, _ = moveConnections(data.Connections, moved, target, in.BeforeID)
		if err := s.env.SaveConnections(data); err != nil {
			return err
		}
		out = map[string]any{"moved": moved, "not_found": notFound, "group": groupRefView(data.Groups, target)}
		s.changed("move_connections", fmt.Sprintf("moved %d connections: %s", len(moved), groupRefName(data.Groups, target)), "")
		return nil
	})
	return nil, out, err
}

func groupRefView(groups []session.ConnectionGroup, target *string) map[string]any {
	if target == nil {
		return nil
	}
	if idx := groupIndex(groups, *target); idx >= 0 {
		return groupView(groups, idx)
	}
	return map[string]any{"id": *target}
}

func groupRefName(groups []session.ConnectionGroup, target *string) string {
	if target == nil {
		return "no folder"
	}
	return fmt.Sprintf("%q", groupPath(groups, *target))
}
