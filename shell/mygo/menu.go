package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/egoist/mygo"
)

// The tray reuses the icon shipped for the app; MyGo scales it for the bar.
//
//go:embed resources/icon.png
var trayIconPNG []byte

// menuLocale selects the language of shell-owned labels. Standard items use
// MyGo roles, whose labels and shortcuts follow the system language.
type menuLocale string

const (
	menuLocaleEN menuLocale = "en"
	menuLocaleID menuLocale = "id"
)

func menuLocaleFrom(locale string) menuLocale {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "id") {
		return menuLocaleID
	}
	return menuLocaleEN
}

func shellMenuLocale() menuLocale { return menuLocaleFrom(mygo.App.Locale()) }

// shellMenuLabels mirrors the user-facing keys in
// frontend/src/lib/i18n.svelte.ts (strings.id / strings.en).
type shellMenuLabels struct {
	newChat    string
	openWindow string
	approvals  string
	help       string
}

func menuLabels(locale menuLocale) shellMenuLabels {
	if locale == menuLocaleID {
		return shellMenuLabels{
			newChat:    "Percakapan baru",
			openWindow: "Buka jendela",
			approvals:  "Persetujuan tertunda",
			help:       "Bantuan Sasmita",
		}
	}
	return shellMenuLabels{
		newChat:    "New chat",
		openWindow: "Open window",
		approvals:  "Pending approvals",
		help:       "Sasmita Help",
	}
}

// menuAction is an observable effect of choosing a menu or tray item. Native
// clicks only call the dispatcher; tests exercise the same dispatcher without
// a real menu bar.
type menuAction string

const (
	actionNewChat    menuAction = "new-chat"
	actionOpenWindow menuAction = "open-window"
)

type menuItemTemplate struct {
	ID          string
	Label       string
	Role        mygo.MenuRole
	Accelerator string
	Badge       string
	Subtitle    string
	Action      menuAction
	Separator   bool
	Submenu     []menuItemTemplate
}

type menuTemplate []menuItemTemplate

func menuSeparator() menuItemTemplate { return menuItemTemplate{Separator: true} }

// buildMenuTemplate is the injectable seam: the labels, standard roles,
// accelerators and actions of the app menu, without touching native UI.
func buildMenuTemplate(locale menuLocale) menuTemplate {
	labels := menuLabels(locale)
	return menuTemplate{
		{ID: "app-menu", Role: mygo.RoleAppMenu, Submenu: []menuItemTemplate{
			{ID: "about", Role: mygo.RoleAbout},
			menuSeparator(),
			{ID: "services", Role: mygo.RoleServices},
			menuSeparator(),
			{ID: "new-chat", Label: labels.newChat, Accelerator: "CmdOrCtrl+Shift+N", Action: actionNewChat},
			menuSeparator(),
			{ID: "hide", Role: mygo.RoleHide, Accelerator: "Cmd+H"},
			{ID: "hide-others", Role: mygo.RoleHideOthers, Accelerator: "Alt+Cmd+H"},
			{ID: "unhide", Role: mygo.RoleUnhide},
			menuSeparator(),
			{ID: "quit", Role: mygo.RoleQuit, Accelerator: "Cmd+Q"},
		}},
		{ID: "edit-menu", Role: mygo.RoleEditMenu, Submenu: []menuItemTemplate{
			{ID: "edit-undo", Role: mygo.RoleUndo, Accelerator: "CmdOrCtrl+Z"},
			{ID: "edit-redo", Role: mygo.RoleRedo, Accelerator: "Shift+CmdOrCtrl+Z"},
			menuSeparator(),
			{ID: "edit-cut", Role: mygo.RoleCut, Accelerator: "CmdOrCtrl+X"},
			{ID: "edit-copy", Role: mygo.RoleCopy, Accelerator: "CmdOrCtrl+C"},
			{ID: "edit-paste", Role: mygo.RolePaste, Accelerator: "CmdOrCtrl+V"},
			{ID: "edit-paste-style", Role: mygo.RolePasteAndMatchStyle, Accelerator: "Shift+Alt+CmdOrCtrl+V"},
			{ID: "edit-delete", Role: mygo.RoleDelete},
			{ID: "edit-select-all", Role: mygo.RoleSelectAll, Accelerator: "CmdOrCtrl+A"},
		}},
		{ID: "view-menu", Role: mygo.RoleViewMenu, Submenu: []menuItemTemplate{
			{ID: "view-reload", Role: mygo.RoleReload, Accelerator: "CmdOrCtrl+R"},
			{ID: "view-reset-zoom", Role: mygo.RoleResetZoom, Accelerator: "CmdOrCtrl+0"},
			{ID: "view-zoom-in", Role: mygo.RoleZoomIn, Accelerator: "CmdOrCtrl+Plus"},
			{ID: "view-zoom-out", Role: mygo.RoleZoomOut, Accelerator: "CmdOrCtrl+-"},
			menuSeparator(),
			{ID: "view-full-screen", Role: mygo.RoleToggleFullScreen, Accelerator: "Ctrl+Cmd+F"},
			menuSeparator(),
			{ID: "view-open-window", Label: labels.openWindow, Action: actionOpenWindow},
		}},
		{ID: "window-menu", Role: mygo.RoleWindowMenu, Submenu: []menuItemTemplate{
			{ID: "window-minimize", Role: mygo.RoleMinimize, Accelerator: "CmdOrCtrl+M"},
			{ID: "window-zoom", Role: mygo.RoleZoom},
			menuSeparator(),
			{ID: "window-front", Role: mygo.RoleFront},
			menuSeparator(),
			{ID: "window-open-window", Label: labels.openWindow, Action: actionOpenWindow},
		}},
		{ID: "help-menu", Role: mygo.RoleHelp, Submenu: []menuItemTemplate{
			{ID: "help-about", Role: mygo.RoleAbout, Label: labels.help},
		}},
	}
}

