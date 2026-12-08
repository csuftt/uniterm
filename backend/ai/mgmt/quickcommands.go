package mgmt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ys-ll/uniterm/backend/store"
)

// ── Quick commands ─────────────────────────────────────────────────
//
// Groups and commands each carry a sortOrder; the panel sorts by it. New
// records go last in their group (max + 1), and a reorder renumbers the whole
// group so the order stays contiguous.

type quickCommandView struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Remark    string `json:"remark,omitempty"`
	Command   string `json:"command"`
	GroupID   string `json:"group_id,omitempty"`
	SortOrder int    `json:"sort_order"`
}

type quickCommandGroupView struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Commands []quickCommandView `json:"commands"`
}

func quickGroupIndex(groups []store.QuickCommandGroup, id string) int {
	return slices.IndexFunc(groups, func(g store.QuickCommandGroup) bool { return g.ID == id })
}

func quickCommandIndex(cmds []store.QuickCommand, id string) int {
	return slices.IndexFunc(cmds, func(c store.QuickCommand) bool { return c.ID == id })
}

func quickCommandViewOf(c store.QuickCommand) quickCommandView {
	return quickCommandView{ID: c.ID, Name: c.Name, Remark: c.Remark, Command: c.Command, GroupID: c.GroupID, SortOrder: c.SortOrder}
}

// quickCommandsIn returns the commands of one group in display order (a copy).
func quickCommandsIn(cmds []store.QuickCommand, groupID string) []store.QuickCommand {
	out := []store.QuickCommand{}
	for _, c := range cmds {
		if c.GroupID == groupID {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b store.QuickCommand) int { return a.SortOrder - b.SortOrder })
	return out
}

func sortedQuickGroups(groups []store.QuickCommandGroup) []store.QuickCommandGroup {
	out := slices.Clone(groups)
	slices.SortStableFunc(out, func(a, b store.QuickCommandGroup) int { return a.SortOrder - b.SortOrder })
	return out
}

// nextSortOrder is one past the highest sortOrder of a group's members, so a
// new or moved-in record lands last.
func nextSortOrder[T any](items []T, inGroup func(T) bool, order func(T) int) int {
	next := 0
	for _, it := range items {
		if inGroup(it) && order(it) >= next {
			next = order(it) + 1
		}
	}
	return next
}

// reorderQuickCommand places the command right before beforeID inside its
// group (last when beforeID is empty) and renumbers the group 0..n-1.
func reorderQuickCommand(cmds []store.QuickCommand, id, beforeID string) {
	idx := quickCommandIndex(cmds, id)
	if idx < 0 {
		return
	}
	order := []string{}
	for _, c := range quickCommandsIn(cmds, cmds[idx].GroupID) {
		if c.ID != id {
			order = append(order, c.ID)
		}
	}
	at := len(order)
	if beforeID != "" {
		if i := slices.Index(order, beforeID); i >= 0 {
			at = i
		}
	}
	order = slices.Insert(order, at, id)
	for i, cid := range order {
		if j := quickCommandIndex(cmds, cid); j >= 0 {
			cmds[j].SortOrder = i
		}
	}
}

func (s *Server) registerQuickCommandTools(srv *mcp.Server) {
	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "list_quick_commands",
		Description: "List the quick-command groups and their commands in display order (plus the ungrouped ones), optionally filtered by group or search.",
	}, true, false), s.toolListQuickCommands)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_command_group",
		Description: "Create a quick-command group (a tab in the quick-commands panel).",
	}, false, false), s.toolCreateCommandGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "rename_command_group",
		Description: "Rename a quick-command group.",
	}, false, false), s.toolRenameCommandGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "create_quick_commands",
		Description: "Create one or more quick commands in a single call (all-or-nothing). Prefer it over repeated calls when adding several.",
	}, false, false), s.toolCreateQuickCommands)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "update_quick_command",
		Description: "Change a quick command's name, command text, note or group, or move it in front of another command (before_id).",
	}, false, false), s.toolUpdateQuickCommand)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_command_group",
		Description: "Delete a quick-command group. commands: \"move_out\" (default) keeps its commands ungrouped or \"delete\" deletes them too.",
	}, false, true), s.toolDeleteCommandGroup)

	mcp.AddTool(srv, annotate(&mcp.Tool{
		Name:        "delete_quick_commands",
		Description: "Delete quick commands by id.",
	}, false, true), s.toolDeleteQuickCommands)
}

