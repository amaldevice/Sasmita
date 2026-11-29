package main

import (
	"context"
	"errors"
	"testing"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/egoist/mygo"
)

type createCall struct {
	projectID string
	title     string
	modeID    string
}

// menuBindingsFake records what the native shell asks the desktop layer to do.
// It implements only the three bindings the menu/tray need, so no real app
// service or native UI is involved.
type menuBindingsFake struct {
	created []createCall
	pages   []desktop.ConversationPageDTO
	pending map[string][]desktop.ApprovalDTO
	err     error
}

func (f *menuBindingsFake) CreateConversation(_ context.Context, projectID, title, modeID string) (desktop.ConversationDTO, error) {
	if f.err != nil {
		return desktop.ConversationDTO{}, f.err
	}
	f.created = append(f.created, createCall{projectID: projectID, title: title, modeID: modeID})
	return desktop.ConversationDTO{ID: "new-1", ProjectID: projectID, Title: title, ActiveModeID: modeID}, nil
}

func (f *menuBindingsFake) ListRecentConversations(_ context.Context, _ string, _ int) (desktop.ConversationPageDTO, error) {
	if f.err != nil {
		return desktop.ConversationPageDTO{}, f.err
	}
	if len(f.pages) == 0 {
		return desktop.ConversationPageDTO{}, nil
	}
	page := f.pages[0]
	f.pages = f.pages[1:]
	return page, nil
}

func (f *menuBindingsFake) ListPendingApprovals(_ context.Context, conversationID string) ([]desktop.ApprovalDTO, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.pending[conversationID], nil
}

type badgeFake struct{ count int }

func (b *badgeFake) SetApprovalBadge(count int) { b.count = count }

func findTemplateItem(items menuTemplate, id string) (menuItemTemplate, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
		if found, ok := findTemplateItem(item.Submenu, id); ok {
			return found, true
		}
	}
	return menuItemTemplate{}, false
}

func templateHasRole(items menuTemplate, role mygo.MenuRole) bool {
	for _, item := range items {
		if item.Role == role {
			return true
		}
		if templateHasRole(item.Submenu, role) {
			return true
		}
	}
	return false
}

// The menu bar must offer the five standard Mac menus, with the shortcuts
// users expect and one app-owned New chat command routed to the shell seam.
func TestMenuBarHasStandardMacMenusAndShortcuts(t *testing.T) {
	menu := buildMenuTemplate(menuLocaleEN)
	wantMenus := []mygo.MenuRole{
		mygo.RoleAppMenu, mygo.RoleEditMenu, mygo.RoleViewMenu,
		mygo.RoleWindowMenu, mygo.RoleHelp,
	}
	if len(menu) != len(wantMenus) {
		t.Fatalf("top-level items = %d, want %d", len(menu), len(wantMenus))
	}
	for i, role := range wantMenus {
		if menu[i].Role != role {
			t.Errorf("menu[%d].Role = %q, want %q", i, menu[i].Role, role)
		}
	}
	for _, role := range []mygo.MenuRole{
		mygo.RoleAbout, mygo.RoleQuit, mygo.RoleUndo, mygo.RoleRedo,
		mygo.RoleCut, mygo.RoleCopy, mygo.RolePaste, mygo.RoleSelectAll,
		mygo.RoleReload, mygo.RoleToggleFullScreen, mygo.RoleMinimize, mygo.RoleZoom,
	} {
		if !templateHasRole(menu, role) {
			t.Errorf("menu is missing standard role %q", role)
		}
	}
	newChat, ok := findTemplateItem(menu, "new-chat")
	if !ok {
		t.Fatal("menu is missing the New chat item")
	}
	if newChat.Label != "New chat" || newChat.Accelerator != "CmdOrCtrl+Shift+N" {
		t.Fatalf("New chat = %q / %q, want %q / %q", newChat.Label, newChat.Accelerator, "New chat", "CmdOrCtrl+Shift+N")
	}
	if newChat.Action != actionNewChat {
		t.Fatalf("New chat action = %q, want %q", newChat.Action, actionNewChat)
	}
	for id, accel := range map[string]string{
		"edit-undo": "CmdOrCtrl+Z", "edit-copy": "CmdOrCtrl+C",
		"view-reload": "CmdOrCtrl+R", "window-minimize": "CmdOrCtrl+M",
	} {
		item, ok := findTemplateItem(menu, id)
		if !ok {
			t.Fatalf("menu is missing %q", id)
		}
		if item.Accelerator != accel {
			t.Errorf("%s accelerator = %q, want %q", id, item.Accelerator, accel)
		}
	}
}