// buildTrayTemplate is the tray counterpart of buildMenuTemplate. The badge
// is a count of waiting approvals, empty when none wait.
func buildTrayTemplate(locale menuLocale, pending int) menuTemplate {
	labels := menuLabels(locale)
	badge := ""
	if pending > 0 {
		badge = fmt.Sprintf("%d", pending)
	}
	return menuTemplate{
		{ID: "tray-new-chat", Label: labels.newChat, Accelerator: "CmdOrCtrl+Shift+N", Action: actionNewChat},
		{ID: "tray-approvals", Label: labels.approvals, Badge: badge, Action: actionOpenWindow},
		menuSeparator(),
		{ID: "tray-open-window", Label: labels.openWindow, Action: actionOpenWindow},
	}
}

func (t menuTemplate) toMenu(dispatch func(menuAction) error) *mygo.Menu {
	items := make([]*mygo.MenuItem, 0, len(t))
	for _, item := range t {
		items = append(items, item.toMenuItem(dispatch))
	}
	return mygo.NewMenu(items)
}

func (i menuItemTemplate) toMenuItem(dispatch func(menuAction) error) *mygo.MenuItem {
	if i.Separator {
		return mygo.Separator()
	}
	item := &mygo.MenuItem{
		ID: i.ID, Label: i.Label, Role: i.Role, Accelerator: i.Accelerator,
		Badge: i.Badge, Subtitle: i.Subtitle,
	}
	if len(i.Submenu) > 0 {
		children := make([]*mygo.MenuItem, 0, len(i.Submenu))
		for _, child := range i.Submenu {
			children = append(children, child.toMenuItem(dispatch))
		}
		item.Submenu = children
	}
	if i.Action != "" {
		action := i.Action
		item.Click = func(*mygo.MenuItem, *mygo.Window) {
			if err := dispatch(action); err != nil {
				log.Printf("shell menu action %s: %v", action, err)
			}
		}
	}
	return item
}

// menuActions is the small surface menu clicks use. The real implementation
// routes every effect through desktop.Bindings or the shell's own window.
type menuActions interface {
	NewChat(context.Context) error
	OpenWindow() error
}

// The three bindings the shell menu needs; desktop.Bindings is a superset.
type menuBindings interface {
	CreateConversation(ctx context.Context, projectID, title, modeID string) (desktop.ConversationDTO, error)
	ListRecentConversations(ctx context.Context, cursor string, limit int) (desktop.ConversationPageDTO, error)
	ListPendingApprovals(ctx context.Context, conversationID string) ([]desktop.ApprovalDTO, error)
}

var _ menuBindings = (desktop.Bindings)(nil)

type shellMenuActions struct {
	bindings      menuBindings
	showWindow    func()
	notifyNewChat func(string)
	locale        menuLocale
}

func newShellMenuActions(bindings menuBindings, showWindow func(), notifyNewChat func(string), locale menuLocale) *shellMenuActions {
	return &shellMenuActions{bindings: bindings, showWindow: showWindow, notifyNewChat: notifyNewChat, locale: locale}
}

