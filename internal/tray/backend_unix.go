//go:build linux || freebsd || openbsd || netbsd

package tray

import (
	"bytes"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	sniObjectPath      = dbus.ObjectPath("/StatusNotifierItem")
	sniMenuObjectPath  = dbus.ObjectPath("/StatusNotifierItem/menu")
	sniInterface       = "org.kde.StatusNotifierItem"
	sniWatcherName     = "org.kde.StatusNotifierWatcher"
	sniWatcherPath     = dbus.ObjectPath("/StatusNotifierWatcher")
	dbusMenuInterface  = "com.canonical.dbusmenu"
	trayIconName       = "ffmpeg-gui-quorator"
	trayAppTitle       = "FFMPEG-GUI Quorator"
	trayInitialStatus  = "Witness: Initializing"
	trayShowHideLabel  = "Show / Hide Window"
	trayQuitLabel      = "Quit"
)

// sniPixmap matches D-Bus signature (iiay) required by org.kde.StatusNotifierItem.
type sniPixmap struct {
	W   int32
	H   int32
	Pix []byte
}

// sniTooltip matches D-Bus signature (sa(iiay)ss) required by org.kde.StatusNotifierItem.
type sniTooltip struct {
	IconName    string
	IconPixmap  []sniPixmap
	Title       string
	Description string
}

// dbusMenuLayout matches D-Bus signature (ia{sv}av) required by com.canonical.dbusmenu.
type dbusMenuLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type dbusMenuPropEntry struct {
	ID    int32
	Props map[string]dbus.Variant
}

type dbusMenuEventEntry struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}

type unixSNIBackend struct {
	conn          *dbus.Conn
	itemProps     *prop.Properties
	callbacks     Callbacks
	iconName      string
	iconThemePath string
	quitCh        chan struct{}
	closeOnce     sync.Once

	mu           sync.Mutex
	statusLabel  string
	menuRevision uint32
}

type sniItemHandler struct {
	b *unixSNIBackend
}

func (h *sniItemHandler) Activate(_, _ int32) *dbus.Error {
	if h.b.callbacks.OnShowHide != nil {
		go h.b.callbacks.OnShowHide()
	}
	return nil
}

func (h *sniItemHandler) SecondaryActivate(_, _ int32) *dbus.Error {
	if h.b.callbacks.OnShowHide != nil {
		go h.b.callbacks.OnShowHide()
	}
	return nil
}

func (h *sniItemHandler) ContextMenu(_, _ int32) *dbus.Error {
	return nil
}

func (h *sniItemHandler) Scroll(_ int32, _ string) *dbus.Error {
	return nil
}

type sniMenuHandler struct {
	b *unixSNIBackend
}

func (m *sniMenuHandler) GetLayout(parentID, recursionDepth int32, _ []string) (uint32, dbusMenuLayout, *dbus.Error) {
	m.b.mu.Lock()
	rev := m.b.menuRevision
	status := m.b.statusLabel
	m.b.mu.Unlock()

	root := buildMenuLayout(status)
	node := findMenuNode(root, parentID)
	if node == nil {
		return rev, dbusMenuLayout{ID: parentID, Props: map[string]dbus.Variant{}, Children: []dbus.Variant{}}, nil
	}
	return rev, pruneMenuDepth(*node, recursionDepth), nil
}

func (m *sniMenuHandler) GetGroupProperties(ids []int32, _ []string) ([]dbusMenuPropEntry, *dbus.Error) {
	m.b.mu.Lock()
	status := m.b.statusLabel
	m.b.mu.Unlock()

	items := menuItemPropsMap(status)
	entries := make([]dbusMenuPropEntry, 0, len(ids))
	for _, id := range ids {
		if props, ok := items[id]; ok {
			entries = append(entries, dbusMenuPropEntry{ID: id, Props: props})
		}
	}
	return entries, nil
}

func (m *sniMenuHandler) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	m.b.mu.Lock()
	status := m.b.statusLabel
	m.b.mu.Unlock()

	if props, ok := menuItemPropsMap(status)[id]; ok {
		if v, exists := props[name]; exists {
			return v, nil
		}
	}
	return dbus.MakeVariant(""), nil
}

