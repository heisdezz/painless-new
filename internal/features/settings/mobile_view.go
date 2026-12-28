package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// mobileCategory builds the Mobile Sync settings category (Slice 9): the
// session-volatile LAN server toggle, port configuration, LAN URL copy,
// pairing QR display, and token regeneration.
func (c *Controller) mobileCategory(snap Snapshot) components.SettingsCategory {
	hasDrive := snap.Drive != nil
	writable := hasDrive && !snap.ReadOnly

	return components.SettingsCategory{
		ID:          CategoryMobile,
		Title:       "Mobile Sync",
		Section:     "Library",
		Description: "Token-authenticated LAN server for the mobile companion (off by default).",
		Icon:        lucide.Smartphone(),
		Groups: []components.SettingsGroup{
			{
				ID:    "lan-server",
				Title: "LAN Server",
				Items: []components.SettingsItem{
					{
						ID:          "mobile-sync",
						Title:       "Mobile LAN sync",
						Description: "Start the token-auth HTTP server on your LAN (all interfaces, <port>); off by default.",
						Keywords:    []string{"mobile", "lan", "sync", "server", "token", "http"},
						Build: func(ctx *ui.Context) {
							c.mu.Lock()
							prev := c.mobileEnabled
							components.Switch(ctx, &c.mobileEnabled, "Mobile LAN sync", components.SwitchOptions{HideLabel: true}).Disabled(!writable)
							changed := writable && c.mobileEnabled != prev
							c.mu.Unlock()
							if changed {
								c.ToggleMobileSync(c.mobileEnabled)
							}
						},
					},
				},
			},
			{
				ID:    "network",
				Title: "Network",
				Items: []components.SettingsItem{
					{
						ID:          "mobile-port",
						Title:       "LAN port",
						Description: "Port for the mobile sync HTTP server.",
						Keywords:    []string{"port", "lan", "network", "mobile", "51790"},
						Stacked:     true,
						Build: func(ctx *ui.Context) {
							applyPort := func() {
								c.mu.RLock()
								raw := strings.TrimSpace(c.mobilePortInput)
								c.mu.RUnlock()
								if p, err := strconv.Atoi(raw); err == nil && p > 0 && p <= 65535 {
									c.SetMobilePort(p)
								} else {
									c.notify("Invalid LAN port", components.ToastWarning)
								}
							}
							ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								ui.Box(ctx).Grow(1).Shrink(1).MinWidth(0).Children(func() {
									c.mu.Lock()
									box := components.TextBox(ctx, &c.mobilePortInput, components.TextBoxOptions{ReadOnly: !writable}).
										FillWidth().Label("LAN port").Placeholder("51790")
									c.mu.Unlock()
									if box.Submitted() {
										applyPort()
									}
								})
								components.Button(ctx, "Save Port", components.ButtonSecondary).
									Disabled(!writable).
									OnClick(applyPort)
							})
						},
					},
					{
						ID:          "copy-url",
						Title:       "Copy LAN URL",
						Description: "Copy the mobile sync base URL (http://<lan-ip>:<port>).",
						Keywords:    []string{"url", "lan", "copy", "address"},
						Build: func(ctx *ui.Context) {
							components.Button(ctx, "Copy LAN URL", components.ButtonSecondary).OnClick(c.CopyLanURL)
						},
					},
					{
						ID:          "pairing-qr",
						Title:       "Show pairing QR",
						Description: "Display the painless:// pairing QR and pairing token.",
						Keywords:    []string{"qr", "pairing", "scan", "mobile"},
						Build: func(ctx *ui.Context) {
							components.Button(ctx, "Show pairing QR", components.ButtonSecondary).OnClick(c.ShowPairingQR)
						},
					},
				},
			},
			{
				ID:    "security",
				Title: "Security",
				Items: []components.SettingsItem{
					{
						ID:          "regen-token",
						Title:       "Regenerate token",
						Description: "Generate a new pairing token for the mobile sync API.",
						Keywords:    []string{"token", "regenerate", "secret", "auth"},
						Build: func(ctx *ui.Context) {
							ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
								components.Button(ctx, "Regenerate token", components.ButtonGhost).OnClick(func() {
									c.mu.Lock()
									c.regenConfirmed = false
									c.mu.Unlock()
									c.emitChange()
								})
								h := components.HoldToConfirm(ctx, &c.regenConfirmed, "Regenerate token", components.HoldToConfirmOptions{
									ConfirmedLabel: "Regenerate",
								})
								if h.Changed() && c.regenConfirmed {
									c.RegenerateToken()
								}
							})
						},
					},
				},
			},
		},
	}
}

// buildPairingQRDialog renders the pairing QR in a dialog when one is requested.
func (c *Controller) buildPairingQRDialog(ctx *ui.Context) {
	t := ctx.Theme()
	components.Dialog(ctx, &c.qrOpen, components.DialogOptions{Label: "Pairing QR"}, func(panel ui.Element) {
		panel.Width(340).Padding(16).Gap(10)
		components.Text(ctx, "Scan with your phone's camera").FontSize(12).TextColor(t.TextMuted)
		c.mu.RLock()
		qr := c.qrBitmap
		c.mu.RUnlock()
		if qr != nil {
			components.Image(ctx, qr)
		}
		token := ""
		if c.opts.PairingTokenFn != nil {
			token = c.opts.PairingTokenFn()
		}
		if token != "" {
			components.Text(ctx, "Pairing token").FontSize(12).FontWeight(600).TextColor(t.Text)
			ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				components.Text(ctx, chunkToken(token)).FontSize(11).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)
				copyBtn := components.Button(ctx, "Copy token", components.ButtonGhost)
				copyBtn.OnClick(func() {
					ctx.WriteClipboard(token)
					c.notify("Pairing token copied", components.ToastSuccess)
				})
			})
		}
		ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Spacer(ctx)
			components.Button(ctx, "Close", components.ButtonOutline).OnClick(c.ClosePairingQR)
		})
	})
}

// chunkToken inserts a space every 16 characters so a long hex token
// wraps inside the dialog instead of overflowing it. Display only —
// copying always uses the raw token.
func chunkToken(token string) string {
	if len(token) <= 16 {
		return token
	}
	out := make([]byte, 0, len(token)+len(token)/16)
	for i, r := range token {
		if i > 0 && i%16 == 0 {
			out = append(out, ' ')
		}
		out = append(out, string(r)...)
	}
	return string(out)
}