func (a *shellMenuActions) NewChat(ctx context.Context) error {
	// The renderer creates chats in this project with Mode Chat; the native
	// command goes through the same desktop binding.
	const projectID = "p1"
	conv, err := a.bindings.CreateConversation(ctx, projectID, menuLabels(a.locale).newChat, modes.ModeChat)
	if err != nil {
		return err
	}
	// Tell the trusted renderer which conversation to select; the Go side
	// never manipulates the page's own state.
	if a.notifyNewChat != nil {
		a.notifyNewChat(conv.ID)
	}
	return a.OpenWindow()
}

func (a *shellMenuActions) OpenWindow() error {
	if a.showWindow == nil {
		return errors.New("no application window to show")
	}
	a.showWindow()
	return nil
}

const menuConversationPageSize = 50

// PendingApprovals counts approvals across recent conversations. The shell
// owns no selected conversation, so the badge reflects the app, not one chat.
func (a *shellMenuActions) PendingApprovals(ctx context.Context) (int, error) {
	cursor := ""
	total := 0
	for scanned := 0; scanned < 4*menuConversationPageSize; {
		page, err := a.bindings.ListRecentConversations(ctx, cursor, menuConversationPageSize)
		if err != nil {
			return 0, err
		}
		if len(page.Items) == 0 {
			break
		}
		for _, conv := range page.Items {
			pending, err := a.bindings.ListPendingApprovals(ctx, conv.ID)
			if err != nil {
				return 0, err
			}
			total += len(pending)
			scanned++
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	return total, nil
}

func (a *shellMenuActions) dispatch(action menuAction) error {
	return dispatchMenuAction(context.Background(), a, action)
}

func dispatchMenuAction(ctx context.Context, actions menuActions, action menuAction) error {
	switch action {
	case actionNewChat:
		return actions.NewChat(ctx)
	case actionOpenWindow:
		return actions.OpenWindow()
	default:
		return fmt.Errorf("unknown shell menu action %q", action)
	}
}

type pendingApprovalCounter interface {
	PendingApprovals(context.Context) (int, error)
}

// approvalBadge is the one-way seam that updates native chrome, like
// ReportLiveArtifacts updates the watchdog from the renderer.
type approvalBadge interface {
	SetApprovalBadge(int)
}

func refreshApprovalBadge(ctx context.Context, counter pendingApprovalCounter, badge approvalBadge) {
	if counter == nil || badge == nil {
		return
	}
	count, err := counter.PendingApprovals(ctx)
	if err != nil {
		log.Printf("shell tray: pending approvals: %v", err)
		return
	}
	badge.SetApprovalBadge(count)
}

type shellTray struct {
	tray    *mygo.Tray
	actions *shellMenuActions
	count   int
}

func (t *shellTray) SetApprovalBadge(count int) {
	t.count = count
	t.tray.SetMenu(buildTrayTemplate(t.actions.locale, count).toMenu(t.actions.dispatch))
}

func (t *shellTray) Refresh(ctx context.Context) {
	refreshApprovalBadge(ctx, t.actions, t)
}

// installShellMenu builds the native menu bar and tray from templates. It is
// called from App.WhenReady, where both native APIs are available.
func installShellMenu(shell *shellService, win *mygo.Window) error {
	if shell == nil || shell.bindings == nil || win == nil {
		return errors.New("shell menu needs bindings and a window")
	}
	actions := newShellMenuActions(shell.bindings,
		func() { win.Show(); win.Focus() },
		func(id string) {
			code := fmt.Sprintf(
				"window.dispatchEvent(new CustomEvent('sasmita:native-new-chat',{detail:%s}))",
				strconv.Quote(id),
			)
			if _, err := win.Page().Eval(code); err != nil {
				log.Printf("shell menu: could not select new chat %s: %v", id, err)
			}
		},
		shellMenuLocale(),
	)
	mygo.App.SetMenu(buildMenuTemplate(actions.locale).toMenu(actions.dispatch))
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "dev.sasmita.app.tray",
		Icon:    trayIconPNG,
		ToolTip: "Sasmita",
		Menu:    buildTrayTemplate(actions.locale, 0).toMenu(actions.dispatch),
	})
	if err != nil {
		return err
	}
	shell.tray = &shellTray{tray: tray, actions: actions}
	refresh := func() { shell.tray.Refresh(context.Background()) }
	refresh()
	win.OnShow(refresh)
	win.OnFocus(refresh)
	mygo.App.OnLocaleChanged(func(string) {
		actions.locale = shellMenuLocale()
		mygo.App.SetMenu(buildMenuTemplate(actions.locale).toMenu(actions.dispatch))
		shell.tray.SetApprovalBadge(shell.tray.count)
	})
	return nil
}