func (m *sniMenuHandler) Event(id int32, eventID string, _ dbus.Variant, _ uint32) *dbus.Error {
	if eventID != "clicked" {
		return nil
	}
	switch id {
	case 3:
		if m.b.callbacks.OnShowHide != nil {
			go m.b.callbacks.OnShowHide()
		}
	case 4:
		if m.b.callbacks.OnQuit != nil {
			go m.b.callbacks.OnQuit()
		}
	}
	return nil
}

func (m *sniMenuHandler) EventGroup(events []dbusMenuEventEntry) ([]int32, *dbus.Error) {
	for _, ev := range events {
		_ = m.Event(ev.ID, ev.EventID, ev.Data, ev.Timestamp)
	}
	return []int32{}, nil
}

func (m *sniMenuHandler) AboutToShow(_ int32) (bool, *dbus.Error) {
	return false, nil
}

func (m *sniMenuHandler) AboutToShowGroup(_ []int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}

func startPlatformTray(cb Callbacks, iconPNG []byte) (platformBackend, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}

	var hasOwner bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, sniWatcherName).Store(&hasOwner); err != nil || !hasOwner {
		_ = conn.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s not owned on session bus", sniWatcherName)
	}

	if len(iconPNG) == 0 {
		iconPNG = IconBytes()
	}
	iconName, iconThemePath := writeTrayIconFiles(iconPNG)

	pixmaps := []sniPixmap{}
	if pm, ok := decodeARGBPixmap(iconPNG); ok {
		pixmaps = []sniPixmap{pm}
	}

	b := &unixSNIBackend{
		conn:          conn,
		callbacks:     cb,
		iconName:      iconName,
		iconThemePath: iconThemePath,
		quitCh:        make(chan struct{}),
		statusLabel:   trayInitialStatus,
		menuRevision:  1,
	}

	if err := conn.Export(&sniItemHandler{b: b}, sniObjectPath, sniInterface); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := conn.Export(&sniMenuHandler{b: b}, sniMenuObjectPath, dbusMenuInterface); err != nil {
		_ = conn.Close()
		return nil, err
	}

	itemPropsSpec := map[string]map[string]*prop.Prop{
		sniInterface: {
			"Category":            {Value: "ApplicationStatus", Writable: false, Emit: prop.EmitTrue},
			"Id":                  {Value: trayIconName, Writable: false, Emit: prop.EmitTrue},
			"Title":               {Value: trayAppTitle, Writable: false, Emit: prop.EmitTrue},
			"Status":              {Value: "Active", Writable: false, Emit: prop.EmitTrue},
			"WindowId":            {Value: int32(0), Writable: false, Emit: prop.EmitTrue},
			"IconName":            {Value: iconName, Writable: false, Emit: prop.EmitTrue},
			"IconThemePath":       {Value: iconThemePath, Writable: false, Emit: prop.EmitTrue},
			"IconPixmap":          {Value: pixmaps, Writable: false, Emit: prop.EmitTrue},
			"OverlayIconName":     {Value: "", Writable: false, Emit: prop.EmitTrue},
			"OverlayIconPixmap":   {Value: []sniPixmap{}, Writable: false, Emit: prop.EmitTrue},
			"AttentionIconName":   {Value: "", Writable: false, Emit: prop.EmitTrue},
			"AttentionIconPixmap": {Value: []sniPixmap{}, Writable: false, Emit: prop.EmitTrue},
			"AttentionMovieName":  {Value: "", Writable: false, Emit: prop.EmitTrue},
			"ItemIsMenu":          {Value: true, Writable: false, Emit: prop.EmitTrue},
			"Menu":                {Value: sniMenuObjectPath, Writable: false, Emit: prop.EmitTrue},
			"ToolTip": {
				Value: sniTooltip{
					IconName:    iconName,
					IconPixmap:  []sniPixmap{},
					Title:       trayAppTitle,
					Description: trayInitialStatus,
				},
				Writable: true,
				Emit:     prop.EmitTrue,
			},
		},
	}
	itemProps, err := prop.Export(conn, sniObjectPath, itemPropsSpec)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	b.itemProps = itemProps

	menuPropsSpec := map[string]map[string]*prop.Prop{
		dbusMenuInterface: {
			"Version":       {Value: uint32(3), Writable: false, Emit: prop.EmitTrue},
			"TextDirection": {Value: "ltr", Writable: false, Emit: prop.EmitTrue},
			"Status":        {Value: "normal", Writable: false, Emit: prop.EmitTrue},
			"IconThemePath": {Value: []string{iconThemePath}, Writable: false, Emit: prop.EmitTrue},
		},
	}
	if _, err := prop.Export(conn, sniMenuObjectPath, menuPropsSpec); err != nil {
		_ = conn.Close()
		return nil, err
	}

	itemNode := &introspect.Node{
		Name: string(sniObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			sniIntrospectInterface(),
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(itemNode), sniObjectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		_ = conn.Close()
		return nil, err
	}

	menuNode := &introspect.Node{
		Name: string(sniMenuObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			dbusMenuIntrospectInterface(),
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(menuNode), sniMenuObjectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		_ = conn.Close()
		return nil, err
	}

	busName := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	_, _ = conn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err := b.registerWithWatcher(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go b.watchRegistration()
	return b, nil
}

func (b *unixSNIBackend) registerWithWatcher() error {
	obj := b.conn.Object(sniWatcherName, sniWatcherPath)
	return obj.Call(sniWatcherName+".RegisterStatusNotifierItem", 0, string(sniObjectPath)).Err
}

func (b *unixSNIBackend) watchRegistration() {
	if err := b.conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, sniWatcherName),
	); err != nil {
		return
	}

	sc := make(chan *dbus.Signal, 8)
	b.conn.Signal(sc)
	for {
		select {
		case sig := <-sc:
			if sig == nil {
				return
			}
			if len(sig.Body) >= 3 {
				if newOwner, ok := sig.Body[2].(string); ok && newOwner != "" {
					_ = b.registerWithWatcher()
				}
			}
		case <-b.quitCh:
			return
		}
	}
}

