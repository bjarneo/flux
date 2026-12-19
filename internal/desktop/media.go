package desktop

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
)

const (
	mprisPrefix      = "org.mpris.MediaPlayer2."
	mprisPath        = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	mprisRootIface   = "org.mpris.MediaPlayer2"
	mprisPlayerIface = "org.mpris.MediaPlayer2.Player"
	propsIface       = "org.freedesktop.DBus.Properties"
)

// Media reports a change changeDelay after the last signal of the player,
// and at most changeMaxWait after the first signal. A player sends a
// burst of signals for 1 change, such as a new track, and each report
// sends a packet to each phone.
const (
	changeDelay   = 200 * time.Millisecond
	changeMaxWait = time.Second
)

// stuckWait is how long Media does not ask a player again after the player
// did not answer within busTimeout. A stopped player, such as mpv after
// Ctrl+Z, keeps its bus name and never answers.
const stuckWait = 10 * time.Second

// Player is the state of one MPRIS media player on the desktop.
type Player struct {
	// Name is the short name that the phone shows, such as "spotify".
	Name string
	// Bus is the full D-Bus name of the player.
	Bus string
	// Identity is the name that the player gives itself, if any.
	Identity                     string
	Title, Artist, Album, ArtURL string
	TrackID                      string
	Playing, Paused              bool
	// Position and Length are in milliseconds.
	Position, Length int64
	// Volume is 0 to 100.
	Volume                                               int
	CanPlay, CanPause, CanGoNext, CanGoPrevious, CanSeek bool
	// CanSetVolume is true when the player takes a new volume.
	CanSetVolume bool
}

// Media controls the MPRIS media players on the session bus.
type Media struct {
	conn    *dbus.Conn
	signals chan *dbus.Signal

	mu         sync.Mutex
	byName     map[string]string // short name to bus name
	byOwner    map[string]string // unique owner name to short name
	volume     map[string]bool   // bus name to true when the player takes a volume
	identities map[string]string // bus name to the Identity of the player
	onChange   []func(name string)

	// stuck holds the bus names of players that did not answer in time,
	// with the time until which Media does not ask them again.
	stuck map[string]time.Time
}

var instanceSuffix = regexp.MustCompile(`\.instance[\w.-]*$`)

// shortName removes the MPRIS prefix and the instance suffix from a bus
// name. "org.mpris.MediaPlayer2.firefox.instance_1_42" becomes "firefox",
// and "org.mpris.MediaPlayer2.mpv.instance-IbWwwPyh" becomes "mpv".
func shortName(bus string) string {
	name := strings.TrimPrefix(bus, mprisPrefix)
	name = instanceSuffix.ReplaceAllString(name, "")
	if name == "" {
		name = "player"
	}
	return name
}

// shortNames gives each bus name a unique short name. Bus names are
// sorted, so the result is the same for the same set of players. A second
// player with the same short name gets " 2", the third gets " 3".
func shortNames(buses []string) map[string]string {
	sorted := append([]string(nil), buses...)
	sort.Strings(sorted)
	out := make(map[string]string, len(sorted))
	used := map[string]int{}
	for _, bus := range sorted {
		base := shortName(bus)
		used[base]++
		name := base
		if n := used[base]; n > 1 {
			name = fmt.Sprintf("%s %d", base, n)
		}
		out[name] = bus
	}
	return out
}

// NewMedia connects to the session bus and tracks the MPRIS players.
func NewMedia() (*Media, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	m := &Media{conn: conn, signals: make(chan *dbus.Signal, 64), volume: map[string]bool{}, identities: map[string]string{}}
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(mprisPath),
		dbus.WithMatchInterface(propsIface),
		dbus.WithMatchMember("PropertiesChanged"),
	); err != nil {
		conn.Close()
		return nil, err
	}
	// A player sends Seeked when the position jumps. The position does not
	// send PropertiesChanged.
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath(mprisPath),
		dbus.WithMatchInterface(mprisPlayerIface),
		dbus.WithMatchMember("Seeked"),
	); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg0Namespace("org.mpris.MediaPlayer2"),
	); err != nil {
		conn.Close()
		return nil, err
	}
	conn.Signal(m.signals)
	m.refresh()
	go m.dispatch()
	return m, nil
}

