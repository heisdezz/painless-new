package palette

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/components/command"
)

// Controller retains the command palette dialog state and dispatches activated
// command IDs through host-supplied callbacks.
// Never copy a Controller after View has run (command.State owns scroll state).
type Controller struct {
	mu      sync.RWMutex
	open    bool
	state   command.State
	build   func() Context
	execute func(id string)

	OnStateChanged func()
}

// Options wires data-sourcing and execution callbacks into a Controller.
type Options struct {
	BuildContext func() Context
	OnExecute    func(id string)
}

// NewController creates a closed command palette controller.
func NewController(opts Options) *Controller {
	return &Controller{
		build:   opts.BuildContext,
		execute: opts.OnExecute,
	}
}

// IsOpen reports whether the palette dialog is currently open.
func (c *Controller) IsOpen() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.open
}

// Open shows the command palette, clears the prior query, and focuses search.
func (c *Controller) Open() {
	c.mu.Lock()
	c.open = true
	c.state.Query = ""
	c.state.ActiveID = ""
	c.state.Focus()
	cb := c.OnStateChanged
	c.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// Close hides the command palette and releases any selected input source.
func (c *Controller) Close() {
	c.mu.Lock()
	wasOpen := c.open
	c.open = false
	cb := c.OnStateChanged
	c.mu.Unlock()

	if wasOpen && cb != nil {
		cb()
	}
}

// Toggle opens the palette when closed and closes it when open.
func (c *Controller) Toggle() {
	c.mu.RLock()
	isOpen := c.open
	c.mu.RUnlock()
	if isOpen {
		c.Close()
		return
	}
	c.Open()
}

// Release tears down any active input-source state before window destruction.
func (c *Controller) Release() {
	c.mu.Lock()
	c.open = false
	c.state.ReleaseInputSource()
	c.mu.Unlock()
}

// Activate closes the dialog and invokes the host execution callback for id.
func (c *Controller) Activate(id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	c.open = false
	exec := c.execute
	cb := c.OnStateChanged
	c.mu.Unlock()

	if cb != nil {
		cb()
	}
	if exec != nil {
		exec(id)
	}
}

// View keeps the Onevra CommandDialog mounted every frame for smooth enter/exit
// transitions and registers Cmd/Ctrl+K to close while open.
func (c *Controller) View(ctx *ui.Context) {
	var items []command.Item
	c.mu.RLock()
	isOpen := c.open
	build := c.build
	c.mu.RUnlock()

	if isOpen && build != nil {
		items = BuildItems(build())
	}

	panel := command.CommandDialog(ctx, &c.open, &c.state, items, command.Options{
		SearchLabel:  "Command Palette",
		Placeholder:  "Jump to a screen, album, drive, or action…",
		ResultsLabel: "Commands",
		EmptyText:    "No matching commands",
		OnActivate:   c.Activate,
	}, components.DialogOptions{
		Label: "Command Palette",
	})
	if c.open {
		panel.OnShortcut(ui.Cmd, ui.KeyK, c.Close)
	}
}