func (b *unixSNIBackend) UpdateStatus(label string) {
	b.mu.Lock()
	if label == b.statusLabel {
		b.mu.Unlock()
		return
	}
	b.statusLabel = label
	b.menuRevision++
	rev := b.menuRevision
	b.mu.Unlock()

	if b.itemProps != nil {
		_ = b.itemProps.Set(sniInterface, "ToolTip", dbus.MakeVariant(sniTooltip{
			IconName:    b.iconName,
			IconPixmap:  []sniPixmap{},
			Title:       trayAppTitle,
			Description: label,
		}))
	}
	_ = b.conn.Emit(sniObjectPath, sniInterface+".NewToolTip")

	updated := []dbusMenuPropEntry{{
		ID: 1,
		Props: map[string]dbus.Variant{
			"label":   dbus.MakeVariant(label),
			"enabled": dbus.MakeVariant(false),
			"visible": dbus.MakeVariant(true),
		},
	}}
	removed := []struct {
		ID    int32
		Names []string
	}{}
	_ = b.conn.Emit(sniMenuObjectPath, dbusMenuInterface+".ItemsPropertiesUpdated", updated, removed)
	_ = b.conn.Emit(sniMenuObjectPath, dbusMenuInterface+".LayoutUpdated", rev, int32(0))
}

func (b *unixSNIBackend) Quit() {
	b.closeOnce.Do(func() {
		close(b.quitCh)
		if b.conn != nil {
			_ = b.conn.Close()
		}
	})
}

func writeTrayIconFiles(iconPNG []byte) (iconName, iconThemePath string) {
	iconName = trayIconName
	if len(iconPNG) == 0 {
		return iconName, ""
	}

	cacheBase, err := os.UserCacheDir()
	if err == nil && cacheBase != "" {
		iconThemePath = filepath.Join(cacheBase, trayIconName, "icons")
		targets := []string{
			filepath.Join(iconThemePath, trayIconName+".png"),
			filepath.Join(iconThemePath, "hicolor", "48x48", "apps", trayIconName+".png"),
		}
		for _, target := range targets {
			if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr == nil {
				_ = os.WriteFile(target, iconPNG, 0o644)
			}
		}
	}

	dataBase := os.Getenv("XDG_DATA_HOME")
	if dataBase == "" {
		if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
			dataBase = filepath.Join(home, ".local", "share")
		}
	}
	if dataBase != "" {
		fallbackPath := filepath.Join(dataBase, "icons", "hicolor", "48x48", "apps", trayIconName+".png")
		if mkErr := os.MkdirAll(filepath.Dir(fallbackPath), 0o755); mkErr == nil {
			_ = os.WriteFile(fallbackPath, iconPNG, 0o644)
		}
	}

	return iconName, iconThemePath
}