// refresh reads the list of players from the bus.
func (m *Media) refresh() {
	var names []string
	if err := busCall(m.conn.BusObject(), "org.freedesktop.DBus.ListNames").Store(&names); err != nil {
		return
	}
	var buses []string
	for _, n := range names {
		if strings.HasPrefix(n, mprisPrefix) {
			buses = append(buses, n)
		}
	}
	byName := shortNames(buses)
	byOwner := make(map[string]string, len(byName))
	for name, bus := range byName {
		var owner string
		if err := busCall(m.conn.BusObject(), "org.freedesktop.DBus.GetNameOwner", bus).Store(&owner); err == nil {
			byOwner[owner] = name
		}
	}
	m.mu.Lock()
	m.byName, m.byOwner = byName, byOwner
	for bus := range m.volume {
		if !slices.Contains(buses, bus) {
			delete(m.volume, bus)
		}
	}
	for bus := range m.identities {
		if !slices.Contains(buses, bus) {
			delete(m.identities, bus)
		}
	}
	for bus := range m.stuck {
		if !slices.Contains(buses, bus) {
			delete(m.stuck, bus)
		}
	}
	m.mu.Unlock()
}

// dispatch reports the changes of the players until Shutdown. It joins
// the signals of 1 player that come close together into 1 report.
func (m *Media) dispatch() {
	var pending changes
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case sig, ok := <-m.signals:
			if !ok {
				return
			}
			name, ok := m.changed(sig)
			if !ok {
				continue
			}
			pending.add(name, time.Now())
		case <-timer.C:
			for _, name := range pending.take(time.Now()) {
				m.report(name)
			}
		}
		if due, ok := pending.next(); ok {
			timer.Reset(time.Until(due))
		}
	}
}

// changed returns the short name of the player that sig changes. The name
// is empty when a player starts or stops. ok is false for a signal that
// Media does not report.
func (m *Media) changed(sig *dbus.Signal) (name string, ok bool) {
	switch sig.Name {
	case "org.freedesktop.DBus.NameOwnerChanged":
		// A new owner of the bus name can be a different player.
		if len(sig.Body) > 0 {
			if bus, ok := sig.Body[0].(string); ok {
				m.mu.Lock()
				delete(m.identities, bus)
				m.mu.Unlock()
			}
		}
		m.refresh()
		return "", true
	case propsIface + ".PropertiesChanged", mprisPlayerIface + ".Seeked":
		m.mu.Lock()
		defer m.mu.Unlock()
		name, ok = m.byOwner[sig.Sender]
		return name, ok
	}
	return "", false
}

// report calls the OnChange functions with the short name.
func (m *Media) report(name string) {
	m.mu.Lock()
	fns := append([]func(string){}, m.onChange...)
	m.mu.Unlock()
	for _, fn := range fns {
		fn(name)
	}
}

// changes holds the players with a change that Media has not reported.
type changes struct {
	first map[string]time.Time // the time of the first signal
	due   map[string]time.Time // the time of the report
}

// add records a signal of the player name at the time now.
func (c *changes) add(name string, now time.Time) {
	if c.due == nil {
		c.first, c.due = map[string]time.Time{}, map[string]time.Time{}
	}
	first, ok := c.first[name]
	if !ok {
		first = now
		c.first[name] = now
	}
	due := now.Add(changeDelay)
	if limit := first.Add(changeMaxWait); due.After(limit) {
		due = limit
	}
	c.due[name] = due
}

// next returns the earliest time of a report. ok is false when no change
// waits.
func (c *changes) next() (due time.Time, ok bool) {
	for _, t := range c.due {
		if !ok || t.Before(due) {
			due, ok = t, true
		}
	}
	return due, ok
}

// take removes the players with a report due at the time now and returns
// their names, sorted.
func (c *changes) take(now time.Time) []string {
	var names []string
	for name, t := range c.due {
		if !t.After(now) {
			names = append(names, name)
			delete(c.due, name)
			delete(c.first, name)
		}
	}
	sort.Strings(names)
	return names
}

// Players returns the state of every player, sorted by name. It asks the
// players at the same time, so a player that does not answer delays the
// list by at most busTimeout. The list leaves out that player.
func (m *Media) Players() []Player {
	m.mu.Lock()
	names := make([]string, 0, len(m.byName))
	for name := range m.byName {
		names = append(names, name)
	}
	m.mu.Unlock()
	sort.Strings(names)
	players := make([]Player, len(names))
	found := make([]bool, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			players[i], found[i] = m.Player(name)
		}()
	}
	wg.Wait()
	out := make([]Player, 0, len(names))
	for i, p := range players {
		if found[i] {
			out = append(out, p)
		}
	}
	return out
}