type listQuickCommandsIn struct {
	GroupID string `json:"group_id,omitempty" jsonschema:"Only this group."`
	Search  string `json:"search,omitempty" jsonschema:"Case-insensitive match on name, command text or note."`
}

func (s *Server) toolListQuickCommands(_ context.Context, _ *mcp.CallToolRequest, in listQuickCommandsIn) (*mcp.CallToolResult, map[string]any, error) {
	data, err := s.env.LoadQuickCommands()
	if err != nil {
		return nil, nil, err
	}
	needle := strings.ToLower(trim(in.Search))
	match := func(c store.QuickCommand) bool {
		return needle == "" || strings.Contains(strings.ToLower(c.Name), needle) ||
			strings.Contains(strings.ToLower(c.Command), needle) || strings.Contains(strings.ToLower(c.Remark), needle)
	}
	groups := []quickCommandGroupView{}
	for _, g := range sortedQuickGroups(data.Groups) {
		if in.GroupID != "" && g.ID != in.GroupID {
			continue
		}
		view := quickCommandGroupView{ID: g.ID, Name: g.Name, Commands: []quickCommandView{}}
		for _, c := range quickCommandsIn(data.Commands, g.ID) {
			if match(c) {
				view.Commands = append(view.Commands, quickCommandViewOf(c))
			}
		}
		if needle != "" && len(view.Commands) == 0 {
			continue
		}
		groups = append(groups, view)
	}
	ungrouped := []quickCommandView{}
	if in.GroupID == "" {
		for _, c := range quickCommandsIn(data.Commands, "") {
			if match(c) {
				ungrouped = append(ungrouped, quickCommandViewOf(c))
			}
		}
	}
	return nil, map[string]any{"groups": groups, "ungrouped": ungrouped}, nil
}

type nameOnlyIn struct {
	Name string `json:"name" jsonschema:"Name. Required."`
}

func (s *Server) toolCreateCommandGroup(_ context.Context, _ *mcp.CallToolRequest, in nameOnlyIn) (*mcp.CallToolResult, map[string]any, error) {
	name := trim(in.Name)
	if name == "" {
		return nil, nil, errors.New("name is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadQuickCommands()
		if err != nil {
			return err
		}
		g := store.QuickCommandGroup{ID: newID("qcg"), Name: name, SortOrder: nextSortOrder(data.Groups, func(store.QuickCommandGroup) bool { return true }, func(g store.QuickCommandGroup) int { return g.SortOrder })}
		data.Groups = append(data.Groups, g)
		if err := s.env.SaveQuickCommands(data); err != nil {
			return err
		}
		out = map[string]any{"group": map[string]any{"id": g.ID, "name": g.Name}}
		s.changed("create_command_group", fmt.Sprintf("created command group: %q", g.Name), g.ID)
		return nil
	})
	return nil, out, err
}

type renameCommandGroupIn struct {
	GroupID string `json:"group_id" jsonschema:"Group id from list_quick_commands"`
	Name    string `json:"name" jsonschema:"New name. Required."`
}

func (s *Server) toolRenameCommandGroup(_ context.Context, _ *mcp.CallToolRequest, in renameCommandGroupIn) (*mcp.CallToolResult, map[string]any, error) {
	name := trim(in.Name)
	if name == "" {
		return nil, nil, errors.New("name is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadQuickCommands()
		if err != nil {
			return err
		}
		idx := quickGroupIndex(data.Groups, in.GroupID)
		if idx < 0 {
			return fmt.Errorf("command group %q not found (see list_quick_commands)", in.GroupID)
		}
		from := data.Groups[idx].Name
		data.Groups[idx].Name = name
		if err := s.env.SaveQuickCommands(data); err != nil {
			return err
		}
		out = map[string]any{"group": map[string]any{"id": data.Groups[idx].ID, "name": name}}
		s.changed("rename_command_group", fmt.Sprintf("renamed command group: %q -> %q", from, name), data.Groups[idx].ID)
		return nil
	})
	return nil, out, err
}

type deleteCommandGroupIn struct {
	GroupID  string `json:"group_id" jsonschema:"Group id from list_quick_commands"`
	Commands string `json:"commands,omitempty" jsonschema:"move_out (default) or delete"`
}