func decodeARGBPixmap(pngData []byte) (sniPixmap, bool) {
	if len(pngData) == 0 {
		return sniPixmap{}, false
	}
	img, _, err := image.Decode(bytes.NewReader(pngData))
	if err != nil {
		return sniPixmap{}, false
	}
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return sniPixmap{}, false
	}
	pix := make([]byte, w*h*4)
	i := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			pix[i] = byte(a >> 8)
			pix[i+1] = byte(r >> 8)
			pix[i+2] = byte(g >> 8)
			pix[i+3] = byte(b >> 8)
			i += 4
		}
	}
	return sniPixmap{W: int32(w), H: int32(h), Pix: pix}, true
}

func menuItemPropsMap(statusLabel string) map[int32]map[string]dbus.Variant {
	return map[int32]map[string]dbus.Variant{
		0: {
			"children-display": dbus.MakeVariant("submenu"),
		},
		1: {
			"label":   dbus.MakeVariant(statusLabel),
			"enabled": dbus.MakeVariant(false),
			"visible": dbus.MakeVariant(true),
		},
		2: {
			"type":    dbus.MakeVariant("separator"),
			"visible": dbus.MakeVariant(true),
		},
		3: {
			"label":   dbus.MakeVariant(trayShowHideLabel),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		},
		4: {
			"label":   dbus.MakeVariant(trayQuitLabel),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		},
	}
}

func buildMenuLayout(statusLabel string) dbusMenuLayout {
	props := menuItemPropsMap(statusLabel)
	return dbusMenuLayout{
		ID:    0,
		Props: props[0],
		Children: []dbus.Variant{
			dbus.MakeVariant(dbusMenuLayout{ID: 1, Props: props[1], Children: []dbus.Variant{}}),
			dbus.MakeVariant(dbusMenuLayout{ID: 2, Props: props[2], Children: []dbus.Variant{}}),
			dbus.MakeVariant(dbusMenuLayout{ID: 3, Props: props[3], Children: []dbus.Variant{}}),
			dbus.MakeVariant(dbusMenuLayout{ID: 4, Props: props[4], Children: []dbus.Variant{}}),
		},
	}
}

func findMenuNode(node dbusMenuLayout, id int32) *dbusMenuLayout {
	if node.ID == id {
		return &node
	}
	for _, childVar := range node.Children {
		child, ok := childVar.Value().(dbusMenuLayout)
		if !ok {
			continue
		}
		if found := findMenuNode(child, id); found != nil {
			return found
		}
	}
	return nil
}

func pruneMenuDepth(node dbusMenuLayout, depth int32) dbusMenuLayout {
	if depth == 0 {
		node.Children = []dbus.Variant{}
		return node
	}
	nextDepth := depth
	if depth > 0 {
		nextDepth = depth - 1
	}
	pruned := make([]dbus.Variant, 0, len(node.Children))
	for _, childVar := range node.Children {
		if child, ok := childVar.Value().(dbusMenuLayout); ok {
			pruned = append(pruned, dbus.MakeVariant(pruneMenuDepth(child, nextDepth)))
		}
	}
	node.Children = pruned
	return node
}