// Player returns the state of the player with the short name.
func (m *Media) Player(name string) (Player, bool) {
	bus, ok := m.bus(name)
	if !ok || m.isStuck(bus) {
		return Player{}, false
	}
	obj := m.conn.Object(bus, mprisPath)
	var props map[string]dbus.Variant
	if err := busCall(obj, propsIface+".GetAll", mprisPlayerIface).Store(&props); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			m.markStuck(bus)
		}
		return Player{}, false
	}
	p := Player{Name: name, Bus: bus, Identity: m.identity(obj)}
	status := str(props["PlaybackStatus"])
	p.Playing, p.Paused = status == "Playing", status == "Paused"
	p.Position = toInt64(props["Position"]) / 1000
	if v, ok := props["Volume"]; ok {
		if f, ok := v.Value().(float64); ok {
			p.Volume = int(f*100 + 0.5)
			p.CanSetVolume = boolean(props["CanControl"]) && m.takesVolume(bus)
		}
	}
	p.CanPlay = boolean(props["CanPlay"])
	p.CanPause = boolean(props["CanPause"])
	p.CanGoNext = boolean(props["CanGoNext"])
	p.CanGoPrevious = boolean(props["CanGoPrevious"])
	p.CanSeek = boolean(props["CanSeek"])
	if v, ok := props["Metadata"]; ok {
		meta, _ := v.Value().(map[string]dbus.Variant)
		p.TrackID = string(trackID(meta))
		p.Title = str(meta["xesam:title"])
		p.Album = str(meta["xesam:album"])
		p.ArtURL = str(meta["mpris:artUrl"])
		p.Length = toInt64(meta["mpris:length"]) / 1000
		if artists, ok := meta["xesam:artist"].Value().([]string); ok {
			p.Artist = strings.Join(artists, ", ")
		} else {
			p.Artist = str(meta["xesam:artist"])
		}
	}
	return p, true
}

var validActions = map[string]bool{"PlayPause": true, "Play": true, "Pause": true, "Next": true, "Previous": true, "Stop": true}

// Action calls a player method. The action is PlayPause, Play, Pause,
// Next, Previous, or Stop.
func (m *Media) Action(name, action string) error {
	bus, ok := m.bus(name)
	if !ok {
		return fmt.Errorf("no media player %q", name)
	}
	return m.ActionOnBus(bus, action)
}

// ActionOnBus targets the player returned by Players even if the short
// names have changed since then.
func (m *Media) ActionOnBus(bus, action string) error {
	if !validActions[action] {
		return fmt.Errorf("unknown media action %q", action)
	}
	if m.isStuck(bus) {
		return fmt.Errorf("the media player %q does not answer", bus)
	}
	obj := m.conn.Object(bus, mprisPath)
	return busCall(obj, mprisPlayerIface+"."+action).Err
}

func trackID(meta map[string]dbus.Variant) dbus.ObjectPath {
	switch id := meta["mpris:trackid"].Value().(type) {
	case dbus.ObjectPath:
		return id
	case string:
		return dbus.ObjectPath(id)
	}
	return ""
}

// SetPosition moves the position of the current track to ms milliseconds.
func (m *Media) SetPosition(name string, ms int64) error {
	obj, err := m.object(name)
	if err != nil {
		return err
	}
	v, err := getProperty(obj, mprisPlayerIface, "Metadata")
	if err != nil {
		return err
	}
	meta, _ := v.Value().(map[string]dbus.Variant)
	track := trackID(meta)
	if !track.IsValid() {
		return errors.New("player has no track ID")
	}
	return busCall(obj, mprisPlayerIface+".SetPosition", track, ms*1000).Err
}

// SetVolume sets the volume from 0 to 100.
func (m *Media) SetVolume(name string, volume int) error {
	obj, err := m.object(name)
	if err != nil {
		return err
	}
	volume = max(0, min(100, volume))
	err = busCall(obj, propsIface+".Set", mprisPlayerIface, "Volume", dbus.MakeVariant(float64(volume)/100)).Err
	if err != nil {
		// Some players list Volume as writable and refuse each change.
		// Treat the player as one that takes no volume from now on.
		m.mu.Lock()
		m.volume[obj.Destination()] = false
		m.mu.Unlock()
	}
	return err
}