func (s *Server) toolDeleteCommandGroup(_ context.Context, _ *mcp.CallToolRequest, in deleteCommandGroupIn) (*mcp.CallToolResult, map[string]any, error) {
	action := trim(in.Commands)
	if action == "" {
		action = "move_out"
	}
	if action != "move_out" && action != "delete" {
		return nil, nil, fmt.Errorf("commands must be move_out or delete (got %q)", in.Commands)
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadQuickCommands()
		if err != nil {
			return err
		}
		idx := quickGroupIndex(data.Groups, in.GroupID)
		if idx < 0 {
			return fmt.Errorf("command group %q not found (see list_quick_commands)", in.GroupID)
		}
		name, deleted := data.Groups[idx].Name, []string{}
		kept := []store.QuickCommand{}
		for _, c := range data.Commands {
			if c.GroupID != in.GroupID {
				kept = append(kept, c)
			} else if action == "delete" {
				deleted = append(deleted, c.Name)
			} else {
				c.GroupID = ""
				kept = append(kept, c)
			}
		}
		data.Commands = kept
		data.Groups = slices.Delete(data.Groups, idx, idx+1)
		if err := s.env.SaveQuickCommands(data); err != nil {
			return err
		}
		out = map[string]any{"deleted_group": name, "deleted_commands": deleted}
		s.changed("delete_command_group", fmt.Sprintf("deleted command group: %q (%d commands deleted)", name, len(deleted)), in.GroupID)
		return nil
	})
	return nil, out, err
}

// quickCommandFields is one command's create shape.
type quickCommandFields struct {
	Name    string `json:"name,omitempty" jsonschema:"Label shown in the panel. Optional."`
	Command string `json:"command" jsonschema:"The command text sent to the terminal. Required."`
	GroupID string `json:"group_id,omitempty" jsonschema:"Group id from list_quick_commands. Omit for the ungrouped commands."`
	Remark  string `json:"remark,omitempty" jsonschema:"Free-text note."`
}

const maxQuickCommandsPerCall = 200

type createQuickCommandsIn struct {
	Commands []quickCommandFields `json:"commands" jsonschema:"The commands to create (up to 200)."`
}

func (s *Server) toolCreateQuickCommands(_ context.Context, _ *mcp.CallToolRequest, in createQuickCommandsIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.Commands) == 0 {
		return nil, nil, errors.New("commands must contain at least one item")
	}
	if len(in.Commands) > maxQuickCommandsPerCall {
		return nil, nil, fmt.Errorf("at most %d commands per call (got %d)", maxQuickCommandsPerCall, len(in.Commands))
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadQuickCommands()
		if err != nil {
			return err
		}
		created := make([]store.QuickCommand, 0, len(in.Commands))
		for i := range in.Commands {
			c := in.Commands[i]
			if trim(c.Command) == "" {
				return fmt.Errorf("commands[%d]: command is required", i)
			}
			if c.GroupID != "" && quickGroupIndex(data.Groups, c.GroupID) < 0 {
				return fmt.Errorf("commands[%d]: command group %q not found (see list_quick_commands)", i, c.GroupID)
			}
			cmd := store.QuickCommand{
				ID: newID("qcc"), Name: trim(c.Name), Remark: trim(c.Remark), Command: c.Command, GroupID: c.GroupID,
				SortOrder: nextSortOrder(data.Commands, func(x store.QuickCommand) bool { return x.GroupID == c.GroupID }, func(x store.QuickCommand) int { return x.SortOrder }),
			}
			// Added as we go so the next item of the same batch sorts after it.
			data.Commands = append(data.Commands, cmd)
			created = append(created, cmd)
		}
		if err := s.env.SaveQuickCommands(data); err != nil {
			return err
		}
		views := make([]quickCommandView, 0, len(created))
		labels := make([]string, 0, len(created))
		for _, c := range created {
			views = append(views, quickCommandViewOf(c))
			// The change log names each command; an unnamed one shows its text.
			label := c.Name
			if label == "" {
				if r := []rune(c.Command); len(r) > 30 {
					label = string(r[:30]) + "…"
				} else {
					label = c.Command
				}
			}
			labels = append(labels, label)
		}
		out = map[string]any{"commands": views}
		s.changed("create_quick_commands", "created quick commands: "+strings.Join(labels, ", "), created[0].ID)
		return nil
	})
	return nil, out, err
}