// Shell-owned labels are user-facing, so both supported languages must be
// present in the templates that build native menus and the tray.
func TestMenuAndTrayLabelsAreBilingual(t *testing.T) {
	en, ok := findTemplateItem(buildMenuTemplate(menuLocaleEN), "new-chat")
	if !ok {
		t.Fatal("English menu is missing New chat")
	}
	id, ok := findTemplateItem(buildMenuTemplate(menuLocaleID), "new-chat")
	if !ok {
		t.Fatal("Indonesian menu is missing New chat")
	}
	if en.Label != "New chat" || id.Label != "Percakapan baru" {
		t.Fatalf("New chat labels = %q / %q", en.Label, id.Label)
	}

	tray := buildTrayTemplate(menuLocaleID, 2)
	approvals, ok := findTemplateItem(tray, "tray-approvals")
	if !ok {
		t.Fatal("tray is missing the pending approvals item")
	}
	if approvals.Label != "Persetujuan tertunda" {
		t.Fatalf("pending approvals label = %q, want %q", approvals.Label, "Persetujuan tertunda")
	}
	if approvals.Badge != "2" {
		t.Fatalf("pending approvals badge = %q, want %q", approvals.Badge, "2")
	}
	clear, ok := findTemplateItem(buildTrayTemplate(menuLocaleEN, 0), "tray-approvals")
	if !ok || clear.Badge != "" {
		t.Fatalf("badge with no approvals = %+v, want empty", clear)
	}
	for _, id := range []string{"tray-new-chat", "tray-approvals", "tray-open-window"} {
		item, ok := findTemplateItem(tray, id)
		if !ok {
			t.Fatalf("tray is missing %q", id)
		}
		if item.Action == "" {
			t.Errorf("tray item %q has no action", id)
		}
	}
}

// Choosing New chat creates a conversation through desktop.Bindings and
// brings the existing window forward; a failed creation must not show it.
func TestNewChatMenuActionGoesThroughBindings(t *testing.T) {
	fake := &menuBindingsFake{}
	shown := 0
	var notified []string
	actions := newShellMenuActions(fake, func() { shown++ }, func(id string) { notified = append(notified, id) }, menuLocaleEN)
	if err := dispatchMenuAction(context.Background(), actions, actionNewChat); err != nil {
		t.Fatal(err)
	}
	if len(fake.created) != 1 {
		t.Fatalf("CreateConversation calls = %d, want 1", len(fake.created))
	}
	call := fake.created[0]
	if call.projectID != "p1" || call.modeID != "chat" || call.title != "New chat" {
		t.Fatalf("CreateConversation = %+v, want p1 / New chat / chat", call)
	}
	if len(notified) != 1 || notified[0] != "new-1" {
		t.Fatalf("renderer notified with %v, want [new-1]", notified)
	}
	if shown != 1 {
		t.Fatalf("window shown %d times, want 1", shown)
	}

	failing := &menuBindingsFake{err: errors.New("store down")}
	shown = 0
	notified = nil
	actions = newShellMenuActions(failing, func() { shown++ }, func(id string) { notified = append(notified, id) }, menuLocaleEN)
	if err := dispatchMenuAction(context.Background(), actions, actionNewChat); err == nil {
		t.Fatal("New chat with a failing binding returned no error")
	}
	if shown != 0 {
		t.Fatalf("window shown %d times after a failed create, want 0", shown)
	}
	if len(notified) != 0 {
		t.Fatalf("renderer notified with %v after a failed create, want none", notified)
	}
}

// The tray's Open window command must use the same shell seam, not reach into
// application internals.
func TestTrayOpenWindowActionUsesShellSeam(t *testing.T) {
	fake := &menuBindingsFake{}
	shown := 0
	actions := newShellMenuActions(fake, func() { shown++ }, nil, menuLocaleEN)
	item, ok := findTemplateItem(buildTrayTemplate(menuLocaleEN, 0), "tray-open-window")
	if !ok {
		t.Fatal("tray is missing Open window")
	}
	if err := dispatchMenuAction(context.Background(), actions, item.Action); err != nil {
		t.Fatal(err)
	}
	if shown != 1 {
		t.Fatalf("window shown %d times, want 1", shown)
	}
	if len(fake.created) != 0 {
		t.Fatalf("Open window created %d conversations, want 0", len(fake.created))
	}
}

// The badge counts pending approvals across conversations through
// ListPendingApprovals and clears itself once they are resolved.
func TestTrayBadgeTracksPendingApprovals(t *testing.T) {
	fake := &menuBindingsFake{
		pages: []desktop.ConversationPageDTO{{Items: []desktop.ConversationDTO{
			{ID: "c1"}, {ID: "c2"},
		}}},
		pending: map[string][]desktop.ApprovalDTO{
			"c1": {{ApprovalID: "a1"}, {ApprovalID: "a2"}},
		},
	}
	actions := newShellMenuActions(fake, func() {}, nil, menuLocaleEN)
	badge := &badgeFake{}
	refreshApprovalBadge(context.Background(), actions, badge)
	if badge.count != 2 {
		t.Fatalf("badge = %d, want 2 pending approvals", badge.count)
	}

	fake.pending["c1"] = nil
	refreshApprovalBadge(context.Background(), actions, badge)
	if badge.count != 0 {
		t.Fatalf("badge = %d after resolving approvals, want 0", badge.count)
	}

	fake.err = errors.New("store down")
	refreshApprovalBadge(context.Background(), actions, badge)
	if badge.count != 0 {
		t.Fatalf("badge = %d after a failed read, want it unchanged at 0", badge.count)
	}
}
