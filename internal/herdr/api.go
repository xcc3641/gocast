package herdr

import (
	"context"
	"encoding/json"
)

// Pong is ping's answer: the server's version, and the client protocol
// it speaks (ProtocolVersion's).
type Pong struct {
	Version  string `json:"version"`
	Protocol int    `json:"protocol"`
}

// Workspace is a workspace of the session (WorkspaceInfo).
type Workspace struct {
	ID          string `json:"workspace_id"`
	Label       string `json:"label"`
	Focused     bool   `json:"focused"`
	ActiveTabID string `json:"active_tab_id"`
}

// Tab is a tab of a workspace (TabInfo).
type Tab struct {
	ID          string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Number      int    `json:"number"`
	Label       string `json:"label"`
	Focused     bool   `json:"focused"`
	PaneCount   int    `json:"pane_count"`
}

// Pane is a pane of a tab, a terminal (PaneInfo). Its ID ("w1:p3") is
// what a Stream attaches to; TerminalID names its terminal in herdr's
// messages. TerminalTitle is what its program set (OSC 0/2), which
// herdr doesn't pass on in the stream.
type Pane struct {
	ID            string `json:"pane_id"`
	TerminalID    string `json:"terminal_id"`
	WorkspaceID   string `json:"workspace_id"`
	TabID         string `json:"tab_id"`
	Focused       bool   `json:"focused"`
	Cwd           string `json:"cwd,omitempty"`
	ForegroundCwd string `json:"foreground_cwd,omitempty"`
	Label         string `json:"label,omitempty"`
	Title         string `json:"title,omitempty"`
	TerminalTitle string `json:"terminal_title,omitempty"`
	Revision      uint64 `json:"revision"`
}

// Layout is how a tab's panes split (LayoutDescription).
type Layout struct {
	WorkspaceID   string     `json:"workspace_id"`
	TabID         string     `json:"tab_id"`
	FocusedPaneID string     `json:"focused_pane_id"`
	Root          LayoutNode `json:"root"`
}