type updateQuickCommandIn struct {
	ID       string   `json:"id" jsonschema:"Command id from list_quick_commands"`
	Name     string   `json:"name,omitempty" jsonschema:"New label."`
	Command  string   `json:"command,omitempty" jsonschema:"New command text."`
	Remark   string   `json:"remark,omitempty" jsonschema:"New note."`
	GroupID  string   `json:"group_id,omitempty" jsonschema:"Move the command into this group."`
	Ungroup  bool     `json:"ungroup,omitempty" jsonschema:"Move the command out of every group."`
	BeforeID string   `json:"before_id,omitempty" jsonschema:"Place the command right in front of this one. Omit to add it last in its group."`
	Clear    []string `json:"clear,omitempty" jsonschema:"Fields to remove: name | remark."`
}

func (s *Server) toolUpdateQuickCommand(_ context.Context, _ *mcp.CallToolRequest, in updateQuickCommandIn) (*mcp.CallToolResult, map[string]any, error) {
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadQuickCommands()
		if err != nil {
			return err
		}
		idx := quickCommandIndex(data.Commands, in.ID)
		if idx < 0 {
			return fmt.Errorf("quick command %q not found (see list_quick_commands)", in.ID)
		}
		if in.Ungroup && in.GroupID != "" {
			return errors.New("ungroup cannot be combined with group_id")
		}
		c := data.Commands[idx]
		if v := trim(in.Name); v != "" {
			c.Name = v
		}
		if v := trim(in.Command); v != "" {
			c.Command = v
		}
		if v := trim(in.Remark); v != "" {
			c.Remark = v
		}
		for _, k := range in.Clear {
			switch strings.ToLower(trim(k)) {
			case "name":
				c.Name = ""
			case "remark":
				c.Remark = ""
			default:
				return fmt.Errorf("clear: %q is not a removable field (name or remark)", k)
			}
		}
		moving := in.Ungroup || in.GroupID != ""
		if moving {
			target := ""
			if in.GroupID != "" {
				if quickGroupIndex(data.Groups, in.GroupID) < 0 {
					return fmt.Errorf("command group %q not found (see list_quick_commands)", in.GroupID)
				}
				target = in.GroupID
			}
			if target != c.GroupID {
				c.GroupID = target
				c.SortOrder = nextSortOrder(data.Commands, func(x store.QuickCommand) bool { return x.GroupID == target }, func(x store.QuickCommand) int { return x.SortOrder })
			}
		}
		data.Commands[idx] = c
		if in.BeforeID != "" {
			reorderQuickCommand(data.Commands, c.ID, in.BeforeID)
			c = data.Commands[quickCommandIndex(data.Commands, c.ID)]
		}
		if err := s.env.SaveQuickCommands(data); err != nil {
			return err
		}
		out = map[string]any{"command": quickCommandViewOf(c)}
		s.changed("update_quick_command", fmt.Sprintf("updated quick command: %q", c.Name), c.ID)
		return nil
	})
	return nil, out, err
}

type deleteQuickCommandsIn struct {
	IDs []string `json:"ids" jsonschema:"Command ids from list_quick_commands"`
}

func (s *Server) toolDeleteQuickCommands(_ context.Context, _ *mcp.CallToolRequest, in deleteQuickCommandsIn) (*mcp.CallToolResult, map[string]any, error) {
	if len(in.IDs) == 0 {
		return nil, nil, errors.New("ids is required")
	}
	var out map[string]any
	err := s.mutate(func() error {
		data, err := s.env.LoadQuickCommands()
		if err != nil {
			return err
		}
		want, deleted, notFound := idSet(in.IDs), []string{}, []string{}
		kept := []store.QuickCommand{}
		for _, c := range data.Commands {
			if want[c.ID] {
				deleted = append(deleted, c.Name)
			} else {
				kept = append(kept, c)
			}
		}
		for _, id := range in.IDs {
			if quickCommandIndex(data.Commands, id) < 0 {
				notFound = append(notFound, id)
			}
		}
		if len(deleted) == 0 {
			out = map[string]any{"deleted": deleted, "not_found": notFound}
			return nil
		}
		data.Commands = kept
		if err := s.env.SaveQuickCommands(data); err != nil {
			return err
		}
		out = map[string]any{"deleted": deleted, "not_found": notFound}
		s.changed("delete_quick_commands", fmt.Sprintf("deleted quick commands: %s", strings.Join(deleted, ", ")), in.IDs[0])
		return nil
	})
	return nil, out, err
}