// takesVolume reports whether the player at the bus name takes a new
// volume. Media asks each player once. Chromium, for example, gives no
// introspection data and ignores a new volume.
func (m *Media) takesVolume(bus string) bool {
	m.mu.Lock()
	ok, known := m.volume[bus]
	m.mu.Unlock()
	if known {
		return ok
	}
	node, err := introspectNode(m.conn.Object(bus, mprisPath))
	ok = err == nil && writableVolume(node)
	m.mu.Lock()
	m.volume[bus] = ok
	m.mu.Unlock()
	return ok
}

// identity returns the Identity property of the player obj. Media reads it
// once for each player and keeps it until the player stops.
func (m *Media) identity(obj dbus.BusObject) string {
	bus := obj.Destination()
	m.mu.Lock()
	id, ok := m.identities[bus]
	m.mu.Unlock()
	if ok {
		return id
	}
	v, err := getProperty(obj, mprisRootIface, "Identity")
	if err != nil {
		return ""
	}
	id, _ = v.Value().(string)
	m.mu.Lock()
	m.identities[bus] = id
	m.mu.Unlock()
	return id
}

// writableVolume reports whether the introspection data lists the Volume
// property of the MPRIS player interface as writable.
func writableVolume(node *introspect.Node) bool {
	for _, iface := range node.Interfaces {
		if iface.Name != mprisPlayerIface {
			continue
		}
		for _, prop := range iface.Properties {
			if prop.Name == "Volume" {
				return prop.Access == "readwrite"
			}
		}
	}
	return false
}

// OnChange adds a function that runs when a player changes. The name is
// empty when a player starts or stops.
func (m *Media) OnChange(fn func(name string)) {
	m.mu.Lock()
	m.onChange = append(m.onChange, fn)
	m.mu.Unlock()
}

// Shutdown closes the bus connection.
func (m *Media) Shutdown() {
	m.conn.RemoveSignal(m.signals)
	m.conn.Close()
	close(m.signals)
}

func (m *Media) bus(name string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	bus, ok := m.byName[name]
	return bus, ok
}

func (m *Media) object(name string) (dbus.BusObject, error) {
	bus, ok := m.bus(name)
	if !ok {
		return nil, fmt.Errorf("no media player %q", name)
	}
	if m.isStuck(bus) {
		return nil, fmt.Errorf("the media player %q does not answer", name)
	}
	return m.conn.Object(bus, mprisPath), nil
}

// isStuck reports whether the player at the bus name did not answer in
// the last stuckWait.
func (m *Media) isStuck(bus string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Now().Before(m.stuck[bus])
}

// markStuck records that the player at the bus name did not answer.
func (m *Media) markStuck(bus string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stuck == nil {
		m.stuck = map[string]time.Time{}
	}
	m.stuck[bus] = time.Now().Add(stuckWait)
}

// busCall calls a method of obj and waits at most busTimeout for the
// answer.
func busCall(obj dbus.BusObject, method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
	defer cancel()
	return obj.CallWithContext(ctx, method, 0, args...)
}

// getProperty reads the property name of the interface iface with
// busTimeout.
func getProperty(obj dbus.BusObject, iface, name string) (dbus.Variant, error) {
	var v dbus.Variant
	err := busCall(obj, propsIface+".Get", iface, name).Store(&v)
	return v, err
}

// introspectNode reads the introspection data of obj with busTimeout.
func introspectNode(obj dbus.BusObject) (*introspect.Node, error) {
	var data string
	if err := busCall(obj, "org.freedesktop.DBus.Introspectable.Introspect").Store(&data); err != nil {
		return nil, err
	}
	var node introspect.Node
	if err := xml.NewDecoder(strings.NewReader(data)).Decode(&node); err != nil {
		return nil, err
	}
	return &node, nil
}

func str(v dbus.Variant) string {
	s, _ := v.Value().(string)
	return s
}

func boolean(v dbus.Variant) bool {
	b, _ := v.Value().(bool)
	return b
}

func toInt64(v dbus.Variant) int64 {
	switch n := v.Value().(type) {
	case int64:
		return n
	case uint64:
		return int64(n)
	case int32:
		return int64(n)
	case uint32:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}