// LayoutNode is a node of a Layout: a pane (Type "pane"), or a split
// (Type "split") of First, left of or above Second ("right" or "down"),
// Ratio of it First's. A pane given to layout.apply may have a Command,
// which runs in place of the shell.
type LayoutNode struct {
	Type      string            `json:"type"`
	PaneID    string            `json:"pane_id,omitempty"`
	Label     string            `json:"label,omitempty"`
	Cwd       string            `json:"cwd,omitempty"`
	Command   []string          `json:"command,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Direction string            `json:"direction,omitempty"`
	Ratio     float64           `json:"ratio,omitempty"`
	First     *LayoutNode       `json:"first,omitempty"`
	Second    *LayoutNode       `json:"second,omitempty"`
}

// NewPane is what a new tab or pane starts with: its folder (the
// server's home when ""), more environment, and its label.
type NewPane struct {
	Cwd   string
	Env   map[string]string
	Label string
}

// Ping asks the server's version and protocol.
func (c *Client) Ping(ctx context.Context) (Pong, error) {
	var p Pong
	err := c.Call(ctx, "ping", nil, &p)
	return p, err
}

// Workspaces lists the session's workspaces.
func (c *Client) Workspaces(ctx context.Context) ([]Workspace, error) {
	var r struct {
		Workspaces []Workspace `json:"workspaces"`
	}
	err := c.Call(ctx, "workspace.list", nil, &r)
	return r.Workspaces, err
}

// CreateWorkspace makes a workspace, with a tab and its pane, which it
// returns, not focused.
func (c *Client) CreateWorkspace(ctx context.Context, label string, p NewPane) (Workspace, Tab, Pane, error) {
	var r struct {
		Workspace Workspace `json:"workspace"`
		Tab       Tab       `json:"tab"`
		Pane      Pane      `json:"root_pane"`
	}
	err := c.Call(ctx, "workspace.create", compact(map[string]any{
		"label": label, "cwd": p.Cwd, "env": p.Env, "focus": false,
	}), &r)
	return r.Workspace, r.Tab, r.Pane, err
}

// CloseWorkspace closes the workspace, hanging up its panes' programs.
func (c *Client) CloseWorkspace(ctx context.Context, workspace string) error {
	return c.Call(ctx, "workspace.close", map[string]any{"workspace_id": workspace}, nil)
}

// Tabs lists the workspace's tabs, in their order.
func (c *Client) Tabs(ctx context.Context, workspace string) ([]Tab, error) {
	var r struct {
		Tabs []Tab `json:"tabs"`
	}
	err := c.Call(ctx, "tab.list", map[string]any{"workspace_id": workspace}, &r)
	return r.Tabs, err
}

// CreateTab makes a tab at the end of the workspace, not focused, and
// returns it with its pane, which runs the user's shell.
func (c *Client) CreateTab(ctx context.Context, workspace string, p NewPane) (Tab, Pane, error) {
	var r struct {
		Tab  Tab  `json:"tab"`
		Pane Pane `json:"root_pane"`
	}
	err := c.Call(ctx, "tab.create", compact(map[string]any{
		"workspace_id": workspace, "cwd": p.Cwd, "env": p.Env, "label": p.Label, "focus": false,
	}), &r)
	return r.Tab, r.Pane, err
}

// RenameTab sets the tab's label.
func (c *Client) RenameTab(ctx context.Context, tab, label string) error {
	return c.Call(ctx, "tab.rename", map[string]any{"tab_id": tab, "label": label}, nil)
}

// CloseTab closes the tab, hanging up its panes' programs.
func (c *Client) CloseTab(ctx context.Context, tab string) error {
	return c.Call(ctx, "tab.close", map[string]any{"tab_id": tab}, nil)
}

// Panes lists the workspace's panes; all the session's when workspace is
// "".
func (c *Client) Panes(ctx context.Context, workspace string) ([]Pane, error) {
	var r struct {
		Panes []Pane `json:"panes"`
	}
	err := c.Call(ctx, "pane.list", compact(map[string]any{"workspace_id": workspace}), &r)
	return r.Panes, err
}

// Pane is the pane id.
func (c *Client) Pane(ctx context.Context, id string) (Pane, error) {
	var r struct {
		Pane Pane `json:"pane"`
	}
	err := c.Call(ctx, "pane.get", map[string]any{"pane_id": id}, &r)
	return r.Pane, err
}

// Split splits the pane target in two, the new pane right of it or, down,
// under it, and returns the new pane, not focused.
func (c *Client) Split(ctx context.Context, target string, down bool, p NewPane) (Pane, error) {
	dir := "right"
	if down {
		dir = "down"
	}
	var r struct {
		Pane Pane `json:"pane"`
	}
	err := c.Call(ctx, "pane.split", compact(map[string]any{
		"target_pane_id": target, "direction": dir, "cwd": p.Cwd, "env": p.Env, "focus": false,
	}), &r)
	return r.Pane, err
}

// ClosePane closes the pane, hanging up its program; its tab with it,
// when it was the last.
func (c *Client) ClosePane(ctx context.Context, id string) error {
	return c.Call(ctx, "pane.close", map[string]any{"pane_id": id}, nil)
}

// ClearPane clears the pane's screen and scrollback.
func (c *Client) ClearPane(ctx context.Context, id string) error {
	return c.Call(ctx, "pane.clear", map[string]any{"pane_id": id}, nil)
}

// TabLayout is how the tab's panes split.
func (c *Client) TabLayout(ctx context.Context, tab string) (Layout, error) {
	var r struct {
		Layout Layout `json:"layout"`
	}
	err := c.Call(ctx, "layout.export", map[string]any{"tab_id": tab}, &r)
	return r.Layout, err
}

// ApplyLayout makes a tab of the workspace laid out as root, with the
// label: a pane with a Command runs it in place of the shell.
func (c *Client) ApplyLayout(ctx context.Context, workspace, label string, root LayoutNode) (Layout, error) {
	var r struct {
		Layout Layout `json:"layout"`
	}
	err := c.Call(ctx, "layout.apply", compact(map[string]any{
		"workspace_id": workspace, "tab_label": label, "root": root, "focus": false,
	}), &r)
	return r.Layout, err
}

// ReplaceLayout makes a tab laid out as root, with the label, in place
// of the tab, which it closes: the one a new workspace comes with, say.
func (c *Client) ReplaceLayout(ctx context.Context, tab, label string, root LayoutNode) (Layout, error) {
	var r struct {
		Layout Layout `json:"layout"`
	}
	err := c.Call(ctx, "layout.apply", compact(map[string]any{
		"tab_id": tab, "tab_label": label, "root": root, "focus": false,
	}), &r)
	return r.Layout, err
}

// FirstPane is the first pane of the layout under n, in its order: the
// one a layout.apply runs its Command in.
func (n *LayoutNode) FirstPane() string {
	for n != nil && n.Type == "split" {
		n = n.First
	}
	if n == nil {
		return ""
	}
	return n.PaneID
}

// StopServer stops the server: every pane's program is hung up.
func (c *Client) StopServer(ctx context.Context) error {
	return c.Call(ctx, "server.stop", nil, nil)
}

// compact is params without its empty strings and maps: herdr takes no
// empty path or label, and no null for a map.
func compact(params map[string]any) map[string]any {
	for k, v := range params {
		switch v := v.(type) {
		case string:
			if v == "" {
				delete(params, k)
			}
		case map[string]string:
			if len(v) == 0 {
				delete(params, k)
			}
		}
	}
	return params
}

// PaneOf is the pane an event names: its "pane", or its "pane_id".
func PaneOf(ev Event) (Pane, bool) {
	var d struct {
		Pane        *Pane  `json:"pane"`
		PaneID      string `json:"pane_id"`
		WorkspaceID string `json:"workspace_id"`
	}
	if json.Unmarshal(ev.Data, &d) != nil {
		return Pane{}, false
	}
	if d.Pane != nil {
		return *d.Pane, true
	}
	return Pane{ID: d.PaneID, WorkspaceID: d.WorkspaceID}, d.PaneID != ""
}

// TabOf is the tab an event names: its "tab", or its "tab_id" (with the
// "label" of tab_renamed).
func TabOf(ev Event) (Tab, bool) {
	var d struct {
		Tab         *Tab   `json:"tab"`
		TabID       string `json:"tab_id"`
		WorkspaceID string `json:"workspace_id"`
		Label       string `json:"label"`
	}
	if json.Unmarshal(ev.Data, &d) != nil {
		return Tab{}, false
	}
	if d.Tab != nil {
		return *d.Tab, true
	}
	return Tab{ID: d.TabID, WorkspaceID: d.WorkspaceID, Label: d.Label}, d.TabID != ""
}