func sniIntrospectInterface() introspect.Interface {
	return introspect.Interface{
		Name: sniInterface,
		Methods: []introspect.Method{
			{Name: "ContextMenu", Args: []introspect.Arg{
				{Name: "x", Type: "i", Direction: "in"},
				{Name: "y", Type: "i", Direction: "in"},
			}},
			{Name: "Activate", Args: []introspect.Arg{
				{Name: "x", Type: "i", Direction: "in"},
				{Name: "y", Type: "i", Direction: "in"},
			}},
			{Name: "SecondaryActivate", Args: []introspect.Arg{
				{Name: "x", Type: "i", Direction: "in"},
				{Name: "y", Type: "i", Direction: "in"},
			}},
			{Name: "Scroll", Args: []introspect.Arg{
				{Name: "delta", Type: "i", Direction: "in"},
				{Name: "orientation", Type: "s", Direction: "in"},
			}},
		},
		Signals: []introspect.Signal{
			{Name: "NewTitle"},
			{Name: "NewIcon"},
			{Name: "NewAttentionIcon"},
			{Name: "NewOverlayIcon"},
			{Name: "NewToolTip"},
			{Name: "NewStatus", Args: []introspect.Arg{{Name: "status", Type: "s", Direction: "out"}}},
		},
		Properties: []introspect.Property{
			{Name: "Category", Type: "s", Access: "read"},
			{Name: "Id", Type: "s", Access: "read"},
			{Name: "Title", Type: "s", Access: "read"},
			{Name: "Status", Type: "s", Access: "read"},
			{Name: "WindowId", Type: "i", Access: "read"},
			{Name: "IconThemePath", Type: "s", Access: "read"},
			{Name: "Menu", Type: "o", Access: "read"},
			{Name: "ItemIsMenu", Type: "b", Access: "read"},
			{Name: "IconName", Type: "s", Access: "read"},
			{Name: "IconPixmap", Type: "a(iiay)", Access: "read"},
			{Name: "OverlayIconName", Type: "s", Access: "read"},
			{Name: "OverlayIconPixmap", Type: "a(iiay)", Access: "read"},
			{Name: "AttentionIconName", Type: "s", Access: "read"},
			{Name: "AttentionIconPixmap", Type: "a(iiay)", Access: "read"},
			{Name: "AttentionMovieName", Type: "s", Access: "read"},
			{Name: "ToolTip", Type: "(sa(iiay)ss)", Access: "read"},
		},
	}
}

func dbusMenuIntrospectInterface() introspect.Interface {
	return introspect.Interface{
		Name: dbusMenuInterface,
		Methods: []introspect.Method{
			{Name: "GetLayout", Args: []introspect.Arg{
				{Name: "parentId", Type: "i", Direction: "in"},
				{Name: "recursionDepth", Type: "i", Direction: "in"},
				{Name: "propertyNames", Type: "as", Direction: "in"},
				{Name: "revision", Type: "u", Direction: "out"},
				{Name: "layout", Type: "(ia{sv}av)", Direction: "out"},
			}},
			{Name: "GetGroupProperties", Args: []introspect.Arg{
				{Name: "ids", Type: "ai", Direction: "in"},
				{Name: "propertyNames", Type: "as", Direction: "in"},
				{Name: "properties", Type: "a(ia{sv})", Direction: "out"},
			}},
			{Name: "GetProperty", Args: []introspect.Arg{
				{Name: "id", Type: "i", Direction: "in"},
				{Name: "name", Type: "s", Direction: "in"},
				{Name: "value", Type: "v", Direction: "out"},
			}},
			{Name: "Event", Args: []introspect.Arg{
				{Name: "id", Type: "i", Direction: "in"},
				{Name: "eventId", Type: "s", Direction: "in"},
				{Name: "data", Type: "v", Direction: "in"},
				{Name: "timestamp", Type: "u", Direction: "in"},
			}},
			{Name: "EventGroup", Args: []introspect.Arg{
				{Name: "events", Type: "a(isvu)", Direction: "in"},
				{Name: "idErrors", Type: "ai", Direction: "out"},
			}},
			{Name: "AboutToShow", Args: []introspect.Arg{
				{Name: "id", Type: "i", Direction: "in"},
				{Name: "needUpdate", Type: "b", Direction: "out"},
			}},
			{Name: "AboutToShowGroup", Args: []introspect.Arg{
				{Name: "ids", Type: "ai", Direction: "in"},
				{Name: "updatesNeeded", Type: "ai", Direction: "out"},
				{Name: "idErrors", Type: "ai", Direction: "out"},
			}},
		},
		Signals: []introspect.Signal{
			{Name: "ItemsPropertiesUpdated", Args: []introspect.Arg{
				{Name: "updatedProps", Type: "a(ia{sv})", Direction: "out"},
				{Name: "removedProps", Type: "a(ias)", Direction: "out"},
			}},
			{Name: "LayoutUpdated", Args: []introspect.Arg{
				{Name: "revision", Type: "u", Direction: "out"},
				{Name: "parent", Type: "i", Direction: "out"},
			}},
		},
		Properties: []introspect.Property{
			{Name: "Version", Type: "u", Access: "read"},
			{Name: "TextDirection", Type: "s", Access: "read"},
			{Name: "Status", Type: "s", Access: "read"},
			{Name: "IconThemePath", Type: "as", Access: "read"},
		},
	}
}
